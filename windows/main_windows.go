// VPNX opens a private profile and runs Xray's native Windows TUN inbound.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"
)

var profileRE = regexp.MustCompile(`^vless://([0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})@([0-9.]+):443\?encryption=none&security=tls&type=tcp&pcs=([0-9a-f]{64})$`)

func run() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	shell := syscall.NewLazyDLL("shell32.dll")
	admin, _, _ := shell.NewProc("IsUserAnAdmin").Call()
	if admin == 0 {
		verb, _ := syscall.UTF16PtrFromString("runas")
		path, err := syscall.UTF16PtrFromString(self)
		if err != nil {
			return err
		}
		rc, _, _ := shell.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(path)), 0, 0, 1)
		if rc <= 32 {
			return errors.New("Требуются права администратора для создания VPN-интерфейса")
		}
		return nil
	}
	fmt.Println("VPNX · Выберите профиль с вашего VPS")
	dialog := `[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false)
Add-Type -AssemblyName System.Windows.Forms
$d = New-Object Windows.Forms.OpenFileDialog
$d.Filter = 'VPNX (*.vless)|*.vless'
if ($d.ShowDialog() -eq 'OK') { [Console]::Write($d.FileName) }`
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	selected, err := exec.Command(powershell, "-NoProfile", "-STA", "-Command", dialog).Output()
	if err != nil {
		return fmt.Errorf("Выбор профиля: %w", err)
	}
	if len(selected) == 0 {
		return nil
	}
	profile, err := os.ReadFile(string(selected))
	if err != nil {
		return err
	}
	fields := profileRE.FindStringSubmatch(strings.TrimSpace(string(profile)))
	if fields == nil {
		return errors.New("Нужен файл .vless из установщика VPNX")
	}
	addr, err := netip.ParseAddr(fields[2])
	if err != nil || !addr.Is4() {
		return errors.New("Некорректный IPv4 в профиле")
	}
	dir := filepath.Dir(self)
	config := strings.NewReplacer("__UUID__", fields[1], "__IP__", fields[2], "__PIN__", fields[3]).Replace(template)
	if !json.Valid([]byte(config)) {
		return errors.New("Некорректная конфигурация")
	}
	core := exec.Command(filepath.Join(dir, "xray.exe"), "run", "-format", "json", "-c", "stdin:")
	core.Dir = dir
	core.Stdin = strings.NewReader(config)
	core.Stdout, core.Stderr = os.Stdout, os.Stderr
	// Console Ctrl+C is delivered to both processes. Let Xray finish removing routes.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	fmt.Printf("Запуск туннеля к %s. Для отключения нажмите Ctrl+C.\n", addr)
	return core.Run()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println("Нажмите Enter для выхода.")
		bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(1)
	}
}
