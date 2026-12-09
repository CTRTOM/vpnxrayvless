// Package profile parses vless:// share links and turns them into Xray outbounds.
package profile

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Profile is one VLESS server endpoint.
type Profile struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	Port        int    `json:"port"`
	UUID        string `json:"uuid"`
	Flow        string `json:"flow,omitempty"`
	Security    string `json:"security"` // reality, tls, none
	SNI         string `json:"sni,omitempty"`
	Fingerprint string `json:"fp,omitempty"`
	PublicKey   string `json:"pbk,omitempty"`
	ShortID     string `json:"sid,omitempty"`
	SpiderX     string `json:"spx,omitempty"`
	ALPN        string `json:"alpn,omitempty"`
	Network     string `json:"type"` // tcp, xhttp, ws, grpc
	Path        string `json:"path,omitempty"`
	Host        string `json:"host,omitempty"`
	Mode        string `json:"mode,omitempty"`
	ServiceName string `json:"serviceName,omitempty"`
	Encryption  string `json:"encryption,omitempty"`
	// VPNX extensions: secret path of the XHTTP fallback on the same port and
	// the transport that worked last time.
	XPath  string `json:"xpath,omitempty"`
	Prefer string `json:"prefer,omitempty"`
	// Hysteria2 on UDP: port, Salamander password, pinned certificate SHA-256.
	HyPort int    `json:"hy2,omitempty"`
	HyObfs string `json:"hyobfs,omitempty"`
	HyPin  string `json:"hypin,omitempty"`
}

var (
	hexRe = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Parse reads a vless:// link.
func Parse(link string) (*Profile, error) {
	link = strings.TrimSpace(link)
	if !strings.HasPrefix(strings.ToLower(link), "vless://") {
		return nil, errors.New("ссылка должна начинаться с vless://")
	}
	u, err := url.Parse(link)
	if err != nil {
		return nil, fmt.Errorf("неверная ссылка: %w", err)
	}
	if u.User == nil || u.User.Username() == "" {
		return nil, errors.New("в ссылке нет UUID")
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("в ссылке нет адреса сервера")
	}
	port := 443
	if ps := u.Port(); ps != "" {
		port, err = strconv.Atoi(ps)
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("неверный порт")
		}
	}
	q := u.Query()
	p := &Profile{
		Name:        u.Fragment,
		Address:     host,
		Port:        port,
		UUID:        u.User.Username(),
		Flow:        q.Get("flow"),
		Security:    strings.ToLower(q.Get("security")),
		SNI:         q.Get("sni"),
		Fingerprint: q.Get("fp"),
		PublicKey:   q.Get("pbk"),
		ShortID:     q.Get("sid"),
		SpiderX:     q.Get("spx"),
		ALPN:        q.Get("alpn"),
		Network:     strings.ToLower(q.Get("type")),
		Path:        q.Get("path"),
		Host:        q.Get("host"),
		Mode:        q.Get("mode"),
		ServiceName: q.Get("serviceName"),
		Encryption:  q.Get("encryption"),
		XPath:       q.Get("xpath"),
		Prefer:      q.Get("prefer"),
	}
	if !strings.HasPrefix(p.XPath, "/") {
		p.XPath = ""
	}
	if hp, err := strconv.Atoi(q.Get("hy2")); err == nil && hp > 0 && hp < 65536 {
		p.HyObfs, p.HyPin = q.Get("hyobfs"), q.Get("hypin")
		if hexRe.MatchString(p.HyObfs) && len(p.HyPin) == 64 && hexRe.MatchString(p.HyPin) {
			p.HyPort = hp
		} else {
			p.HyObfs, p.HyPin = "", ""
		}
	}
	if !uuidRe.MatchString(p.UUID) && len(p.UUID) > 30 {
		return nil, errors.New("неверный UUID")
	}
	if p.Network == "" {
		p.Network = "tcp"
	}
	if p.Network == "raw" {
		p.Network = "tcp"
	}
	if p.Security == "" {
		p.Security = "none"
	}
	if p.Encryption == "" {
		p.Encryption = "none"
	}
	switch p.Network {
	case "tcp", "xhttp", "ws", "grpc", "httpupgrade":
	default:
		return nil, fmt.Errorf("транспорт %q не поддерживается", p.Network)
	}
	switch p.Security {
	case "reality":
		if p.PublicKey == "" {
			return nil, errors.New("в ссылке REALITY нет ключа pbk")
		}
		if p.SNI == "" {
			return nil, errors.New("в ссылке REALITY нет sni")
		}
	case "tls", "none":
	default:
		return nil, fmt.Errorf("режим защиты %q не поддерживается", p.Security)
	}
	if p.Fingerprint == "" {
		p.Fingerprint = "firefox"
	}
	if p.Name == "" {
		p.Name = host
	}
	return p, nil
}

