// Package xcfg builds the client-side Xray configuration with split tunnelling.
package xcfg

import (
	"encoding/json"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"vpnx/internal/profile"
)

// Addresses used inside the tunnel.
const (
	TunName  = "VPNX"
	TunIPv4  = "172.19.0.1"
	TunMask4 = 30
	TunIPv6  = "fdfe:dcba:9876::1"
	TunMask6 = 126
	TunDNS   = "172.19.0.2"
	TunMTU   = 1500

	ReversePortalDomain = "pc.vpnx.internal"
	ReversePublicHost   = "pc.vpnx"
	ReversePublicIP     = "10.99.0.1"

	proxyDNS  = "https://1.1.1.1/dns-query"
	directDNS = "https://8.8.8.8/dns-query"
)

// Settings describe what goes through the VPN. Shared by the Android and Windows apps.
type Settings struct {
	// SiteMode: "all" — everything through VPN except DirectList (+ Russian sites if RuDirect);
	// "selected" — only ProxyList (+ sites blocked in Russia if BlockedPreset) through VPN.
	SiteMode      string   `json:"siteMode"`
	RuDirect      bool     `json:"ruDirect"`
	DirectList    []string `json:"directList"`
	BlockedPreset bool     `json:"blockedPreset"`
	ProxyList     []string `json:"proxyList"`
	// AppMode: "all", "include" (only Apps use VPN), "exclude" (Apps bypass VPN).
	// On Android it is applied by VpnService, on Windows by process rules.
	AppMode  string   `json:"appMode"`
	Apps     []string `json:"apps"`
	IPv6     bool     `json:"ipv6"`
	BlockAds bool     `json:"blockAds"`
	// NoFailover disables switching to another saved server when the selected
	// one does not answer.
	NoFailover bool `json:"noFailover"`
	// DPIBypass enables local ByeByeDPI-style TLS ClientHello fragmentation + UDP noise
	// for YouTube, Discord, Telegram (and custom domains), working with or without a VPS.
	DPIBypass   bool     `json:"dpiBypass"`
	DPIYouTube  bool     `json:"dpiYoutube"`
	DPIDiscord  bool     `json:"dpiDiscord"`
	DPITelegram bool     `json:"dpiTelegram"`
	DPIUDPNoise bool     `json:"dpiUdpNoise"`
	DPICustom   []string `json:"dpiCustom"`
	// ReverseEnabled exposes a local PC service (ReverseTarget, e.g. "127.0.0.1:8190")
	// to other VPNX clients through the VPS using Xray reverse proxy.
	ReverseEnabled  bool   `json:"reverseEnabled"`
	ReverseTarget   string `json:"reverseTarget"`
	ReversePassword string `json:"reversePassword"`
}

// Defaults returns the default settings.
func Defaults() Settings {
	return Settings{
		SiteMode: "all", AppMode: "all", RuDirect: true, BlockedPreset: true,
		DPIYouTube: true, DPIDiscord: true, DPITelegram: true, DPIUDPNoise: true,
		ReverseTarget: "127.0.0.1:8190",
	}
}

