package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
	"vpnx/clientconfig"
	"vpnx/server"
)

//go:embed client.ps1
var dialog string

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
	ctrlBreakEvent        = 1
)

type settings struct {
	Profile string `json:"profile"`
	clientconfig.Rules
}

type guiCommand struct {
	Action      string                 `json:"action"`
	Profile     string                 `json:"profile"`
	Apps        []string               `json:"apps"`
	Sites       []string               `json:"sites"`
	DisableIPv6 bool                   `json:"disableIpv6"`
	DPI         clientconfig.DPIBypass `json:"dpi"`
	IP          string                 `json:"ip"`
	Port        string                 `json:"port"`
	Password    string                 `json:"password"`
	Key         string                 `json:"key"`
	SNI         string                 `json:"sni"`
}

type guiEvent struct {
	Type      string `json:"type"`
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	Connected bool   `json:"connected,omitempty"`
	Busy      bool   `json:"busy,omitempty"`
}

func message(title, body string, flags uintptr) uintptr {
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(body)
	r, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), flags)
	return r
}

func isAdmin() bool {
	admin, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("IsUserAnAdmin").Call()
	return admin != 0
}

func shellExecuteRunAs(exe, args string) error {
	verb, _ := syscall.UTF16PtrFromString("runas")
	path, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := syscall.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	rc, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(
		0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(params)), 0, 0,
	)
	if rc <= 32 {
		return errors.New("требуются права администратора для Wintun")
	}
	return nil
}

func stopProcessCleanly(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	pid := uintptr(cmd.Process.Pid)
	// A windowsgui process has no console; attach to the child's hidden console so CTRL_BREAK_EVENT is delivered.
	_, _, _ = kernel32.NewProc("FreeConsole").Call()
	r, _, _ := kernel32.NewProc("AttachConsole").Call(pid)
	if r != 0 {
		setHandler := kernel32.NewProc("SetConsoleCtrlHandler")
		_, _, _ = setHandler.Call(0, 1)
		_, _, _ = kernel32.NewProc("GenerateConsoleCtrlEvent").Call(ctrlBreakEvent, pid)
		_, _, _ = kernel32.NewProc("FreeConsole").Call()
		_, _, _ = setHandler.Call(0, 0)
	}
}

// cleanupStaleWintun releases any leftover "VPNX" Wintun adapter handle left by a crashed/killed process.
func cleanupStaleWintun(dir, adapterName string) {
	dllPath := filepath.Join(dir, "wintun.dll")
	if _, err := os.Stat(dllPath); err != nil {
		return
	}
	wintun := syscall.NewLazyDLL(dllPath)
	openProc := wintun.NewProc("WintunOpenAdapter")
	closeProc := wintun.NewProc("WintunCloseAdapter")
	if openProc.Find() != nil || closeProc.Find() != nil {
		return
	}
	namePtr, err := syscall.UTF16PtrFromString(adapterName)
	if err != nil {
		return
	}
	handle, _, _ := openProc.Call(uintptr(unsafe.Pointer(namePtr)))
	if handle != 0 {
		_, _, _ = closeProc.Call(handle)
	}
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

func runXrayOnce(self string, config []byte, logFn func(string)) (*exec.Cmd, chan error, *atomic.Bool, error) {
	dir := filepath.Dir(self)
	cleanupStaleWintun(dir, "VPNX")
	core := exec.Command(filepath.Join(dir, "xray.exe"), "run", "-format", "json", "-c", "stdin:")
	core.Dir = dir
	core.Stdin = bytes.NewReader(config)
	core.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup | createNoWindow,
		HideWindow:    true,
	}
	pr, pw := io.Pipe()
	core.Stdout = pw
	core.Stderr = pw
	if err := core.Start(); err != nil {
		pw.Close()
		pr.Close()
		return nil, nil, nil, err
	}
	var alreadyExists atomic.Bool
	var scanWg sync.WaitGroup
	scanWg.Add(1)
	go func() {
		defer scanWg.Done()
		defer pr.Close()
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			line := sc.Text()
			if strings.Contains(line, "Cannot create a file when that file already exists") ||
				strings.Contains(line, "file already exists") {
				alreadyExists.Store(true)
			}
			logFn(line)
		}
	}()
	done := make(chan error, 1)
	go func() {
		err := core.Wait()
		pw.Close()
		scanWg.Wait()
		done <- err
	}()
	return core, done, &alreadyExists, nil
}

