//go:build windows

// VPNX for Windows: GUI (WebView2) + Xray-core TUN.
package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"vpnx/internal/deploy"
	"vpnx/internal/engine"
	"vpnx/internal/probe"
	"vpnx/internal/profile"
	"vpnx/internal/qr"
	"vpnx/internal/xcfg"
)

var version = "dev"

//go:embed ui/index.html
var indexHTML string

//go:embed wintun.dll
var wintunDLL []byte

var errNoLinks = errors.New("ссылки vless:// не найдены")

type app struct {
	w       webview2.WebView
	dataDir string
	store   *store

	mu         sync.Mutex
	tun        *tunnel
	status     string // off, connecting, on, error
	statusErr  string
	since      time.Time
	connected  string // server id
	deployStop context.CancelFunc
	logs       []string
	tray       *tray
}

func main() {
	mutexName, _ := windows.UTF16PtrFromString("Global\\VPNX-single-instance")
	if _, err := windows.CreateMutex(nil, false, mutexName); errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if !showRunning() {
			msgBox("VPNX уже запущен.")
		}
		return
	}
	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "VPNX")
	os.MkdirAll(dataDir, 0o700)
	ensureWintun()

	a := &app{dataDir: dataDir, store: newStore(dataDir), status: "off"}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  filepath.Join(dataDir, "webview"),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "VPNX",
			Width:  980,
			Height: 720,
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		msgBox("Для работы VPNX нужен Microsoft Edge WebView2 Runtime.\nОн будет открыт в браузере — установите его и запустите VPNX снова.")
		openURL("https://go.microsoft.com/fwlink/p/?LinkId=2124703")
		return
	}
	a.w = w
	defer w.Destroy()
	w.SetSize(980, 720, webview2.HintMin)
	a.bind()
	w.SetHtml(strings.Replace(indexHTML, "{{VERSION}}", version+" · Xray "+engine.Version(), 1))
	a.tray = newTray(a, uintptr(w.Window()))
	w.Run()
	a.tray.remove()
	a.disconnect()
}

func ensureWintun() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	p := filepath.Join(filepath.Dir(exe), "wintun.dll")
	if fi, err := os.Stat(p); err == nil && fi.Size() == int64(len(wintunDLL)) {
		return
	}
	os.WriteFile(p, wintunDLL, 0o644)
}

func (a *app) log(s string) {
	a.mu.Lock()
	line := time.Now().Format("15:04:05 ") + s
	a.logs = append(a.logs, line)
	if len(a.logs) > 500 {
		a.logs = a.logs[len(a.logs)-500:]
	}
	a.mu.Unlock()
	a.emit("log", line)
}

func (a *app) emit(kind string, data any) {
	b, _ := json.Marshal(map[string]any{"type": kind, "data": data})
	a.w.Dispatch(func() { a.w.Eval("window.onGoEvent && window.onGoEvent(" + string(b) + ")") })
}

type statusView struct {
	Status    string `json:"status"`
	Error     string `json:"error"`
	Since     int64  `json:"since"`
	Connected string `json:"connected"`
}

func (a *app) statusLocked() statusView {
	v := statusView{Status: a.status, Error: a.statusErr, Connected: a.connected}
	if !a.since.IsZero() {
		v.Since = a.since.UnixMilli()
	}
	return v
}

func (a *app) setStatus(st, errText string) {
	a.mu.Lock()
	a.status, a.statusErr = st, errText
	if st == "on" {
		a.since = time.Now()
	} else {
		a.since = time.Time{}
	}
	v := a.statusLocked()
	name := ""
	if a.connected == "dpi-only" {
		name = "Обход DPI (без VPS)"
	} else {
		for _, srv := range a.store.get().Servers {
			if srv.ID == a.connected {
				name = srv.Name
			}
		}
	}
	t := a.tray
	a.mu.Unlock()
	a.emit("status", v)
	if t != nil {
		switch st {
		case "on":
			t.setStatus("подключено: " + name)
		case "connecting":
			t.setStatus("подключение…")
		case "error":
			t.setStatus("ошибка")
		default:
			t.setStatus("отключено")
		}
	}
}

