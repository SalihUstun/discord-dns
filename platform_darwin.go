package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func installedExePath() string { return "/usr/local/bin/discord-dns" }
func stateDir() string         { return "/usr/local/etc/discord-dns" }
func logFilePath() string      { return "/var/log/discord-dns.log" }

func isAdmin() bool { return os.Geteuid() == 0 }

func elevate(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Println("Yönetici yetkisi gerekiyor, Mac şifreni gir:")
	cmd := exec.Command("sudo", append([]string{exe}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		return err
	}
	os.Exit(0)
	return nil
}

func ensureLoopbackAlias(ip string) error {
	out, err := exec.Command("/sbin/ifconfig", "lo0", "alias", ip, "up").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

func removeLoopbackAlias(ip string) {
	exec.Command("/sbin/ifconfig", "lo0", "-alias", ip).Run()
}

func removeInstalledExe() error {
	err := os.Remove(installedExePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

const legacyPlist = "/Library/LaunchDaemons/com.discorddns.plist"

func removeLegacy() {
	if _, err := os.Stat(legacyPlist); err != nil {
		return
	}
	fmt.Println("    eski kurulum (install.sh) kaldırılıyor")
	exec.Command("launchctl", "bootout", "system", legacyPlist).Run()
	os.Remove(legacyPlist)
}

const resolverDir = "/etc/resolver"
const resolverText = "# discord-dns managed v1\nnameserver 127.0.0.1\nport 53\n"

func ownsResolver(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	data, err := os.ReadFile(path)
	return string(data) == resolverText, err
}

func installResolvers(dir string, domains []string) (err error) {
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	var created []string
	defer func() {
		if err != nil {
			err = errors.Join(err, removeResolvers(dir, created))
		}
	}()
	for _, domain := range domains {
		path := filepath.Join(dir, domain)
		owned, e := ownsResolver(path)
		if e == nil {
			if !owned {
				return fmt.Errorf("mevcut DNS kuralı korunuyor: %s", path)
			}
			continue
		}
		if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		// Publish complete files without replacing an existing resolver.
		tmp, e := os.CreateTemp(filepath.Dir(dir), ".discord-dns-*")
		if e != nil {
			return e
		}
		defer os.Remove(tmp.Name())
		_, e = tmp.WriteString(resolverText)
		if e == nil {
			e = tmp.Chmod(0644)
		}
		if e = errors.Join(e, tmp.Close()); e != nil {
			return e
		}
		if e = os.Link(tmp.Name(), path); e != nil {
			return e
		}
		created = append(created, domain)
	}
	return nil
}

func removeResolvers(dir string, domains []string) error {
	var errs []error
	for _, domain := range domains {
		path := filepath.Join(dir, domain)
		owned, err := ownsResolver(path)
		if owned {
			err = os.Remove(path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
func applySystemDNS() error   { return installResolvers(resolverDir, defaultDomains) }
func restoreSystemDNS() error { return removeResolvers(resolverDir, defaultDomains) }
func verifyRules() error {
	for _, domain := range defaultDomains {
		ok, err := ownsResolver(filepath.Join(resolverDir, domain))
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("yönlendirme eksik: %s", domain)
		}
	}
	return nil
}

func checkLegacyDNS() error {
	data, err := os.ReadFile(dnsStatePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var old map[string][]string
	if err = json.Unmarshal(data, &old); err != nil {
		return err
	}
	list, err := exec.Command("/usr/sbin/networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(list), "\n") {
		name := strings.TrimPrefix(line, "*")
		if _, ok := old[name]; !ok {
			continue
		}
		out, err := exec.Command("/usr/sbin/networksetup", "-getdnsservers", name).Output()
		if err != nil {
			return fmt.Errorf("%s DNS okunamadı: %w", name, err)
		}
		if strings.TrimSpace(string(out)) == "127.0.0.1" {
			return fmt.Errorf("%s eski yerel DNS'i kullanıyor, yedek korundu: %s", name, dnsStatePath())
		}
	}
	return nil
}