// runXray starts xray.exe and transparently retries if Windows hasn't finished tearing down a stale Wintun adapter.
func runXray(self string, config []byte, logFn func(string)) (*exec.Cmd, chan error, error) {
	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		core, done, existsFlag, err := runXrayOnce(self, config, logFn)
		if err != nil {
			return nil, nil, err
		}
		select {
		case runErr := <-done:
			if runErr != nil && existsFlag.Load() && attempt < maxAttempts {
				logFn("Адаптер Wintun занят, повторный запуск…")
				cleanupStaleWintun(filepath.Dir(self), "VPNX")
				time.Sleep(800 * time.Millisecond)
				continue
			}
			// Already exited — return a pre-filled done channel so caller handles the error normally.
			finished := make(chan error, 1)
			finished <- runErr
			return core, finished, nil
		case <-time.After(1500 * time.Millisecond):
			// Survived past Wintun adapter initialization.
			return core, done, nil
		}
	}
	return nil, nil, errors.New("не удалось инициализировать адаптер Wintun")
}

// Elevated worker mode: receives Xray config over localhost TCP authenticated with a one-time token,
// streams Xray logs back, and performs clean CTRL_BREAK shutdown on "stop" or disconnect.
func runElevatedTunnel(portStr, token string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+portStr, 10*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	var writeMu sync.Mutex
	sendLine := func(line string) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_, _ = io.WriteString(conn, line+"\n")
	}
	sendLine("AUTH " + token)
	reader := bufio.NewReader(conn)
	cfgLine, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	config, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cfgLine))
	if err != nil {
		return err
	}
	core, done, err := runXray(self, config, func(line string) {
		sendLine("LOG " + line)
	})
	if err != nil {
		sendLine("ERR " + err.Error())
		return err
	}
	sendLine("READY")

	stopReq := make(chan struct{})
	go func() {
		defer close(stopReq)
		for {
			line, err := reader.ReadString('\n')
			if err != nil || strings.TrimSpace(line) == "STOP" {
				return
			}
		}
	}()

	select {
	case err := <-done:
		if err != nil {
			sendLine("ERR " + err.Error())
		} else {
			sendLine("EXIT")
		}
		return nil
	case <-stopReq:
		stopProcessCleanly(core)
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			_ = core.Process.Kill()
			<-done
		}
		sendLine("EXIT")
		return nil
	}
}

type tunnelHandle struct {
	mu      sync.Mutex
	stopFn  func()
	running bool
}

