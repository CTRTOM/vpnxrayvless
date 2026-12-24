//go:build windows

package main

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/xtls/xray-core/core"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"

	"vpnx/internal/engine"
	"vpnx/internal/geodata"
	"vpnx/internal/profile"
	"vpnx/internal/xcfg"
)

type physIface struct {
	index   uint32
	luid    winipcfg.LUID
	name    string
	gateway netip.Addr
}

// defaultInterface finds the interface of the best IPv4 default route, ignoring our TUN.
func defaultInterface() (*physIface, error) {
	rows, err := winipcfg.GetIPForwardTable2(windows.AF_INET)
	if err != nil {
		return nil, err
	}
	var best *physIface
	bestMetric := ^uint32(0)
	for i := range rows {
		r := &rows[i]
		if r.DestinationPrefix.PrefixLength != 0 {
			continue
		}
		ifc, err := net.InterfaceByIndex(int(r.InterfaceIndex))
		if err != nil || ifc.Name == xcfg.TunName || ifc.Flags&net.FlagUp == 0 {
			continue
		}
		m := r.Metric
		if ipif, err := r.InterfaceLUID.IPInterface(windows.AF_INET); err == nil {
			m += ipif.Metric
		}
		if m < bestMetric {
			bestMetric = m
			best = &physIface{index: r.InterfaceIndex, luid: r.InterfaceLUID, name: ifc.Name, gateway: r.NextHop.Addr()}
		}
	}
	if best == nil {
		return nil, errors.New("нет подключения к интернету (не найден основной сетевой адаптер)")
	}
	return best, nil
}

type tunnel struct {
	profile   *profile.Profile // the variant in use, for health checks
	inst      *core.Instance
	phys      *physIface
	hostRoute netip.Prefix
	tunLUID   winipcfg.LUID
	authSrv   *http.Server
}

