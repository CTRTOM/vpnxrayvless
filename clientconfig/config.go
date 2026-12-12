// Package clientconfig builds the same routing policy for both TUN clients.
package clientconfig

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

//go:embed android.json windows.json
var templates embed.FS

var (
	uuidPattern  = regexp.MustCompile(`^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
	pinPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	pbkPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{43,44}$`)
	sidPattern   = regexp.MustCompile(`^[0-9a-fA-F]{1,16}$`)
	fpPattern    = regexp.MustCompile(`^[a-z0-9_-]{2,32}$`)
	rangePattern = regexp.MustCompile(`^\d{1,4}(?:-\d{1,4})?$`)
)

// Curated DPI-bypass presets for popular services.
var (
	YouTubeDomains = []string{
		"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com",
		"ggpht.com", "youtube-nocookie.com", "youtubei.googleapis.com", "yt.be", "gvt1.com",
	}
	DiscordDomains = []string{
		"discord.com", "discord.gg", "discordapp.com", "discordapp.net",
		"discord.media", "discord.co", "discord.dev", "discord.new",
		"discord.gift", "discord.gifts", "discordstatus.com", "dis.gd", "discordcdn.com",
	}
	TelegramDomains = []string{
		"telegram.org", "t.me", "telegram.me", "tdesktop.com",
		"telesco.pe", "telegra.ph", "cdn-telegram.org", "telegram-cdn.org", "tx.me", "tg.dev",
	}
	// Official Telegram DC IPv4 ranges for native MTProto clients (no TLS SNI).
	TelegramCIDRs = []string{
		"91.108.4.0/22", "91.108.8.0/22", "91.108.12.0/22", "91.108.16.0/22",
		"91.108.20.0/22", "91.108.56.0/22", "149.154.160.0/20", "185.76.151.0/24",
	}
)

// Profile represents a validated VPNX VLESS profile (REALITY or legacy TLS).
type Profile struct {
	UUID        string
	Address     string
	Port        int
	Security    string // "reality" or "tls"
	Flow        string
	SNI         string
	Fingerprint string
	PublicKey   string
	ShortID     string
	PinSHA256   string
}

// ParseProfile validates and parses a VLESS URI (REALITY or legacy pinned TLS).
func ParseProfile(raw string) (*Profile, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "vless" || u.User == nil {
		return nil, errors.New("некорректный профиль VPNX")
	}
	id := strings.ToLower(u.User.Username())
	if !uuidPattern.MatchString(id) {
		return nil, errors.New("некорректный профиль VPNX")
	}
	host := u.Hostname()
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is4() {
		return nil, errors.New("некорректный профиль VPNX")
	}
	port := 443
	if p := u.Port(); p != "" {
		port, err = strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("некорректный профиль VPNX")
		}
	}
	q := u.Query()
	if q.Get("encryption") != "none" {
		return nil, errors.New("некорректный профиль VPNX")
	}
	netType := q.Get("type")
	if netType != "tcp" && netType != "raw" {
		return nil, errors.New("некорректный профиль VPNX")
	}
	p := &Profile{
		UUID:     id,
		Address:  ip.String(),
		Port:     port,
		Security: q.Get("security"),
	}
	switch p.Security {
	case "reality":
		p.PublicKey = q.Get("pbk")
		p.ShortID = q.Get("sid")
		p.SNI = q.Get("sni")
		p.Fingerprint = q.Get("fp")
		if p.Fingerprint == "" {
			p.Fingerprint = "chrome"
		}
		p.Flow = q.Get("flow")
		if p.Flow == "" {
			p.Flow = "xtls-rprx-vision"
		}
		if !pbkPattern.MatchString(p.PublicKey) || !sidPattern.MatchString(p.ShortID) || !fpPattern.MatchString(p.Fingerprint) {
			return nil, errors.New("некорректный профиль VPNX (REALITY)")
		}
		if p.Flow != "xtls-rprx-vision" {
			return nil, errors.New("некорректный профиль VPNX (flow)")
		}
		if _, err := Domains([]string{p.SNI}); err != nil || p.SNI == "" {
			return nil, errors.New("некорректный профиль VPNX (SNI)")
		}
	case "tls":
		p.PinSHA256 = strings.ToLower(q.Get("pcs"))
		if !pinPattern.MatchString(p.PinSHA256) {
			return nil, errors.New("некорректный профиль VPNX (TLS)")
		}
	default:
		return nil, errors.New("некорректный профиль VPNX")
	}
	return p, nil
}

func Address(profile string) (string, error) {
	p, err := ParseProfile(profile)
	if err != nil {
		return "", err
	}
	return p.Address, nil
}

// DPIBypass configures local ByeByeDPI-style TLS ClientHello fragmentation and UDP noise.
type DPIBypass struct {
	Enabled    bool     `json:"enabled,omitempty"`
	YouTube    bool     `json:"youtube,omitempty"`
	Discord    bool     `json:"discord,omitempty"`
	Telegram   bool     `json:"telegram,omitempty"`
	Custom     []string `json:"custom,omitempty"`
	FragLength string   `json:"fragLength,omitempty"`
	FragDelay  string   `json:"fragDelay,omitempty"`
	UDPNoise   bool     `json:"udpNoise,omitempty"`
}

