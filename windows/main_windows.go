package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
	"vpnx/clientconfig"
	"vpnx/server"
)

//go:embed client.ps1
var dialog string

type settings struct {
	Profile string `json:"profile"`
	clientconfig.Rules
}
type choice struct {
	settings
	Action, IP, Port, Password, Key string
}

func message(title, body string, flags uintptr) uintptr {
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(body)
	r, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), flags)
	return r
}
func clean(lines []string) []string {
	var result []string
	for _, s := range lines {
		if s = strings.TrimSpace(s); s != "" {
			result = append(result, s)
		}
	}
	return result
}
func saveSettings(path string, p settings) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	e := f.Close()
	if err != nil {
		return err
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func install(c choice, dir string) (string, error) {
	port, err := strconv.Atoi(c.Port)
	if err != nil {
		return "", errors.New("некорректный SSH-порт")
	}
	login := server.Login{IP: c.IP, Port: port, Password: c.Password}
	if c.Key != "" {
		data, err := os.ReadFile(c.Key)
		if err != nil {
			return "", err
		}
		login.Key = string(data)
	}
	fmt.Println("Установка на VPS. Дождитесь завершения…")
	profile, err := server.Install(login, func(host, fp string) bool {
		return message("Ключ SSH-сервера", host+"\n\n"+fp+"\n\nСверьте отпечаток с консолью VPS. Он совпадает?", 0x124) == 6
	})
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "VPS-"+c.IP+"-*.vless")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(profile + "\n")
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		os.Remove(f.Name())
		return "", errors.New("не удалось записать профиль")
	}
	return f.Name(), nil
}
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
			return errors.New("требуются права администратора для Wintun")
		}
		return nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "VPNX")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "settings.json")
	var prefs settings
	if data, e := os.ReadFile(path); e == nil {
		if err = json.Unmarshal(data, &prefs); err != nil {
			return err
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	// EncodedCommand preserves quotes and Russian labels across Windows argv parsing.
	var script bytes.Buffer
	if err := binary.Write(&script, binary.LittleEndian, utf16.Encode([]rune(dialog))); err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(script.Bytes())
	for {
		input, err := json.Marshal(prefs)
		if err != nil {
			return err
		}
		cmd := exec.Command(powershell, "-NoProfile", "-STA", "-EncodedCommand", encoded)
		cmd.Stdin = bytes.NewReader(input)
		cmd.Stderr = os.Stderr
		data, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("окно VPNX: %w", err)
		}
		if len(data) == 0 {
			return nil
		}
		var c choice
		if err = json.Unmarshal(data, &c); err != nil {
			return err
		}
		c.Apps = clean(c.Apps)
		c.Sites = clean(c.Sites)
		if _, err = clientconfig.Domains(c.Sites); err != nil {
			message("Домены VPN", err.Error(), 0x10)
			continue
		}
		if c.Action == "install" {
			profile, e := install(c, dir)
			if e != nil {
				message("Установка на VPS", e.Error(), 0x10)
				continue
			}
			c.Profile = profile
			message("VPNX", "Установка завершена. Профиль сохранён:\n"+profile+"\n\nНажмите «Подключить» в главном окне.", 0x40)
		}
		prefs = c.settings
		if err = saveSettings(path, prefs); err != nil {
			return err
		}
		if c.Action != "connect" {
			continue
		}
		profile, e := os.ReadFile(c.Profile)
		if e != nil {
			message("Профиль", e.Error(), 0x10)
			continue
		}
		config, e := clientconfig.Build("windows", string(profile), c.Rules)
		if e != nil {
			message("Профиль", e.Error(), 0x10)
			continue
		}
		core := exec.Command(filepath.Join(filepath.Dir(self), "xray.exe"), "run", "-format", "json", "-c", "stdin:")
		core.Dir = filepath.Dir(self)
		core.Stdin = bytes.NewReader(config)
		core.Stdout, core.Stderr = os.Stdout, os.Stderr
		interrupts := make(chan os.Signal, 1)
		signal.Notify(interrupts, os.Interrupt)
		defer signal.Stop(interrupts)
		fmt.Println("Запуск туннеля. Для отключения нажмите Ctrl+C.")
		return core.Run()
	}
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println("Нажмите Enter для выхода.")
		bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(1)
	}
}