func startReverseAuthProxy(target, password string) (*http.Server, string, error) {
	u, err := url.Parse("http://" + target)
	if err != nil {
		return nil, "", err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	want := []byte(password)
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, pass, ok := r.BasicAuth()
			if !ok || subtle.ConstantTimeCompare([]byte(pass), want) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="VPNX"`)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			proxy.ServeHTTP(w, r)
		}),
	}
	go srv.Serve(ln)
	return srv, ln.Addr().String(), nil
}

// startTunnel runs Xray for p (already probed) over the physical interface phys.
func startTunnel(p *profile.Profile, s xcfg.Settings, dataDir string, phys *physIface) (*tunnel, error) {
	var err error
	assets := filepath.Join(dataDir, "assets")
	if err := geodata.Extract(assets); err != nil {
		return nil, err
	}
	logFile := filepath.Join(dataDir, "xray.log")
	if fi, err := os.Stat(logFile); err == nil && fi.Size() > 2<<20 {
		os.Remove(logFile)
	}
	var authSrv *http.Server
	revListen := ""
	if p != nil && s.ReverseEnabled && s.ReversePassword != "" {
		if target := xcfg.NormalizeReverseTarget(s.ReverseTarget); target != "" {
			authSrv, revListen, err = startReverseAuthProxy(target, s.ReversePassword)
			if err != nil {
				return nil, fmt.Errorf("прокси авторизации: %w", err)
			}
		}
	}
	cfg, err := xcfg.Build(p, s, xcfg.Options{Platform: "windows", Interface: phys.name, LogFile: logFile, ReverseListen: revListen})
	if err != nil {
		if authSrv != nil {
			authSrv.Close()
		}
		return nil, err
	}
	os.WriteFile(filepath.Join(dataDir, "config.json"), cfg, 0o600)

	t := &tunnel{phys: phys, profile: p, authSrv: authSrv}
	// keep the VPN server reachable through the real gateway
	if p != nil {
		if ip, err := netip.ParseAddr(p.Address); err == nil && ip.Is4() && phys.gateway.IsValid() {
			t.hostRoute = netip.PrefixFrom(ip, 32)
			phys.luid.DeleteRoute(t.hostRoute, phys.gateway)
			if err := phys.luid.AddRoute(t.hostRoute, phys.gateway, 0); err != nil {
				t.hostRoute = netip.Prefix{}
			}
		}
	}

	// Release any stale "VPNX" Wintun adapter left by a previous abnormal exit and retry on ERROR_ALREADY_EXISTS.
	cleanupStaleWintun(xcfg.TunName)
	for attempt := 0; attempt < 3; attempt++ {
		t.inst, err = engine.Start(cfg, assets)
		if err == nil {
			break
		}
		if !isWintunExistsErr(err) || attempt == 2 {
			t.cleanup()
			return nil, fmt.Errorf("Xray: %w", err)
		}
		cleanupStaleWintun(xcfg.TunName)
		time.Sleep(700 * time.Millisecond)
	}

	var ifc *net.Interface
	for i := 0; i < 100; i++ {
		if ifc, err = net.InterfaceByName(xcfg.TunName); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if ifc == nil {
		t.stop()
		return nil, errors.New("не удалось создать сетевой адаптер VPNX (wintun.dll рядом с программой?)")
	}
	if err := t.configure(uint32(ifc.Index)); err != nil {
		t.stop()
		return nil, fmt.Errorf("настройка адаптера: %w", err)
	}
	flushDNS()
	return t, nil
}

// configure assigns addresses, routes and DNS to the TUN adapter. IPv4 is required;
// IPv6 is best effort (it may be disabled on the PC). Windows can report
// "Element not found" while a fresh adapter is still initialising, so retry.
func (t *tunnel) configure(index uint32) error {
	var err error
	for i := 0; i < 30; i++ {
		if err = t.configureOnce(index); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

func (t *tunnel) configureOnce(index uint32) error {
	luid, err := winipcfg.LUIDFromIndex(index)
	if err != nil {
		return fmt.Errorf("адаптер: %w", err)
	}
	t.tunLUID = luid
	if ipif, err := luid.IPInterface(windows.AF_INET); err == nil {
		ipif.UseAutomaticMetric = false
		ipif.Metric = 0
		ipif.NLMTU = xcfg.TunMTU
		ipif.Set()
	} else {
		return fmt.Errorf("IPv4 на адаптере: %w", err)
	}
	v4addr := netip.PrefixFrom(netip.MustParseAddr(xcfg.TunIPv4), xcfg.TunMask4)
	if err := luid.SetIPAddressesForFamily(windows.AF_INET, []netip.Prefix{v4addr}); err != nil {
		return fmt.Errorf("IP-адрес: %w", err)
	}
	for _, dst := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		if err := addRoute(luid, netip.MustParsePrefix(dst)); err != nil {
			return fmt.Errorf("маршруты: %w", err)
		}
	}
	if err := luid.SetDNS(windows.AF_INET, []netip.Addr{netip.MustParseAddr(xcfg.TunDNS)}, nil); err != nil {
		if nerr := netsh("interface", "ipv4", "set", "dnsservers", "name="+xcfg.TunName, "static", xcfg.TunDNS, "primary", "validate=no"); nerr != nil {
			return fmt.Errorf("DNS: %w", err)
		}
	}

	// IPv6: capture it so it does not leak past the VPN; ignore if IPv6 is disabled.
	if ipif, err := luid.IPInterface(windows.AF_INET6); err == nil {
		ipif.UseAutomaticMetric = false
		ipif.Metric = 0
		ipif.NLMTU = xcfg.TunMTU
		ipif.Set()
		v6addr := netip.PrefixFrom(netip.MustParseAddr(xcfg.TunIPv6), xcfg.TunMask6)
		if luid.SetIPAddressesForFamily(windows.AF_INET6, []netip.Prefix{v6addr}) == nil {
			addRoute(luid, netip.MustParsePrefix("::/1"))
			addRoute(luid, netip.MustParsePrefix("8000::/1"))
		}
	}
	return nil
}

func (t *tunnel) cleanup() {
	if t.hostRoute.IsValid() {
		t.phys.luid.DeleteRoute(t.hostRoute, t.phys.gateway)
	}
}

func (t *tunnel) stop() {
	if t.authSrv != nil {
		t.authSrv.Close()
		t.authSrv = nil
	}
	if t.inst != nil {
		t.inst.Close()
		t.inst = nil
	}
	t.cleanup()
	flushDNS()
}

// addRoute adds an on-link route via the TUN adapter. Existing routes are kept:
// flushing would also try to delete routes Windows owns and fail with "Element not found".
func addRoute(luid winipcfg.LUID, dst netip.Prefix) error {
	hop := netip.IPv4Unspecified()
	if dst.Addr().Is6() {
		hop = netip.IPv6Unspecified()
	}
	err := luid.AddRoute(dst, hop, 0)
	if err == nil || errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
		return nil
	}
	fam := "ipv4"
	if dst.Addr().Is6() {
		fam = "ipv6"
	}
	if nerr := netsh("interface", fam, "add", "route", dst.String(), "interface="+xcfg.TunName, "metric=0", "store=active"); nerr == nil ||
		strings.Contains(nerr.Error(), "exist") {
		return nil
	}
	return err
}

func netsh(args ...string) error {
	cmd := exec.Command("netsh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

var procFlushDNS = windows.NewLazySystemDLL("dnsapi.dll").NewProc("DnsFlushResolverCache")

func flushDNS() {
	if procFlushDNS.Find() == nil {
		procFlushDNS.Call()
	}
}

func isWintunExistsErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "already exists")
}

// cleanupStaleWintun opens and immediately closes any orphaned Wintun adapter with the given name
// so WintunCreateAdapter does not fail with ERROR_ALREADY_EXISTS on first connect or restart.
func cleanupStaleWintun(adapterName string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dllPath := filepath.Join(filepath.Dir(exe), "wintun.dll")
	if _, err := os.Stat(dllPath); err != nil {
		return
	}
	dll := windows.NewLazyDLL(dllPath)
	openProc := dll.NewProc("WintunOpenAdapter")
	closeProc := dll.NewProc("WintunCloseAdapter")
	if openProc.Find() != nil || closeProc.Find() != nil {
		return
	}
	namePtr, err := windows.UTF16PtrFromString(adapterName)
	if err != nil {
		return
	}
	handle, _, _ := openProc.Call(uintptr(unsafe.Pointer(namePtr)))
	if handle != 0 {
		closeProc.Call(handle)
	}
}
