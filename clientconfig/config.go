// Package clientconfig builds the same routing policy for both TUN clients.
package clientconfig

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
)

//go:embed android.json windows.json
var templates embed.FS
var uri = regexp.MustCompile(`^vless://([0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})@([0-9.]+):443\?encryption=none&security=tls&type=tcp&pcs=([0-9a-f]{64})$`)

func Address(profile string) (string, error) {
	fields := uri.FindStringSubmatch(strings.TrimSpace(profile))
	if fields != nil {
		if ip, err := netip.ParseAddr(fields[2]); err == nil && ip.Is4() {
			return ip.String(), nil
		}
	}
	return "", errors.New("некорректный профиль VPNX")
}

type Rules struct {
	Apps  []string `json:"apps"`
	Sites []string `json:"sites"`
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

func Build(platform, profile string, rules Rules) ([]byte, error) {
	if _, err := Address(profile); err != nil {
		return nil, err
	}
	fields := uri.FindStringSubmatch(strings.TrimSpace(profile))
	template, err := templates.ReadFile(platform + ".json")
	if err != nil {
		return nil, err
	}
	raw := strings.NewReplacer("__UUID__", fields[1], "__IP__", fields[2], "__PIN__", fields[3]).Replace(string(template))
	var cfg struct {
		Log       object   `json:"log"`
		Inbounds  []object `json:"inbounds"`
		Outbounds []object `json:"outbounds"`
		Routing   object   `json:"routing,omitempty"`
	}
	if err = json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	domains, err := Domains(rules.Sites)
	if err != nil {
		return nil, err
	}
	var routes []object
	if len(rules.Apps) > 0 {
		routes = append(routes, object{"process": rules.Apps, "outboundTag": "vpn"})
	}
	if len(domains) > 0 {
		cfg.Inbounds[0]["sniffing"] = object{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true}
		routes = append(routes, object{"domain": domains, "outboundTag": "vpn"})
	}
	if len(routes) > 0 {
		cfg.Outbounds[0]["tag"] = "vpn"
		cfg.Outbounds = append([]object{{"tag": "direct", "protocol": "freedom"}}, cfg.Outbounds...)
		cfg.Routing = object{"domainStrategy": "AsIs", "rules": routes}
	}
	return json.Marshal(cfg)
}