func (t *tunnelHandle) stop() {
	t.mu.Lock()
	fn := t.stopFn
	t.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func randomToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func runGUI() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "VPNX")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	settingsPath := filepath.Join(dir, "settings.json")
	var prefs settings
	var startupWarn string
	if data, e := os.ReadFile(settingsPath); e == nil {
		if e = json.Unmarshal(data, &prefs); e != nil {
			startupWarn = "Файл настроек повреждён и был сброшен."
			prefs = settings{}
		}
	}

	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	// Write UTF-8 BOM script file to avoid Windows CreateProcess 32KB command-line limit with -EncodedCommand.
	scriptFile, err := os.CreateTemp(dir, "ui-*.ps1")
	if err != nil {
		return err
	}
	scriptPath := scriptFile.Name()
	defer os.Remove(scriptPath)
	if _, err := scriptFile.WriteString("\xef\xbb\xbf" + dialog); err != nil {
		scriptFile.Close()
		return err
	}
	if err := scriptFile.Close(); err != nil {
		return err
	}

	ui := exec.Command(powershell, "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", scriptPath)
	ui.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
	uiIn, err := ui.StdinPipe()
	if err != nil {
		return err
	}
	uiOut, err := ui.StdoutPipe()
	if err != nil {
		return err
	}
	if err := ui.Start(); err != nil {
		return fmt.Errorf("окно VPNX: %w", err)
	}

	var sendMu sync.Mutex
	send := func(ev guiEvent) {
		data, err := json.Marshal(ev)
		if err != nil {
			return
		}
		sendMu.Lock()
		defer sendMu.Unlock()
		_, _ = uiIn.Write(append(data, '\n'))
	}

	initPayload := struct {
		settings
		Exe string `json:"exe"`
	}{settings: prefs, Exe: self}
	initJSON, _ := json.Marshal(initPayload)
	_, _ = uiIn.Write(append(initJSON, '\n'))
	if startupWarn != "" {
		send(guiEvent{Type: "log", Text: startupWarn})
	}

	tunnel := &tunnelHandle{}
	defer tunnel.stop()

	startTunnel := func(config []byte) {
		tunnel.mu.Lock()
		if tunnel.running {
			tunnel.mu.Unlock()
			return
		}
		tunnel.running = true
		tunnel.mu.Unlock()

		send(guiEvent{Type: "status", Text: "Запуск туннеля…", Connected: false, Busy: true})
		send(guiEvent{Type: "log", Text: "Запуск Xray Wintun…"})

		go func() {
			defer func() {
				tunnel.mu.Lock()
				tunnel.running = false
				tunnel.stopFn = nil
				tunnel.mu.Unlock()
				send(guiEvent{Type: "status", Text: "Отключено", Connected: false, Busy: false})
			}()

			if isAdmin() {
				core, done, err := runXray(self, config, func(line string) {
					send(guiEvent{Type: "log", Text: line})
				})
				if err != nil {
					send(guiEvent{Type: "error", Title: "Туннель", Text: err.Error()})
					return
				}
				var stopOnce sync.Once
				tunnel.mu.Lock()
				tunnel.stopFn = func() {
					stopOnce.Do(func() {
						send(guiEvent{Type: "log", Text: "Остановка туннеля…"})
						stopProcessCleanly(core)
						go func() {
							time.Sleep(4 * time.Second)
							_ = core.Process.Kill()
						}()
					})
				}
				tunnel.mu.Unlock()
				send(guiEvent{Type: "status", Text: "Подключено", Connected: true, Busy: false})
				if err := <-done; err != nil {
					send(guiEvent{Type: "log", Text: "Xray завершён: " + err.Error()})
				} else {
					send(guiEvent{Type: "log", Text: "Туннель остановлен."})
				}
				return
			}

			// Deferred UAC elevation: start elevated worker connected over authenticated loopback socket.
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				send(guiEvent{Type: "error", Title: "Туннель", Text: err.Error()})
				return
			}
			defer ln.Close()
			port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
			token := randomToken()
			if err := shellExecuteRunAs(self, "--tunnel "+port+" "+token); err != nil {
				send(guiEvent{Type: "error", Title: "Права администратора", Text: err.Error()})
				return
			}
			_ = ln.(*net.TCPListener).SetDeadline(time.Now().Add(30 * time.Second))
			conn, err := ln.Accept()
			if err != nil {
				send(guiEvent{Type: "error", Title: "Туннель", Text: "Не удалось подключиться к службе туннеля (возможно, отменён UAC)"})
				return
			}
			defer conn.Close()
			rd := bufio.NewReader(conn)
			authLine, err := rd.ReadString('\n')
			if err != nil || strings.TrimSpace(authLine) != "AUTH "+token {
				send(guiEvent{Type: "error", Title: "Туннель", Text: "Ошибка проверки локального соединения"})
				return
			}
			_, _ = io.WriteString(conn, base64.StdEncoding.EncodeToString(config)+"\n")

			var stopOnce sync.Once
			tunnel.mu.Lock()
			tunnel.stopFn = func() {
				stopOnce.Do(func() {
					send(guiEvent{Type: "log", Text: "Остановка туннеля…"})
					_, _ = io.WriteString(conn, "STOP\n")
				})
			}
			tunnel.mu.Unlock()

			for {
				line, err := rd.ReadString('\n')
				if err != nil {
					break
				}
				line = strings.TrimRight(line, "\r\n")
				switch {
				case line == "READY":
					send(guiEvent{Type: "status", Text: "Подключено", Connected: true, Busy: false})
				case strings.HasPrefix(line, "LOG "):
					send(guiEvent{Type: "log", Text: strings.TrimPrefix(line, "LOG ")})
				case strings.HasPrefix(line, "ERR "):
					send(guiEvent{Type: "error", Title: "Xray", Text: strings.TrimPrefix(line, "ERR ")})
				case line == "EXIT":
					send(guiEvent{Type: "log", Text: "Туннель остановлен."})
					return
				}
			}
		}()
	}

	scanner := bufio.NewScanner(uiOut)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		var c guiCommand
		if err := json.Unmarshal(scanner.Bytes(), &c); err != nil {
			continue
		}
		switch c.Action {
		case "quit":
			tunnel.stop()
			_ = uiIn.Close()
			_ = ui.Wait()
			return nil
		case "disconnect":
			tunnel.stop()
		case "save":
			c.Apps = clean(c.Apps)
			c.Sites = clean(c.Sites)
			c.DPI.Custom = clean(c.DPI.Custom)
			if _, err := clientconfig.Domains(c.Sites); err != nil {
				send(guiEvent{Type: "error", Title: "Домены VPN", Text: err.Error()})
				continue
			}
			if err := clientconfig.ValidateDPI(c.DPI); err != nil {
				send(guiEvent{Type: "error", Title: "Обход DPI", Text: err.Error()})
				continue
			}
			prefs = settings{
				Profile: c.Profile,
				Rules:   clientconfig.Rules{Apps: c.Apps, Sites: c.Sites, DisableIPv6: c.DisableIPv6, DPI: c.DPI},
			}
			if err := saveSettings(settingsPath, prefs); err != nil {
				send(guiEvent{Type: "error", Title: "Настройки", Text: err.Error()})
			} else {
				send(guiEvent{Type: "log", Text: "Настройки сохранены."})
			}
		case "install":
			go func(cmd guiCommand) {
				port, err := strconv.Atoi(cmd.Port)
				if err != nil {
					send(guiEvent{Type: "error", Title: "Установка на VPS", Text: "некорректный SSH-порт"})
					return
				}
				login := server.Login{IP: cmd.IP, Port: port, Password: cmd.Password, SNI: cmd.SNI}
				if cmd.Key != "" {
					data, err := os.ReadFile(cmd.Key)
					if err != nil {
						send(guiEvent{Type: "error", Title: "SSH-ключ", Text: err.Error()})
						return
					}
					login.Key = string(data)
				}
				send(guiEvent{Type: "status", Text: "Установка на VPS…", Connected: false, Busy: true})
				send(guiEvent{Type: "log", Text: "Подключение по SSH к " + cmd.IP + "…"})
				profile, err := server.Install(login, func(host, fp string) bool {
					return message("Ключ SSH-сервера", host+"\n\n"+fp+"\n\nСверьте отпечаток с консолью VPS. Он совпадает?", 0x124) == 6
				})
				if err != nil {
					send(guiEvent{Type: "status", Text: "Отключено", Connected: false, Busy: false})
					send(guiEvent{Type: "error", Title: "Установка на VPS", Text: err.Error()})
					return
				}
				f, err := os.CreateTemp(dir, "VPS-"+cmd.IP+"-*.vless")
				if err != nil {
					send(guiEvent{Type: "status", Text: "Отключено", Connected: false, Busy: false})
					send(guiEvent{Type: "error", Title: "Профиль", Text: err.Error()})
					return
				}
				_, wErr := f.WriteString(profile + "\n")
				cErr := f.Close()
				if wErr != nil || cErr != nil {
					os.Remove(f.Name())
					send(guiEvent{Type: "status", Text: "Отключено", Connected: false, Busy: false})
					send(guiEvent{Type: "error", Title: "Профиль", Text: "не удалось записать профиль"})
					return
				}
				prefs.Profile = f.Name()
				_ = saveSettings(settingsPath, prefs)
				send(guiEvent{Type: "profile", Text: f.Name()})
				send(guiEvent{Type: "status", Text: "Отключено", Connected: false, Busy: false})
				send(guiEvent{Type: "log", Text: "Профиль сохранён: " + f.Name()})
				send(guiEvent{Type: "info", Title: "VPNX", Text: "Установка завершена. Профиль сохранён:\n" + f.Name() + "\n\nНажмите «Подключить»."})
			}(c)
		case "connect":
			c.Apps = clean(c.Apps)
			c.Sites = clean(c.Sites)
			c.DPI.Custom = clean(c.DPI.Custom)
			if _, err := clientconfig.Domains(c.Sites); err != nil {
				send(guiEvent{Type: "error", Title: "Домены VPN", Text: err.Error()})
				continue
			}
			if err := clientconfig.ValidateDPI(c.DPI); err != nil {
				send(guiEvent{Type: "error", Title: "Обход DPI", Text: err.Error()})
				continue
			}
			prefs = settings{
				Profile: c.Profile,
				Rules:   clientconfig.Rules{Apps: c.Apps, Sites: c.Sites, DisableIPv6: c.DisableIPv6, DPI: c.DPI},
			}
			_ = saveSettings(settingsPath, prefs)
			var profileText string
			if strings.TrimSpace(c.Profile) != "" {
				profileData, err := os.ReadFile(c.Profile)
				if err != nil {
					send(guiEvent{Type: "error", Title: "Профиль", Text: err.Error()})
					continue
				}
				profileText = string(profileData)
			}
			config, err := clientconfig.Build("windows", profileText, prefs.Rules)
			if err != nil {
				send(guiEvent{Type: "error", Title: "Профиль", Text: err.Error()})
				continue
			}
			startTunnel(config)
		}
	}
	tunnel.stop()
	_ = ui.Wait()
	return nil
}

func main() {
	if len(os.Args) == 4 && os.Args[1] == "--tunnel" {
		if err := runElevatedTunnel(os.Args[2], os.Args[3]); err != nil {
			os.Exit(1)
		}
		return
	}
	if err := runGUI(); err != nil {
		message("VPNX", err.Error(), 0x10)
		os.Exit(1)
	}
}