func (a *app) bind() {
	w := a.w
	w.Bind("api_state", func() map[string]any {
		a.mu.Lock()
		st := a.statusLocked()
		logs := append([]string{}, a.logs...)
		a.mu.Unlock()
		return map[string]any{"state": a.store.get(), "status": st, "logs": logs}
	})
	w.Bind("api_saveSettings", func(s xcfg.Settings) error {
		if err := a.store.update(func(st *State) { st.Settings = s }); err != nil {
			return err
		}
		a.reconnectIfActive()
		return nil
	})
	w.Bind("api_setFailover", func(on bool) error {
		return a.store.update(func(st *State) { st.Settings.NoFailover = !on })
	})
	w.Bind("api_import", func(text string) (int, error) {
		return a.store.addLinks(text, nil)
	})
	w.Bind("api_select", func(id string) error {
		err := a.store.update(func(st *State) { st.Selected = id })
		a.reconnectIfActive()
		return err
	})
	w.Bind("api_rename", func(id, name string) error {
		return a.store.update(func(st *State) {
			for i := range st.Servers {
				if st.Servers[i].ID == id && strings.TrimSpace(name) != "" {
					st.Servers[i].Name = strings.TrimSpace(name)
				}
			}
		})
	})
	w.Bind("api_delete", func(id string) error {
		a.mu.Lock()
		active := a.connected == id && a.tun != nil
		a.mu.Unlock()
		if active {
			a.disconnect()
		}
		return a.store.update(func(st *State) {
			out := st.Servers[:0]
			for _, s := range st.Servers {
				if s.ID != id {
					out = append(out, s)
				}
			}
			st.Servers = out
			if st.Selected == id {
				st.Selected = ""
				if len(out) > 0 {
					st.Selected = out[0].ID
				}
			}
		})
	})
	w.Bind("api_connect", func() { go a.connect() })
	w.Bind("api_disconnect", func() { go a.disconnect() })
	w.Bind("api_processes", listProcesses)
	w.Bind("api_copy", func(text string) error { return setClipboard(text) })
	w.Bind("api_paste", func() string { return getClipboard() })
	w.Bind("api_qr", func(text string) (string, error) {
		png, err := qr.PNG(text)
		if err != nil {
			return "", err
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
	})
	w.Bind("api_openLog", func() { openURL(filepath.Join(a.dataDir, "xray.log")) })
	w.Bind("api_hostkey", func(r deploy.Request) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			fp, err := deploy.HostKey(ctx, r)
			if err != nil {
				a.emit("hostkey", map[string]any{"error": err.Error()})
				return
			}
			key := fmt.Sprintf("%s:%d", strings.Trim(r.Host, "[] "), portOr(r.Port, 22))
			known := a.store.get().KnownHosts[key]
			a.emit("hostkey", map[string]any{"fingerprint": fp, "known": known == fp, "changed": known != "" && known != fp})
		}()
	})
	w.Bind("api_deploy", func(r deploy.Request) {
		ctx, cancel := context.WithCancel(context.Background())
		a.mu.Lock()
		if a.deployStop != nil {
			a.deployStop()
		}
		a.deployStop = cancel
		a.mu.Unlock()
		go a.deploy(ctx, r)
	})
	w.Bind("api_cancelDeploy", func() {
		a.mu.Lock()
		if a.deployStop != nil {
			a.deployStop()
		}
		a.mu.Unlock()
	})
}

func portOr(p, d int) int {
	if p == 0 {
		return d
	}
	return p
}