type Rules struct {
	Apps        []string  `json:"apps"`
	Sites       []string  `json:"sites"`
	DisableIPv6 bool      `json:"disableIpv6,omitempty"`
	DPI         DPIBypass `json:"dpi,omitempty"`
}

type object = map[string]any

func Domains(sites []string) ([]string, error) {
	var result []string
	seen := map[string]bool{}
	for _, site := range sites {
		site = strings.TrimSuffix(strings.TrimSpace(site), ".")
		if site == "" {
			continue
		}
		ascii, err := idna.Lookup.ToASCII(site)
		if err != nil || !strings.Contains(ascii, ".") || strings.ContainsAny(ascii, "/:*") || strings.Contains(ascii, "..") || strings.HasPrefix(ascii, ".") || len(ascii) > 253 {
			return nil, fmt.Errorf("укажите домен без пути и схемы: %s", site)
		}
		ascii = strings.ToLower(ascii)
		if _, err := netip.ParseAddr(ascii); err == nil {
			return nil, fmt.Errorf("нужно доменное имя: %s", site)
		}
		if !seen[ascii] {
			result = append(result, "domain:"+ascii)
			seen[ascii] = true
		}
	}
	return result, nil
}

// ValidateDPI checks custom DPI domains and fragment parameters.
func ValidateDPI(dpi DPIBypass) error {
	if _, err := Domains(dpi.Custom); err != nil {
		return err
	}
	if s := strings.TrimSpace(dpi.FragLength); s != "" && !rangePattern.MatchString(s) {
		return fmt.Errorf("некорректная длина фрагмента: %s (пример: 1-3)", s)
	}
	if s := strings.TrimSpace(dpi.FragDelay); s != "" && !rangePattern.MatchString(s) {
		return fmt.Errorf("некорректная задержка фрагмента: %s (пример: 5-10)", s)
	}
	return nil
}

func buildVlessOutbound(p *Profile) object {
	user := object{
		"id":         p.UUID,
		"encryption": "none",
	}
	var stream object
	if p.Security == "reality" {
		user["flow"] = p.Flow
		stream = object{
			"network":  "raw",
			"security": "reality",
			"realitySettings": object{
				"show":        false,
				"fingerprint": p.Fingerprint,
				"serverName":  p.SNI,
				"publicKey":   p.PublicKey,
				"shortId":     p.ShortID,
				"spiderX":     "",
			},
		}
	} else {
		stream = object{
			"network":  "raw",
			"security": "tls",
			"tlsSettings": object{
				"minVersion":           "1.3",
				"pinnedPeerCertSha256": p.PinSHA256,
			},
		}
	}
	return object{
		"protocol": "vless",
		"settings": object{
			"vnext": []object{{
				"address": p.Address,
				"port":    p.Port,
				"users":   []object{user},
			}},
		},
		"streamSettings": stream,
	}
}

func buildDPIOutbound(tag, packets, length, interval string, udpNoise bool) object {
	finalmask := object{
		"tcp": []object{{
			"type": "fragment",
			"settings": object{
				"packets":  packets,
				"length":   length,
				"interval": interval,
			},
		}},
	}
	if udpNoise {
		finalmask["udp"] = []object{{
			"type": "noise",
			"settings": object{
				"reset": 0,
				"noise": []object{{"rand": "10-20", "delay": "10-16"}},
			},
		}}
	}
	return object{
		"tag":      tag,
		"protocol": "freedom",
		"settings": object{"domainStrategy": "AsIs"},
		"streamSettings": object{
			"finalmask": finalmask,
		},
	}
}

func filterIPv4Only(list any) []any {
	items, ok := list.([]any)
	if !ok {
		return nil
	}
	var out []any
	for _, item := range items {
		if s, ok := item.(string); ok && !strings.Contains(s, ":") {
			out = append(out, s)
		}
	}
	return out
}

