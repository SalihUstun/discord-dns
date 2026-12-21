package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func programFiles() string {
	if p := os.Getenv("ProgramFiles"); p != "" {
		return p
	}
	return `C:\Program Files`
}

func programData() string {
	if p := os.Getenv("ProgramData"); p != "" {
		return p
	}
	return `C:\ProgramData`
}

func installedExePath() string {
	return filepath.Join(programFiles(), "discord-dns", "discord-dns.exe")
}
func stateDir() string    { return filepath.Join(programData(), "discord-dns") }
func logFilePath() string { return filepath.Join(stateDir(), "discord-dns.log") }

func isAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func elevate(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args = append(args, "-pause")
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = windows.EscapeArg(a)
	}
	cwd, _ := os.Getwd()

	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	dir, _ := windows.UTF16PtrFromString(cwd)
	fmt.Println("Yönetici izni gerekiyor; açılan pencerede \"Evet\"e bas.")
	if err := windows.ShellExecute(0, verb, file, params, dir, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("yönetici izni alınamadı: %w", err)
	}
	os.Exit(0)
	return nil
}

func ensureLoopbackAlias(ip string) error {
	return errors.New("Windows'ta loopback alias desteklenmiyor")
}

func removeLoopbackAlias(ip string) {}

func removeLegacy() {}

const uninstallRegKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\discord-dns`

func removeInstalledExe() error {
	registry.DeleteKey(registry.LOCAL_MACHINE, uninstallRegKey)
	dir := filepath.Dir(installedExePath())
	self, _ := os.Executable()
	if samePath(self, installedExePath()) {
		cmd := exec.Command("cmd")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow: true,
			CmdLine:    `cmd /C "ping 127.0.0.1 -n 3 > nul & rmdir /S /Q "` + dir + `""`,
		}
		return cmd.Start()
	}
	err := os.RemoveAll(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func powershell(script string) (string, error) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; "+script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("powershell: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// Only built-in names enter the PowerShell script. Never import domains.txt as policy.
func nrptScript(action string) string {
	var names []string
	for _, d := range defaultDomains {
		names = append(names, "'"+d+"'", "'."+d+"'")
	}
	return `$ErrorActionPreference='Stop'
$names=@(` + strings.Join(names, ",") + `)
$tag='discord-dns:managed:8d4270cc-v1'
$action='` + action + `'
$rules=@(Get-DnsClientNrptRule)
$owned=@($rules | Where-Object {
 $_.Comment -eq $tag -and $_.DisplayName -eq 'Discord DNS' -and
 ($_.NameServers -join ',') -eq '127.0.0.1' -and
 !(Compare-Object $names @($_.Namespace))
})
if ($action -eq 'remove') {
 foreach($r in $owned){
  Remove-DnsClientNrptRule -Name $r.Name -Force
  if (Get-DnsClientNrptRule | Where-Object { $_.Name -eq $r.Name }) {throw 'NRPT cleanup failed'}
 }
 exit 0
}
foreach($r in $rules) {
 if ($owned -contains $r) {continue}
 foreach($n in $r.Namespace){
  $zone=$n.Trim('.')
  foreach($d in $names){
   $domain=$d.Trim('.')
   if ($zone -eq $domain -or $zone.EndsWith(".$domain") -or
       ($n.StartsWith('.') -and ($zone -eq '' -or $domain.EndsWith(".$zone")))){
    throw "NRPT conflict: $n"
   }
  }
 }
}
if (!$owned.Count) {
 if ($action -ne 'apply'){throw 'Discord DNS NRPT missing'}
 Add-DnsClientNrptRule -Namespace $names -NameServers '127.0.0.1' -DisplayName 'Discord DNS' -Comment $tag
}
`
}
func applySystemDNS() error   { _, err := powershell(nrptScript("apply")); return err }
func restoreSystemDNS() error { _, err := powershell(nrptScript("remove")); return err }
func verifyRules() error      { _, err := powershell(nrptScript("verify")); return err }

func checkLegacyDNS() error {
	if _, err := os.Stat(dnsStatePath()); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	_, err := powershell(`$ErrorActionPreference='Stop'
$old=Get-Content -Raw -LiteralPath (Join-Path $env:ProgramData 'discord-dns\dns-state.json') | ConvertFrom-Json
foreach($a in Get-NetAdapter){
 if ($old.PSObject.Properties.Name -contains $a.InterfaceGuid){
 foreach($dns in Get-DnsClientServerAddress -InterfaceIndex $a.ifIndex){
 if ($dns.ServerAddresses -contains '127.0.0.1' -or $dns.ServerAddresses -contains '::1'){throw "Legacy DNS: $($a.Name)"}
 }
 }
}`)
	return err
}