func (a *app) deploy(ctx context.Context, r deploy.Request) {
	res, err := deploy.Run(ctx, r, func(s string) { a.emit("deploylog", s) })
	if err != nil {
		a.emit("deploydone", map[string]any{"error": err.Error()})
		return
	}
	key := fmt.Sprintf("%s:%d", strings.Trim(r.Host, "[] "), portOr(r.Port, 22))
	a.store.update(func(st *State) { st.KnownHosts[key] = res.Fingerprint })
	added := 0
	if r.Action == "install" || r.Action == "add" || r.Action == "list" {
		var text []string
		for _, l := range res.Links {
			text = append(text, l.URL)
		}
		if len(text) > 0 {
			added, _ = a.store.addLinks(strings.Join(text, "\n"), &Server{SSHHost: r.Host, SSHPort: portOr(r.Port, 22), SSHUser: r.User})
		}
	}
	a.emit("deploydone", map[string]any{"links": res.Links, "added": added, "action": r.Action, "problems": res.Problems})
}

func (a *app) connect() {
	a.mu.Lock()
	if a.status == "connecting" {
		a.mu.Unlock()
		return
	}
	old := a.tun
	a.tun = nil
	a.mu.Unlock()
	if old != nil {
		old.stop()
	}
	st := a.store.get()
	srv := st.selected()
	if srv == nil && !st.Settings.DPIBypass {
		a.setStatus("error", "Добавьте сервер или включите «Обход DPI» в разделе «Раздельный туннель»")
		return
	}
	a.setStatus("connecting", "")
	phys, err := defaultInterface()
	if err != nil {
		a.log("Ошибка: " + err.Error())
		a.setStatus("error", err.Error())
		return
	}

	if srv == nil {
		a.log("Запуск локального обхода DPI (без VPS) через адаптер " + phys.name)
		t, err := startTunnel(nil, st.Settings, a.dataDir, phys)
		if err != nil {
			a.log("Ошибка: " + err.Error())
			a.setStatus("error", err.Error())
			return
		}
		a.mu.Lock()
		a.tun = t
		a.connected = "dpi-only"
		a.mu.Unlock()
		a.log("Обход DPI включён")
		a.setStatus("on", "")
		go a.watch(t)
		return
	}

	first, err := profile.Parse(srv.Link)
	if err != nil {
		a.setStatus("error", err.Error())
		return
	}
	sockopt := map[string]any{"interface": phys.name}

	// the selected server first, then (failover) the others
	order := []Server{*srv}
	if !st.Settings.NoFailover {
		for _, s := range st.Servers {
			if s.ID != srv.ID {
				order = append(order, s)
			}
		}
	}
	var used *Server
	var p *profile.Profile
	for i := range order {
		s := &order[i]
		sp, err := profile.Parse(s.Link)
		if err != nil {
			continue
		}
		a.log("Подключение к " + s.Name + " (" + sp.Address + ")")
		v, ok := probe.Pick(sp, sockopt, a.log)
		if ok {
			used, p = s, v
			break
		}
		if i+1 < len(order) {
			a.log("Сервер " + s.Name + " недоступен, пробую следующий")
		}
	}
	if used == nil {
		a.log("Ни один сервер не прошёл проверку, подключаюсь к выбранному")
		used, p = srv, first
	}
	t, err := startTunnel(p, st.Settings, a.dataDir, phys)
	if err != nil {
		a.log("Ошибка: " + err.Error())
		a.setStatus("error", err.Error())
		return
	}
	// remember what worked in the server's link
	if l := probe.Remember(used.Link, p); l != used.Link {
		a.store.update(func(st *State) {
			for i := range st.Servers {
				if st.Servers[i].ID == used.ID {
					st.Servers[i].Link = l
				}
			}
		})
	}
	a.mu.Lock()
	a.tun = t
	a.connected = used.ID
	a.mu.Unlock()
	a.log("Подключено к " + used.Name + " через адаптер " + t.phys.name)
	a.setStatus("on", "")
	go a.watch(t)
}