func Build(platform, profile string, rules Rules) ([]byte, error) {
	trimmedProfile := strings.TrimSpace(profile)
	hasProfile := trimmedProfile != ""
	if !hasProfile && !rules.DPI.Enabled {
		return nil, errors.New("выберите профиль VPNX или включите обход DPI")
	}
	var p *Profile
	var err error
	if hasProfile {
		p, err = ParseProfile(trimmedProfile)
		if err != nil {
			return nil, err
		}
	}
	if err = ValidateDPI(rules.DPI); err != nil {
		return nil, err
	}
	template, err := templates.ReadFile(platform + ".json")
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Log       object   `json:"log"`
		Inbounds  []object `json:"inbounds"`
		Outbounds []object `json:"outbounds"`
		Routing   object   `json:"routing,omitempty"`
	}
	if err = json.Unmarshal(template, &cfg); err != nil {
		return nil, err
	}
	if platform == "windows" && rules.DisableIPv6 && len(cfg.Inbounds) > 0 {
		if settings, ok := cfg.Inbounds[0]["settings"].(object); ok {
			if gw := filterIPv4Only(settings["gateway"]); len(gw) > 0 {
				settings["gateway"] = gw
			}
			if rt := filterIPv4Only(settings["autoSystemRoutingTable"]); len(rt) > 0 {
				settings["autoSystemRoutingTable"] = rt
			}
		}
	}

	domains, err := Domains(rules.Sites)
	if err != nil {
		return nil, err
	}

	// Collect DPI bypass domains & outbounds when enabled.
	var dpiDomains []string
	var dpiRoutes []object
	var dpiOutbounds []object
	if rules.DPI.Enabled {
		fragLen := strings.TrimSpace(rules.DPI.FragLength)
		if fragLen == "" {
			fragLen = "1-3"
		}
		fragDelay := strings.TrimSpace(rules.DPI.FragDelay)
		if fragDelay == "" {
			fragDelay = "5-10"
		}
		var rawDPI []string
		if rules.DPI.YouTube {
			rawDPI = append(rawDPI, YouTubeDomains...)
		}
		if rules.DPI.Discord {
			rawDPI = append(rawDPI, DiscordDomains...)
		}
		if rules.DPI.Telegram {
			rawDPI = append(rawDPI, TelegramDomains...)
		}
		rawDPI = append(rawDPI, rules.DPI.Custom...)
		dpiDomains, err = Domains(rawDPI)
		if err != nil {
			return nil, err
		}

		dpiOutbounds = append(dpiOutbounds, buildDPIOutbound("dpi-bypass", "tlshello", fragLen, fragDelay, rules.DPI.UDPNoise))
		if len(dpiDomains) > 0 {
			cfg.Inbounds[0]["sniffing"] = object{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true}
			dpiRoutes = append(dpiRoutes, object{"domain": dpiDomains, "outboundTag": "dpi-bypass"})
		}
		if rules.DPI.Telegram {
			// Native Telegram apps use MTProto directly over TCP to DC IP ranges (no TLS SNI).
			dpiOutbounds = append(dpiOutbounds, buildDPIOutbound("dpi-bypass-tcp", "1-3", fragLen, fragDelay, false))
			dpiRoutes = append(dpiRoutes, object{"ip": TelegramCIDRs, "outboundTag": "dpi-bypass-tcp"})
		}
	}

	// Mode 1: Standalone DPI Bypass (no VPS profile needed, ByeByeDPI-style).
	if !hasProfile {
		cfg.Outbounds = append([]object{{"tag": "direct", "protocol": "freedom"}}, dpiOutbounds...)
		if len(rules.Apps) > 0 {
			dpiRoutes = append(dpiRoutes, object{"process": rules.Apps, "outboundTag": "dpi-bypass"})
		}
		if len(domains) > 0 {
			cfg.Inbounds[0]["sniffing"] = object{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true}
			dpiRoutes = append(dpiRoutes, object{"domain": domains, "outboundTag": "dpi-bypass"})
		}
		// If user enabled DPI bypass without choosing specific presets/domains/apps, apply to all HTTPS/QUIC (443).
		if len(dpiRoutes) == 0 {
			dpiRoutes = append(dpiRoutes, object{"port": "443", "outboundTag": "dpi-bypass"})
		}
		cfg.Routing = object{"domainStrategy": "AsIs", "rules": dpiRoutes}
		return json.Marshal(cfg)
	}

	// Mode 2: VPS profile (full tunnel, split tunnel, or hybrid VPS + direct DPI bypass).
	vless := buildVlessOutbound(p)
	var vpnRoutes []object
	if len(rules.Apps) > 0 {
		vpnRoutes = append(vpnRoutes, object{"process": rules.Apps, "outboundTag": "vpn"})
	}
	if len(domains) > 0 {
		cfg.Inbounds[0]["sniffing"] = object{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true}
		vpnRoutes = append(vpnRoutes, object{"domain": domains, "outboundTag": "vpn"})
	}

	if len(vpnRoutes) > 0 {
		// Split tunnel: default direct, selected apps/sites + DNS -> vpn, DPI presets -> direct dpi-bypass.
		vless["tag"] = "vpn"
		dnsRule := object{"ip": []string{"1.1.1.1"}, "port": "53", "outboundTag": "vpn"}
		allRoutes := append([]object{dnsRule}, dpiRoutes...)
		allRoutes = append(allRoutes, vpnRoutes...)
		cfg.Outbounds = append([]object{{"tag": "direct", "protocol": "freedom"}, vless}, dpiOutbounds...)
		cfg.Routing = object{"domainStrategy": "AsIs", "rules": allRoutes}
	} else if len(dpiRoutes) > 0 {
		// Full VPS tunnel + direct DPI bypass for chosen presets (e.g. YouTube/Discord/Telegram offloaded from VPS).
		vless["tag"] = "vpn"
		cfg.Outbounds = append([]object{vless}, dpiOutbounds...)
		cfg.Routing = object{"domainStrategy": "AsIs", "rules": dpiRoutes}
	} else {
		cfg.Outbounds = []object{vless}
	}
	return json.Marshal(cfg)
}