// Transports lists the transports the server offers, the preferred one first.
func (p *Profile) Transports() []string {
	if p.Network != "tcp" || p.Security != "reality" {
		return []string{p.Network}
	}
	all := []string{"tcp"}
	if p.XPath != "" {
		all = append(all, "xhttp")
	}
	if p.HyPort != 0 {
		all = append(all, "hysteria")
	}
	for i, n := range all {
		if n == p.Prefer && i > 0 {
			all = append([]string{n}, append(all[:i:i], all[i+1:]...)...)
			break
		}
	}
	return all
}

// As returns a copy of the profile that uses the given transport.
func (p *Profile) As(network string) *Profile {
	q := *p
	switch {
	case network == "xhttp" && p.Network == "tcp" && p.XPath != "":
		q.Network, q.Flow, q.Path, q.Mode, q.Host = "xhttp", "", p.XPath, "auto", ""
	case network == "hysteria" && p.Network == "tcp" && p.HyPort != 0:
		q.Network, q.Flow, q.Port = "hysteria", "", p.HyPort
	}
	return &q
}

// hysteriaOutbound is the Hysteria2 (QUIC + Salamander) variant of the server.
func (p *Profile) hysteriaOutbound(tag string, sockopt map[string]any) map[string]any {
	stream := map[string]any{
		"network":  "hysteria",
		"security": "tls",
		"tlsSettings": map[string]any{
			"serverName":           p.SNI,
			"alpn":                 []string{"h3"},
			"pinnedPeerCertSha256": p.HyPin,
		},
		"hysteriaSettings": map[string]any{"version": 2, "auth": p.UUID},
		"finalmask": map[string]any{"udp": []any{map[string]any{
			"type": "salamander", "settings": map[string]any{"password": p.HyObfs},
		}}},
	}
	if len(sockopt) > 0 {
		stream["sockopt"] = sockopt
	}
	return map[string]any{
		"tag":            tag,
		"protocol":       "hysteria",
		"settings":       map[string]any{"version": 2, "address": p.Address, "port": p.Port},
		"streamSettings": stream,
	}
}

// IsIP reports whether the server address is an IP literal.
func (p *Profile) IsIP() bool { return net.ParseIP(p.Address) != nil }

// Outbound returns the Xray outbound object for the profile.
func (p *Profile) Outbound(tag string, sockopt map[string]any) map[string]any {
	if p.Network == "hysteria" {
		return p.hysteriaOutbound(tag, sockopt)
	}
	user := map[string]any{"id": p.UUID, "encryption": p.Encryption}
	if p.Flow != "" {
		user["flow"] = p.Flow
	}
	stream := map[string]any{"network": p.Network, "security": p.Security}
	switch p.Security {
	case "reality":
		r := map[string]any{
			"serverName":  p.SNI,
			"fingerprint": p.Fingerprint,
			"publicKey":   p.PublicKey,
			"shortId":     p.ShortID,
		}
		if p.SpiderX != "" {
			r["spiderX"] = p.SpiderX
		}
		stream["realitySettings"] = r
	case "tls":
		t := map[string]any{"serverName": p.SNI, "fingerprint": p.Fingerprint}
		if p.ALPN != "" {
			t["alpn"] = strings.Split(p.ALPN, ",")
		}
		stream["tlsSettings"] = t
	}
	switch p.Network {
	case "xhttp":
		x := map[string]any{"path": orDefault(p.Path, "/")}
		if p.Host != "" {
			x["host"] = p.Host
		}
		if p.Mode != "" {
			x["mode"] = p.Mode
		}
		stream["xhttpSettings"] = x
	case "ws":
		w := map[string]any{"path": orDefault(p.Path, "/")}
		if p.Host != "" {
			w["host"] = p.Host
		}
		stream["wsSettings"] = w
	case "httpupgrade":
		w := map[string]any{"path": orDefault(p.Path, "/")}
		if p.Host != "" {
			w["host"] = p.Host
		}
		stream["httpupgradeSettings"] = w
	case "grpc":
		stream["grpcSettings"] = map[string]any{"serviceName": p.ServiceName}
	}
	if len(sockopt) > 0 {
		stream["sockopt"] = sockopt
	}
	return map[string]any{
		"tag":      tag,
		"protocol": "vless",
		"settings": map[string]any{
			"vnext": []any{map[string]any{
				"address": p.Address,
				"port":    p.Port,
				"users":   []any{user},
			}},
		},
		"streamSettings": stream,
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
