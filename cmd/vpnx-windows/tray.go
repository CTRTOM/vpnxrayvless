//go:build windows

package main

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Tray icon: closing or minimising the window hides it to the notification
// area; the VPN keeps running. The icon's menu opens the window, connects or
// disconnects, and quits.

const (
	wmClose        = 0x0010
	wmSize         = 0x0005
	wmCommand      = 0x0111
	wmLButtonUp    = 0x0202
	wmLButtonDbl   = 0x0203
	wmRButtonUp    = 0x0205
	wmTray         = 0x8000 + 1 // WM_APP+1
	sizeMinimized  = 1
	swHide         = 0
	swShow         = 5
	swRestore      = 9
	nimAdd         = 0
	nimModify      = 1
	nimDelete      = 2
	nifMessage     = 0x1
	nifIcon        = 0x2
	nifTip         = 0x4
	nifInfo        = 0x10
	niifInfo       = 0x1
	mfString       = 0x0
	mfSeparator    = 0x800
	mfGrayed       = 0x1
	tpmRightButton = 0x2
	tpmNoNotify    = 0x80
	tpmReturnCmd   = 0x100
	gwlpWndProc    = ^uintptr(3) // -4

	cmdOpen   = 1
	cmdToggle = 2
	cmdQuit   = 3
)

var (
	pShellNotifyIcon     = shell32.NewProc("Shell_NotifyIconW")
	pSetWindowLongPtr    = user32.NewProc("SetWindowLongPtrW")
	pCallWindowProc      = user32.NewProc("CallWindowProcW")
	pShowWindow          = user32.NewProc("ShowWindow")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pIsIconic            = user32.NewProc("IsIconic")
	pCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenu          = user32.NewProc("AppendMenuW")
	pTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	pDestroyMenu         = user32.NewProc("DestroyMenu")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pPostMessage         = user32.NewProc("PostMessageW")
	pLoadIcon            = user32.NewProc("LoadIconW")
	pRegisterWindowMsg   = user32.NewProc("RegisterWindowMessageW")
	pFindWindow          = user32.NewProc("FindWindowW")
	pGetModuleHandle     = kernel32.NewProc("GetModuleHandleW")
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type tray struct {
	a        *app
	hwnd     uintptr
	oldProc  uintptr
	icon     uintptr
	created  uint32 // "TaskbarCreated": Explorer restarted, re-add the icon
	mu       sync.Mutex
	tip      string
	quitting bool
	hinted   bool
}

var theTray *tray

func newTray(a *app, hwnd uintptr) *tray {
	t := &tray{a: a, hwnd: hwnd, tip: "VPNX — отключено"}
	h, _, _ := pGetModuleHandle.Call(0)
	t.icon, _, _ = pLoadIcon.Call(h, 1) // RT_GROUP_ICON #1
	name, _ := windows.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := pRegisterWindowMsg.Call(uintptr(unsafe.Pointer(name)))
	t.created = uint32(r)
	theTray = t
	t.oldProc, _, _ = pSetWindowLongPtr.Call(hwnd, gwlpWndProc, windows.NewCallback(trayWndProc))
	t.notify(nimAdd, "", "")
	return t
}

func (t *tray) notify(op uintptr, title, info string) {
	t.mu.Lock()
	tip := t.tip
	t.mu.Unlock()
	d := notifyIconData{HWnd: t.hwnd, UID: 1, UFlags: nifMessage | nifIcon | nifTip, UCallbackMessage: wmTray, HIcon: t.icon}
	d.CbSize = uint32(unsafe.Sizeof(d))
	copyUTF16(d.SzTip[:], tip)
	if info != "" {
		d.UFlags |= nifInfo
		d.DwInfoFlags = niifInfo
		copyUTF16(d.SzInfoTitle[:], title)
		copyUTF16(d.SzInfo[:], info)
	}
	pShellNotifyIcon.Call(op, uintptr(unsafe.Pointer(&d)))
}

func copyUTF16(dst []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	if len(u) > len(dst) {
		u = u[:len(dst)-1]
		u = append(u, 0)
	}
	copy(dst, u)
}

// setStatus updates the tooltip ("VPNX — подключено: …").
func (t *tray) setStatus(text string) {
	t.mu.Lock()
	t.tip = "VPNX — " + text
	t.mu.Unlock()
	t.notify(nimModify, "", "")
}

func (t *tray) remove() { t.notify(nimDelete, "", "") }

func (t *tray) show() {
	pShowWindow.Call(t.hwnd, swShow)
	if r, _, _ := pIsIconic.Call(t.hwnd); r != 0 {
		pShowWindow.Call(t.hwnd, swRestore)
	}
	pSetForegroundWindow.Call(t.hwnd)
}

func (t *tray) hide() {
	pShowWindow.Call(t.hwnd, swHide)
	if !t.hinted {
		t.hinted = true
		t.notify(nimModify, "VPNX работает в фоне", "Значок в области уведомлений: открыть окно, подключить или выйти.")
	}
}

// quit closes the window for real (the app then disconnects and exits).
func (t *tray) quit() {
	t.quitting = true
	t.remove()
	pPostMessage.Call(t.hwnd, wmClose, 0, 0)
}

func (t *tray) menu() {
	m, _, _ := pCreatePopupMenu.Call()
	defer pDestroyMenu.Call(m)
	add := func(id uintptr, flags uintptr, text string) {
		p, _ := windows.UTF16PtrFromString(text)
		pAppendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(p)))
	}
	add(cmdOpen, mfString, "Открыть VPNX")
	t.a.mu.Lock()
	st := t.a.status
	t.a.mu.Unlock()
	switch st {
	case "on":
		add(cmdToggle, mfString, "Отключить")
	case "connecting":
		add(cmdToggle, mfString, "Отменить подключение")
	default:
		add(cmdToggle, mfString, "Подключить")
	}
	add(0, mfSeparator, "")
	add(cmdQuit, mfString, "Выход")
	var pt struct{ X, Y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(t.hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(m, tpmRightButton|tpmNoNotify|tpmReturnCmd, uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	switch cmd {
	case cmdOpen:
		t.show()
	case cmdToggle:
		if st == "on" || st == "connecting" {
			go t.a.disconnect()
		} else {
			go t.a.connect()
		}
	case cmdQuit:
		t.quit()
	}
}

func trayWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	t := theTray
	switch {
	case msg == wmClose && !t.quitting:
		t.hide()
		return 0
	case msg == wmSize && wp == sizeMinimized:
		r, _, _ := pCallWindowProc.Call(t.oldProc, hwnd, msg, wp, lp)
		t.hide()
		return r
	case msg == wmTray:
		switch lp & 0xffff {
		case wmLButtonUp, wmLButtonDbl:
			t.show()
		case wmRButtonUp:
			t.menu()
		}
		return 0
	case t.created != 0 && uint32(msg) == t.created:
		t.notify(nimAdd, "", "")
	}
	r, _, _ := pCallWindowProc.Call(t.oldProc, hwnd, msg, wp, lp)
	return r
}

// showRunning brings an already running VPNX window to the front.
func showRunning() bool {
	title, _ := windows.UTF16PtrFromString("VPNX")
	h, _, _ := pFindWindow.Call(0, uintptr(unsafe.Pointer(title)))
	if h == 0 {
		return false
	}
	pShowWindow.Call(h, swShow)
	pShowWindow.Call(h, swRestore)
	pSetForegroundWindow.Call(h)
	return true
}
