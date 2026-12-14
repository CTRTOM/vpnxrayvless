package xcfg

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/xtls/xray-core/core"
	_ "github.com/xtls/xray-core/main/distro/all"

	"vpnx/internal/profile"
)

const link = "vless://6b8b807c-e631-448c-89f2-6b7bdfaa01ec@203.0.113.10:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=ZaDhovFZxaWCdOESz8vtfijnyW9Ej7ICYUFmYW9yyiI&sid=d894ff15501ad2b4&spx=%2F&type=tcp&xpath=%2Fabc123&hy2=443&hyobfs=0123456789abcdef0123456789abcdef&hypin=c524b4e748c155b6142190871e25f1463359dca89b730ef94bfe63d8fa0301e8#VPNX%20test"

func TestSplitList(t *testing.T) {
	d, ip := SplitList([]string{"https://www.YouTube.com/watch?v=1", "*.example.org", "10.0.0.0/8", "1.2.3.4", "geosite:ru-blocked", "geosite:unknown", "# comment", "a.b # x"})
	wantD := []string{"domain:www.youtube.com", "domain:example.org", "geosite:ru-blocked", "domain:a.b"}
	wantI := []string{"10.0.0.0/8", "1.2.3.4"}
	if len(d) != len(wantD) || len(ip) != len(wantI) {
		t.Fatalf("got %v %v", d, ip)
	}
	for i := range d {
		if d[i] != wantD[i] {
			t.Fatalf("domain %d: %s", i, d[i])
		}
	}
}

// Every combination must be accepted by Xray's config loader (geo files are resolved lazily at start).
func TestBuildLoads(t *testing.T) {
	t.Setenv("XRAY_LOCATION_ASSET", "../geodata/data")
	base, err := profile.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if got := base.Transports(); len(got) != 3 || got[1] != "xhttp" || got[2] != "hysteria" {
		t.Fatalf("transports %v", got)
	}
	for _, p := range []*profile.Profile{base, base.As("xhttp"), base.As("hysteria")} {
		for _, plat := range []string{"windows", "android", "socks"} {
			for _, site := range []string{"all", "selected"} {
				for _, app := range []string{"all", "include", "exclude"} {
					s := Settings{SiteMode: site, AppMode: app, Apps: []string{"chrome.exe"}, RuDirect: true, BlockedPreset: true,
						DirectList: []string{"example.com", "10.0.0.0/8"}, ProxyList: []string{"youtube.com"}, BlockAds: true}
					b, err := Build(p, s, Options{Platform: plat, Interface: "Ethernet"})
					if err != nil {
						t.Fatal(err)
					}
					var m map[string]any
					if err := json.Unmarshal(b, &m); err != nil {
						t.Fatal(err)
					}
					if _, err := core.LoadConfig("json", bytes.NewReader(b)); err != nil {
						t.Fatalf("%s/%s/%s: %v", plat, site, app, err)
					}
				}
			}
		}
	}
}

func TestDPIBypassLoads(t *testing.T) {
	t.Setenv("XRAY_LOCATION_ASSET", "../geodata/data")
	base, err := profile.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	s := Defaults()
	s.DPIBypass = true
	s.DPICustom = []string{"example.org"}
	for _, p := range []*profile.Profile{nil, base} {
		for _, plat := range []string{"windows", "android"} {
			b, err := Build(p, s, Options{Platform: plat, Interface: "Ethernet"})
			if err != nil {
				t.Fatalf("p=%v plat=%s: %v", p != nil, plat, err)
			}
			if _, err := core.LoadConfig("json", bytes.NewReader(b)); err != nil {
				t.Fatalf("LoadConfig p=%v plat=%s: %v", p != nil, plat, err)
			}
		}
	}
}

func TestTUNBlocksMulticastAndDisabledIPv6(t *testing.T) {
	t.Setenv("XRAY_LOCATION_ASSET", "../geodata/data")
	base, err := profile.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	s := Defaults()
	s.IPv6 = false
	b, err := Build(base, s, Options{Platform: "windows", Interface: "Ethernet"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(`"224.0.0.0/4"`)) || !bytes.Contains(b, []byte(`"::/0"`)) {
		t.Fatalf("expected multicast and disabled IPv6 block rules")
	}
	if _, err := core.LoadConfig("json", bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
}
