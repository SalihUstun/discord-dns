package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kardianos/service"
)

const serviceName = "discord-dns"

type program struct {
	opts    *runOptions
	srv     *Server
	managed bool
}

func (p *program) Start(s service.Service) error {
	if !p.opts.noSystemDNS {
		p.opts.cfg.DomainsFile = ""
		p.opts.cfg.Upstreams = nil
	}
	srv, err := StartServer(p.opts.cfg)
	if err != nil {
		log.Printf("başlatılamadı: %v", err)
		return err
	}
	p.srv = srv
	if !p.opts.noSystemDNS {
		if err := waitFor(4*time.Second, func() error { return checkDNS("127.0.0.1:53", p.opts.cfg.FakeIP) }); err != nil {
			srv.Close()
			return err
		}
		if err := applySystemDNS(); err != nil {
			log.Printf("Discord DNS kuralları uygulanamadı: %v", err)
			srv.Close()
			return err
		}
		p.managed = true
	}
	return nil
}

func (p *program) Stop(s service.Service) error {
	var err error
	if p.managed {
		err = restoreSystemDNS()
	}
	if p.srv != nil {
		p.srv.Close()
	}
	return err
}

func checkRouting() error {
	if err := verifyRules(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, host := range []string{"discord.com", fmt.Sprintf("check-%d.discord.com", time.Now().UnixNano())} {
		ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
		if err != nil {
			return err
		}
		if len(ips) != 1 || !ips[0].Equal(net.ParseIP(defaultFakeIP)) {
			return fmt.Errorf("%s sistem DNS yanıtı beklenenden farklı: %v", host, ips)
		}
	}
	return nil
}

// The previous version restores its own adapter backup on Stop.
// Never rewrite adapter settings from this version.
func retireService(s service.Service) error {
	status, err := s.Status()
	if errors.Is(err, service.ErrNotInstalled) {
		return errors.Join(restoreSystemDNS(), checkLegacyDNS())
	}
	if err != nil {
		return err
	}
	if status != service.StatusStopped {
		if err = s.Stop(); err != nil {
			return err
		}
	}
	if err = restoreSystemDNS(); err != nil {
		return err
	}
	if err = waitFor(6*time.Second, checkLegacyDNS); err != nil {
		return err
	}
	return s.Uninstall()
}

func serviceConfig(runArgs []string) *service.Config {
	return &service.Config{
		Name:        serviceName,
		DisplayName: "Discord DNS",
		Description: "Sadece Discord trafiğini DPI engelinden geçiren yerel DNS ve proxy.",
		Executable:  installedExePath(),
		Arguments:   append([]string{"run"}, runArgs...),
		Option: service.KeyValue{

			"RunAtLoad": true,
			"KeepAlive": true,

			"OnFailure":              "restart",
			"OnFailureDelayDuration": "2s",
			"OnFailureResetPeriod":   60,
		},
	}
}

func newService(runArgs []string) (service.Service, error) {
	return service.New(&program{}, serviceConfig(runArgs))
}

func runCmd(args []string) error {
	opts, err := parseRunFlags(args)
	if err != nil {
		return err
	}
	if !service.Interactive() {
		setupFileLog()
	}
	s, err := service.New(&program{opts: opts}, serviceConfig(args))
	if err != nil {
		return err
	}
	return s.Run()
}

func installCmd(args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	verbose := fs.Bool("v", false, "ayrıntılı log")
	fs.Bool("pause", false, "bitince Enter bekle")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !isAdmin() {
		return elevate(append([]string{"install"}, args...))
	}

	fmt.Println("==> discord-dns kuruluyor")
	var runArgs []string
	if *verbose {
		runArgs = append(runArgs, "-v")
	}
	s, err := newService(runArgs)
	if err != nil {
		return err
	}

	removeLegacy()
	if err := retireService(s); err != nil {
		return err
	}

	fmt.Println("    dosyalar kopyalanıyor:", installedExePath())
	if err := waitFor(15*time.Second, func() error { return copySelf(installedExePath()) }); err != nil {
		return fmt.Errorf("program kopyalanamadı: %w", err)
	}
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(domainsFilePath()); errors.Is(err, os.ErrNotExist) {
		os.WriteFile(domainsFilePath(), []byte(domainsFileTemplate), 0o644)
	}

	fmt.Println("    servis kaydediliyor")
	if err := s.Install(); err != nil {
		return fmt.Errorf("servis kurulamadı: %w", err)
	}
	fmt.Println("    servis başlatılıyor")
	if err := s.Start(); err != nil {
		return errors.Join(fmt.Errorf("servis başlatılamadı: %w", err), retireService(s))
	}
	err = waitFor(25*time.Second, func() error {
		if err := checkDNS("127.0.0.1:53", net.ParseIP(defaultFakeIP)); err != nil {
			return err
		}
		return checkRouting()
	})
	if err != nil {
		printLogTail(15)
		return errors.Join(fmt.Errorf("Discord DNS doğrulanamadı: %w", err), retireService(s))
	}
	fmt.Println("Kurulum tamam. Discord DNS yönlendirmesi doğrulandı.")
	fmt.Println("Discord açıksa tamamen kapatıp yeniden aç.")
	fmt.Printf("Durum:     %s status\n", installedExePath())
	fmt.Printf("Kaldırmak: %s uninstall\n", installedExePath())
	pauseIfNeeded(args)
	return nil
}

func uninstallCmd(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.Bool("pause", false, "bitince Enter bekle")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !isAdmin() {
		return elevate(append([]string{"uninstall"}, args...))
	}

	fmt.Println("==> discord-dns kaldırılıyor")
	s, err := newService(nil)
	if err != nil {
		return err
	}
	if err := retireService(s); err != nil {
		return err
	}
	removeLegacy()
	if err := removeInstalledExe(); err != nil {
		return err
	}
	fmt.Println("Discord DNS kaldırıldı. Kullanıcı dosyaları ve eski yedekler korundu.")
	pauseIfNeeded(args)
	return nil
}

func statusCmd(args []string) error {
	s, err := newService(nil)
	if err != nil {
		return err
	}
	installed := true
	if _, err := os.Stat(installedExePath()); err != nil {
		installed = false
	}
	if _, err := s.Status(); errors.Is(err, service.ErrNotInstalled) {
		installed = false
	}

	fmt.Println("discord-dns", version, "durumu")
	if !installed {
		fmt.Println("  Kurulu değil. Kurmak için programı çalıştır.")
		pauseIfNeeded(args)
		return nil
	}
	if err := checkDNS("127.0.0.1:53", net.ParseIP(defaultFakeIP)); err != nil {
		fmt.Printf("  Servis:  ÇALIŞMIYOR (%v)\n", err)
	} else {
		fmt.Println("  Servis:  çalışıyor")
	}
	if err := checkRouting(); err != nil {
		fmt.Println("  Discord yönlendirme:", err)
	} else {
		fmt.Println("  Discord yönlendirme etkin")
	}
	fmt.Println("  Log:", logFilePath())
	printLogTail(15)
	pauseIfNeeded(args)
	return nil
}

const domainsFileTemplate = `# Sistem kuralları yalnızca yerleşik Discord listesine uygulanır.
# Ek alanlar sadece -no-system-dns ile elle başlatıldığında kullanılır.
`

func domainsFilePath() string { return filepath.Join(stateDir(), "domains.txt") }
func dnsStatePath() string    { return filepath.Join(stateDir(), "dns-state.json") }

func copySelf(dst string) error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(src); err == nil {
		src = r
	}
	if samePath(src, dst) {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func setupFileLog() {
	path := logFilePath()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if fi, err := os.Stat(path); err == nil && fi.Size() > 5<<20 {
		os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(f)
}

func printLogTail(n int) {
	f, err := os.Open(logFilePath())
	if err != nil {
		return
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if len(lines) > n {
			lines = lines[1:]
		}
	}
	if len(lines) == 0 {
		return
	}
	fmt.Println("  Son log satırları:")
	for _, l := range lines {
		fmt.Println("    " + l)
	}
}

func pauseIfNeeded(args []string) {
	pause := runtime.GOOS == "windows" && len(os.Args) == 1
	for _, a := range args {
		if a == "-pause" || a == "--pause" {
			pause = true
		}
	}
	if !pause {
		return
	}
	fmt.Print("\nKapatmak için Enter'a bas...")
	bufio.NewReader(os.Stdin).ReadString('\n')
}
