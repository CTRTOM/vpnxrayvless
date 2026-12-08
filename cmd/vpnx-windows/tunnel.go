//go:build windows

package main

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"time"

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
	inst      *core.Instance
	phys      *physIface
	hostRoute netip.Prefix
	tunLUID   winipcfg.LUID
}

func startTunnel(p *profile.Profile, s xcfg.Settings, dataDir string) (*tunnel, error) {
	phys, err := defaultInterface()
	if err != nil {
		return nil, err
	}
	assets := filepath.Join(dataDir, "assets")
	if err := geodata.Extract(assets); err != nil {
		return nil, err
	}
	logFile := filepath.Join(dataDir, "xray.log")
	if fi, err := os.Stat(logFile); err == nil && fi.Size() > 2<<20 {
		os.Remove(logFile)
	}
	cfg, err := xcfg.Build(p, s, xcfg.Options{Platform: "windows", Interface: phys.name, LogFile: logFile})
	if err != nil {
		return nil, err
	}
	os.WriteFile(filepath.Join(dataDir, "config.json"), cfg, 0o600)

	t := &tunnel{phys: phys}
	// keep the VPN server reachable through the real gateway
	if ip, err := netip.ParseAddr(p.Address); err == nil && ip.Is4() && phys.gateway.IsValid() {
		t.hostRoute = netip.PrefixFrom(ip, 32)
		phys.luid.DeleteRoute(t.hostRoute, phys.gateway)
		if err := phys.luid.AddRoute(t.hostRoute, phys.gateway, 0); err != nil {
			t.hostRoute = netip.Prefix{}
		}
	}

	t.inst, err = engine.Start(cfg, assets)
	if err != nil {
		t.cleanup()
		return nil, fmt.Errorf("Xray: %w", err)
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

func (t *tunnel) configure(index uint32) error {
	luid, err := winipcfg.LUIDFromIndex(index)
	if err != nil {
		return err
	}
	t.tunLUID = luid
	addrs := []netip.Prefix{
		netip.PrefixFrom(netip.MustParseAddr(xcfg.TunIPv4), xcfg.TunMask4),
		netip.PrefixFrom(netip.MustParseAddr(xcfg.TunIPv6), xcfg.TunMask6),
	}
	if err := luid.SetIPAddresses(addrs); err != nil {
		return err
	}
	for _, fam := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
		if ipif, err := luid.IPInterface(fam); err == nil {
			ipif.UseAutomaticMetric = false
			ipif.Metric = 0
			ipif.NLMTU = xcfg.TunMTU
			ipif.Set()
		}
	}
	v4 := netip.IPv4Unspecified()
	v6 := netip.IPv6Unspecified()
	routes := []*winipcfg.RouteData{
		{Destination: netip.MustParsePrefix("0.0.0.0/1"), NextHop: v4, Metric: 0},
		{Destination: netip.MustParsePrefix("128.0.0.0/1"), NextHop: v4, Metric: 0},
		{Destination: netip.MustParsePrefix("::/1"), NextHop: v6, Metric: 0},
		{Destination: netip.MustParsePrefix("8000::/1"), NextHop: v6, Metric: 0},
	}
	if err := luid.SetRoutes(routes); err != nil {
		return err
	}
	if err := luid.SetDNS(windows.AF_INET, []netip.Addr{netip.MustParseAddr(xcfg.TunDNS)}, nil); err != nil {
		return err
	}
	luid.SetDNS(windows.AF_INET6, nil, nil)
	return nil
}

func (t *tunnel) cleanup() {
	if t.hostRoute.IsValid() {
		t.phys.luid.DeleteRoute(t.hostRoute, t.phys.gateway)
	}
}

func (t *tunnel) stop() {
	if t.inst != nil {
		t.inst.Close()
		t.inst = nil
	}
	t.cleanup()
	flushDNS()
}

var procFlushDNS = windows.NewLazySystemDLL("dnsapi.dll").NewProc("DnsFlushResolverCache")

func flushDNS() {
	if procFlushDNS.Find() == nil {
		procFlushDNS.Call()
	}
}