// NormalizeReverseTarget validates a local target ("8190" or "127.0.0.1:8190")
// and returns canonical "host:port", or "" if invalid.
func NormalizeReverseTarget(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if p, err := strconv.Atoi(s); err == nil {
		if p < 1 || p > 65535 {
			return ""
		}
		return "127.0.0.1:" + strconv.Itoa(p)
	}
	host, portStr, err := net.SplitHostPort(s)
	if err != nil || host == "" {
		return ""
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 {
		return ""
	}
	return net.JoinHostPort(host, strconv.Itoa(p))
}

// Options describe the platform.
type Options struct {
	Platform    string // "android", "windows", "socks"
	Interface   string // windows: physical interface to bind outgoing sockets to
	SocksListen string // socks: host:port
	LogLevel      string
	LogFile       string // error log file (empty: stdout)
	ReverseListen string // windows: local auth proxy address when ReversePassword is set
}

var (
	ruDirectDomains = []string{
		"geosite:category-ru", "geosite:category-gov-ru", "geosite:ru-available-only-inside",
		"geosite:yandex", "geosite:vk", "domain:ru", "domain:su", "domain:xn--p1ai", "domain:moscow",
	}
	ruDirectIPs    = []string{"geoip:ru"}
	blockedDomains = []string{"geosite:ru-blocked", "geosite:youtube", "geosite:telegram", "geosite:discord", "geosite:google-gemini", "geosite:openai"}
	blockedIPs     = []string{"geoip:ru-blocked", "geoip:telegram"}
	adsDomains     = []string{"geosite:category-ads-all"}
	geoSiteKnown   = map[string]bool{}
	geoIPKnown     = map[string]bool{}
)

func init() {
	for _, l := range [][]string{ruDirectDomains, blockedDomains, adsDomains} {
		for _, s := range l {
			if strings.HasPrefix(s, "geosite:") {
				geoSiteKnown[strings.TrimPrefix(s, "geosite:")] = true
			}
		}
	}
	for _, l := range [][]string{ruDirectIPs, blockedIPs} {
		for _, s := range l {
			geoIPKnown[strings.TrimPrefix(s, "geoip:")] = true
		}
	}
	geoIPKnown["private"] = true
	geoSiteKnown["private"] = true
}

// GeoSiteCodes and GeoIPCodes list the categories the bundled geo files must contain.
func GeoSiteCodes() []string { return keys(geoSiteKnown) }
func GeoIPCodes() []string   { return keys(geoIPKnown) }

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// SplitList turns user entries (domains, URLs, IPs, CIDRs, geosite:/geoip: tags) into Xray matchers.
func SplitList(entries []string) (domains, ips []string) {
	seen := map[string]bool{}
	for _, raw := range entries {
		e := strings.TrimSpace(raw)
		if i := strings.IndexAny(e, "# \t"); i >= 0 {
			e = strings.TrimSpace(e[:i])
		}
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		low := strings.ToLower(e)
		switch {
		case strings.HasPrefix(low, "geoip:"):
			if geoIPKnown[strings.TrimPrefix(low, "geoip:")] {
				ips = append(ips, low)
			}
			continue
		case strings.HasPrefix(low, "geosite:"):
			if geoSiteKnown[strings.TrimPrefix(low, "geosite:")] {
				domains = append(domains, low)
			}
			continue
		case strings.HasPrefix(low, "domain:"), strings.HasPrefix(low, "full:"),
			strings.HasPrefix(low, "keyword:"), strings.HasPrefix(low, "regexp:"):
			domains = append(domains, e)
			continue
		}
		if _, err := netip.ParsePrefix(low); err == nil {
			ips = append(ips, low)
			continue
		}
		if ip := net.ParseIP(strings.Trim(low, "[]")); ip != nil {
			ips = append(ips, ip.String())
			continue
		}
		// URL or bare domain
		if i := strings.Index(low, "://"); i >= 0 {
			low = low[i+3:]
		}
		if i := strings.IndexAny(low, "/?"); i >= 0 {
			low = low[:i]
		}
		if h, _, err := net.SplitHostPort(low); err == nil {
			low = h
		}
		low = strings.TrimPrefix(low, "*.")
		low = strings.Trim(low, ".")
		if low == "" || strings.ContainsAny(low, " ,;\"'") {
			continue
		}
		domains = append(domains, "domain:"+low)
	}
	return
}

// Build returns the Xray JSON config for the given profile and settings.
// When p is nil and s.DPIBypass is enabled, builds a standalone local DPI-bypass config (no VPS required).
func Build(p *profile.Profile, s Settings, o Options) ([]byte, error) {
	if p == nil && !s.DPIBypass {
		return nil, json.Unmarshal([]byte("invalid"), new(any))
	}
	if s.SiteMode != "selected" {
		s.SiteMode = "all"
	}
	if o.Platform == "android" || o.Platform == "socks" || len(s.Apps) == 0 {
		s.AppMode = "all"
	}
	sockopt := map[string]any{}
	if o.Interface != "" {
		sockopt["interface"] = o.Interface
	}
	proxySockopt := map[string]any{}
	for k, v := range sockopt {
		proxySockopt[k] = v
	}
	if p != nil && !p.IsIP() {
		// resolve the server name with the built-in DNS (direct), not the OS resolver
		proxySockopt["domainStrategy"] = "UseIPv4"
	}
	if o.LogLevel == "" {
		o.LogLevel = "warning"
	}

	directOut := map[string]any{
		"tag": "direct", "protocol": "freedom",
		"settings": map[string]any{"domainStrategy": "UseIP"},
	}
	if len(sockopt) > 0 {
		directOut["streamSettings"] = map[string]any{"sockopt": sockopt}
	}
	var outbounds []any
	if p != nil {
		outbounds = append(outbounds, p.Outbound("proxy", proxySockopt))
	}
	outbounds = append(outbounds,
		directOut,
		map[string]any{"tag": "block", "protocol": "blackhole"},
	)

	reverseTarget := ""
	if p != nil && s.ReverseEnabled && o.Platform == "windows" {
		if o.ReverseListen != "" {
			reverseTarget = NormalizeReverseTarget(o.ReverseListen)
		} else {
			reverseTarget = NormalizeReverseTarget(s.ReverseTarget)
		}
		if reverseTarget != "" {
			outbounds = append(outbounds, map[string]any{
				"tag":      "local-reverse",
				"protocol": "freedom",
				"settings": map[string]any{"redirect": reverseTarget},
			})
		}
	}

	makeDPIOut := func(tag, packets string, udpNoise bool) map[string]any {
		settings := map[string]any{
			"domainStrategy": "UseIP",
			"fragment": map[string]any{
				"packets":  packets,
				"length":   "1-3",
				"interval": "5-10",
			},
		}
		if udpNoise {
			settings["noises"] = []any{
				map[string]any{"type": "rand", "packet": "10-20", "delay": "10-16", "applyTo": "ipv4"},
			}
		}
		out := map[string]any{"tag": tag, "protocol": "freedom", "settings": settings}
		if len(sockopt) > 0 {
			out["streamSettings"] = map[string]any{"sockopt": sockopt}
		}
		return out
	}

	var dpiDomains, dpiIPs []string
	if s.DPIBypass {
		outbounds = append(outbounds, makeDPIOut("dpi-bypass", "tlshello", s.DPIUDPNoise))
		if s.DPIYouTube {
			dpiDomains = append(dpiDomains, "geosite:youtube")
		}
		if s.DPIDiscord {
			dpiDomains = append(dpiDomains, "geosite:discord")
		}
		if s.DPITelegram {
			dpiDomains = append(dpiDomains, "geosite:telegram")
			dpiIPs = append(dpiIPs, "geoip:telegram")
			outbounds = append(outbounds, makeDPIOut("dpi-bypass-tcp", "1-3", false))
		}
		cd, ci := SplitList(s.DPICustom)
		dpiDomains = append(dpiDomains, cd...)
		dpiIPs = append(dpiIPs, ci...)
	}

	var inbounds []any
	sniff := map[string]any{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true}
	switch o.Platform {
	case "socks":
		listen, port := "127.0.0.1", "10808"
		if o.SocksListen != "" {
			if h, pt, err := net.SplitHostPort(o.SocksListen); err == nil {
				listen, port = h, pt
			}
		}
		inbounds = append(inbounds, map[string]any{
			"tag": "socks", "protocol": "socks", "listen": listen, "port": json.Number(port),
			"settings": map[string]any{"udp": true, "auth": "noauth"},
			"sniffing": sniff,
		})
	default:
		inbounds = append(inbounds, map[string]any{
			"tag": "tun", "protocol": "tun", "port": 0,
			"settings": map[string]any{"name": TunName, "MTU": TunMTU},
			"sniffing": sniff,
		})
		outbounds = append(outbounds, map[string]any{"tag": "dns-out", "protocol": "dns",
			"settings": map[string]any{"nonIPQuery": "skip"}})
	}

	userDirectD, userDirectI := SplitList(s.DirectList)
	userProxyD, userProxyI := SplitList(s.ProxyList)

	// DNS: queries for sites that go direct are resolved directly, the rest through the tunnel.
	queryStrategy := "UseIPv4"
	if s.IPv6 {
		queryStrategy = "UseIP"
	}
	var servers []any
	if p == nil {
		servers = append(servers, map[string]any{"address": directDNS, "tag": "dns-direct"})
	} else if s.SiteMode == "all" {
		dd := append([]string{}, userDirectD...)
		if s.RuDirect {
			dd = append(dd, ruDirectDomains...)
		}
		if !p.IsIP() {
			dd = append(dd, "full:"+p.Address)
		}
		servers = append(servers, map[string]any{"address": proxyDNS, "tag": "dns-proxy"})
		if len(dd) > 0 {
			servers = append(servers, map[string]any{"address": directDNS, "tag": "dns-direct", "domains": dd, "skipFallback": true})
		}
	} else {
		pd := append([]string{}, userProxyD...)
		if s.BlockedPreset {
			pd = append(pd, blockedDomains...)
		}
		servers = append(servers, map[string]any{"address": directDNS, "tag": "dns-direct"})
		if len(pd) > 0 {
			servers = append(servers, map[string]any{"address": proxyDNS, "tag": "dns-proxy", "domains": pd, "skipFallback": true})
		}
	}
	dns := map[string]any{
		"servers":       servers,
		"queryStrategy": queryStrategy,
		"tag":           "dns-module",
	}
	if p != nil {
		dns["hosts"] = map[string]any{
			ReversePublicHost: ReversePublicIP,
		}
	}

	var rules []any
	add := func(r map[string]any) { r["type"] = "field"; rules = append(rules, r) }
	if reverseTarget != "" {
		add(map[string]any{"inboundTag": []string{"pc-bridge"}, "domain": []string{"full:" + ReversePortalDomain}, "outboundTag": "proxy"})
		add(map[string]any{"inboundTag": []string{"pc-bridge"}, "outboundTag": "local-reverse"})
	}
	if p != nil {
		add(map[string]any{"inboundTag": []string{"dns-proxy"}, "outboundTag": "proxy"})
	}
	add(map[string]any{"inboundTag": []string{"dns-direct", "dns-module"}, "outboundTag": "direct"})
	if o.Platform != "socks" {
		add(map[string]any{"network": "udp", "port": "53", "outboundTag": "dns-out"})
		add(map[string]any{"network": "tcp", "ip": []string{TunDNS}, "port": "53", "outboundTag": "dns-out"})
		add(map[string]any{"ip": []string{TunDNS}, "outboundTag": "block"})
	}
	if p != nil {
		if !p.IsIP() {
			add(map[string]any{"domain": []string{"full:" + p.Address}, "outboundTag": "direct"})
		} else {
			add(map[string]any{"ip": []string{p.Address}, "port": p.Port, "outboundTag": "direct"})
		}
	}
	if s.BlockAds {
		add(map[string]any{"domain": adsDomains, "outboundTag": "block"})
	}
	// Drop multicast, broadcast, link-local, and TUN subnet traffic inside TUN so Windows cannot loop it back via direct freedom sockets.
	if o.Platform != "socks" {
		add(map[string]any{"ip": []string{"224.0.0.0/4", "255.255.255.255/32", "169.254.0.0/16", "172.19.0.0/30", "ff00::/8", "fe80::/10"}, "outboundTag": "block"})
		if !s.IPv6 {
			add(map[string]any{"ip": []string{"::/0"}, "outboundTag": "block"})
		}
	}
	if s.AppMode == "exclude" {
		add(map[string]any{"process": s.Apps, "outboundTag": "direct"})
	}
	if p != nil {
		// Always send private VPNX reverse-proxy addresses through the VPS tunnel, even in split-tunnel mode.
		add(map[string]any{"domain": []string{"domain:" + ReversePublicHost}, "outboundTag": "proxy"})
		add(map[string]any{"ip": []string{ReversePublicIP + "/32"}, "outboundTag": "proxy"})
	}
	add(map[string]any{"ip": []string{"geoip:private"}, "outboundTag": "direct"})

	// Local DPI bypass rules (work standalone without VPS, or offload YouTube/Discord/Telegram from VPS).
	if s.DPIBypass {
		if len(dpiDomains) > 0 {
			add(map[string]any{"domain": dpiDomains, "outboundTag": "dpi-bypass"})
		}
		if len(dpiIPs) > 0 {
			tag := "dpi-bypass"
			if s.DPITelegram {
				tag = "dpi-bypass-tcp"
			}
			add(map[string]any{"ip": dpiIPs, "outboundTag": tag})
		}
		if p == nil && len(dpiDomains) == 0 && len(dpiIPs) == 0 {
			add(map[string]any{"port": "443", "outboundTag": "dpi-bypass"})
		}
	}

	// mode rules; in "include" app mode they only apply to the selected programs
	if p != nil {
		modeRule := func(r map[string]any) {
			if s.AppMode == "include" {
				r["process"] = s.Apps
			}
			add(r)
		}
		if s.SiteMode == "all" {
			dd, di := append([]string{}, userDirectD...), append([]string{}, userDirectI...)
			if s.RuDirect {
				dd = append(dd, ruDirectDomains...)
				di = append(di, ruDirectIPs...)
			}
			if len(dd) > 0 {
				modeRule(map[string]any{"domain": dd, "outboundTag": "direct"})
			}
			if len(di) > 0 {
				modeRule(map[string]any{"ip": di, "outboundTag": "direct"})
			}
			modeRule(map[string]any{"network": "tcp,udp", "outboundTag": "proxy"})
		} else {
			pd, pi := append([]string{}, userProxyD...), append([]string{}, userProxyI...)
			if s.BlockedPreset {
				pd = append(pd, blockedDomains...)
				pi = append(pi, blockedIPs...)
			}
			if len(pd) > 0 {
				modeRule(map[string]any{"domain": pd, "outboundTag": "proxy"})
			}
			if len(pi) > 0 {
				modeRule(map[string]any{"ip": pi, "outboundTag": "proxy"})
			}
		}
	}
	add(map[string]any{"network": "tcp,udp", "outboundTag": "direct"})

	logCfg := map[string]any{"loglevel": o.LogLevel, "dnsLog": false}
	if o.LogFile != "" {
		logCfg["error"] = o.LogFile
		logCfg["access"] = "none"
	}
	cfg := map[string]any{
		"log":       logCfg,
		"dns":       dns,
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules":          rules,
		},
		"policy": map[string]any{
			"levels": map[string]any{"0": map[string]any{"handshake": 6, "connIdle": 300, "uplinkOnly": 1, "downlinkOnly": 1}},
		},
	}
	if reverseTarget != "" {
		cfg["reverse"] = map[string]any{
			"bridges": []any{
				map[string]any{"tag": "pc-bridge", "domain": ReversePortalDomain},
			},
		}
	}
	return json.MarshalIndent(cfg, "", "  ")
}