// watch reconnects when the physical network changes (Wi-Fi ↔ Ethernet) or
// the server stops answering (checked every minute, two failures in a row).
func (a *app) watch(t *tunnel) {
	fails := 0
	for tick := 1; ; tick++ {
		time.Sleep(5 * time.Second)
		a.mu.Lock()
		cur := a.tun
		a.mu.Unlock()
		if cur != t {
			return
		}
		phys, err := defaultInterface()
		if err == nil && phys.index != t.phys.index {
			a.log("Сеть изменилась (" + phys.name + "), переподключение")
			a.connect()
			return
		}
		if tick%12 != 0 || t.profile == nil {
			continue
		}
		if err := probe.Check(t.profile, map[string]any{"interface": t.phys.name}); err != nil {
			fails++
			if fails >= 2 {
				a.mu.Lock()
				cur = a.tun
				a.mu.Unlock()
				if cur != t {
					return
				}
				a.log("Сервер не отвечает (" + err.Error() + "), переподключение")
				a.connect()
				return
			}
		} else {
			fails = 0
		}
	}
}

func (a *app) disconnect() {
	a.mu.Lock()
	t := a.tun
	a.tun = nil
	a.connected = ""
	a.mu.Unlock()
	if t != nil {
		t.stop()
		a.log("Отключено")
	}
	a.setStatus("off", "")
}

func (a *app) reconnectIfActive() {
	a.mu.Lock()
	active := a.tun != nil
	a.mu.Unlock()
	if active {
		go a.connect()
	}
}

func listProcesses() []string {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	seen := map[string]bool{}
	var out []string
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		name := windows.UTF16ToString(e.ExeFile[:])
		low := strings.ToLower(name)
		if !strings.HasSuffix(low, ".exe") || seen[low] || systemProcess[low] {
			continue
		}
		seen[low] = true
		out = append(out, name)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

var systemProcess = map[string]bool{
	"system": true, "smss.exe": true, "csrss.exe": true, "wininit.exe": true, "services.exe": true,
	"lsass.exe": true, "winlogon.exe": true, "fontdrvhost.exe": true, "dwm.exe": true, "svchost.exe": true,
	"conhost.exe": true, "sihost.exe": true, "taskhostw.exe": true, "ctfmon.exe": true, "runtimebroker.exe": true,
	"dllhost.exe": true, "registry": true, "memory compression": true, "vpnx.exe": true, "msedgewebview2.exe": true,
	"searchindexer.exe": true, "wmiprvse.exe": true, "spoolsv.exe": true, "audiodg.exe": true, "lsaiso.exe": true,
}

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	kernel32        = windows.NewLazySystemDLL("kernel32.dll")
	shell32         = windows.NewLazySystemDLL("shell32.dll")
	pMessageBox     = user32.NewProc("MessageBoxW")
	pOpenClipboard  = user32.NewProc("OpenClipboard")
	pCloseClipboard = user32.NewProc("CloseClipboard")
	pEmptyClipboard = user32.NewProc("EmptyClipboard")
	pSetClipboard   = user32.NewProc("SetClipboardData")
	pGetClipboard   = user32.NewProc("GetClipboardData")
	pGlobalAlloc    = kernel32.NewProc("GlobalAlloc")
	pGlobalLock     = kernel32.NewProc("GlobalLock")
	pGlobalUnlock   = kernel32.NewProc("GlobalUnlock")
	pShellExecute   = shell32.NewProc("ShellExecuteW")
)

func msgBox(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("VPNX")
	pMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x40)
}

func openURL(u string) {
	verb, _ := windows.UTF16PtrFromString("open")
	p, _ := windows.UTF16PtrFromString(u)
	pShellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(p)), 0, 0, 1)
}

const cfUnicodeText = 13

func setClipboard(text string) error {
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		return errors.New("буфер обмена занят")
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	size := uintptr(len(u) * 2)
	h, _, _ := pGlobalAlloc.Call(0x0002, size) // GMEM_MOVEABLE
	if h == 0 {
		return errors.New("GlobalAlloc")
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return errors.New("GlobalLock")
	}
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(u)), u)
	pGlobalUnlock.Call(h)
	if r, _, _ := pSetClipboard.Call(cfUnicodeText, h); r == 0 {
		return errors.New("SetClipboardData")
	}
	return nil
}

func getClipboard() string {
	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		return ""
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboard.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	var n int
	for p := ptr; *(*uint16)(unsafe.Pointer(p)) != 0 && n < 1<<20; p += 2 {
		n++
	}
	return windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), n))
}
