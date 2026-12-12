package clientconfig

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClientRouting(t *testing.T) {
	profiles := map[string]string{
		"reality": "vless://00000000-0000-4000-8000-000000000001@192.0.2.1:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.samsung.com&fp=chrome&pbk=W0HSDGjtb-96ftx_cu7Fiz2lNttZGV3chOfPnuVo6HA&sid=0123456789abcdef&type=tcp",
		"tls":     "vless://00000000-0000-4000-8000-000000000001@192.0.2.1:443?encryption=none&security=tls&type=tcp&pcs=" + strings.Repeat("a", 64),
	}
	for proto, profile := range profiles {
		for _, platform := range []string{"windows", "android"} {
			for _, tc := range []struct {
				name  string
				rules Rules
				want  int
			}{
				{"full", Rules{}, 0},
				{"sites", Rules{Sites: []string{"Example.Org."}}, 2}, // DNS + domain
				{"apps", Rules{Apps: []string{"12345"}}, 2},         // DNS + process
				{"union", Rules{Apps: []string{"12345"}, Sites: []string{"Example.Org.", "example.org"}}, 3},
			} {
				t.Run(proto+"/"+platform+"/"+tc.name, func(t *testing.T) {
					data, err := Build(platform, profile, tc.rules)
					if err != nil {
						t.Fatal(err)
					}
					var cfg struct {
						Outbounds []struct {
							Protocol, Tag  string
							StreamSettings struct {
								Security string
							}
						}
						Routing struct {
							Rules []struct {
								OutboundTag     string
								Process, Domain []string
								IP              []string
								Port            string
							}
						}
					}
					if err = json.Unmarshal(data, &cfg); err != nil {
						t.Fatal(err)
					}
					if got := len(cfg.Routing.Rules); got != tc.want {
						t.Fatalf("%d rules, want %d", got, tc.want)
					}
					if tc.want == 0 {
						if cfg.Outbounds[0].Protocol != "vless" || cfg.Outbounds[0].StreamSettings.Security != proto {
							t.Fatalf("expected full VPN with %s, got %+v", proto, cfg.Outbounds[0])
						}
						return
					}
					if cfg.Outbounds[0].Protocol != "freedom" || cfg.Outbounds[1].Tag != "vpn" {
						t.Fatal("incorrect default or VPN route")
					}
					if cfg.Routing.Rules[0].Port != "53" || len(cfg.Routing.Rules[0].IP) != 1 || cfg.Routing.Rules[0].IP[0] != "1.1.1.1" {
						t.Fatalf("expected DNS tunnel rule first, got %+v", cfg.Routing.Rules[0])
					}
					for _, r := range cfg.Routing.Rules[1:] {
						if r.OutboundTag != "vpn" || (len(r.Process) == 0) == (len(r.Domain) == 0) {
							t.Fatal("expected independent allow rules")
						}
						if len(r.Domain) > 0 && (len(r.Domain) != 1 || r.Domain[0] != "domain:example.org") {
							t.Fatal(r.Domain)
						}
					}
				})
			}
		}
	}
}

func TestDPIBypassStandalone(t *testing.T) {
	for _, platform := range []string{"windows", "android"} {
		t.Run(platform+"/presets", func(t *testing.T) {
			data, err := Build(platform, "", Rules{
				DPI: DPIBypass{
					Enabled:  true,
					YouTube:  true,
					Discord:  true,
					Telegram: true,
					UDPNoise: true,
					Custom:   []string{"example.org"},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			s := string(data)
			for _, want := range []string{`"dpi-bypass"`, `"dpi-bypass-tcp"`, `"tlshello"`, `"domain:youtube.com"`, `"domain:discord.com"`, `"domain:telegram.org"`, `"domain:example.org"`, `"149.154.160.0/20"`, `"noise"`} {
				if !strings.Contains(s, want) {
					t.Errorf("missing %s in DPI config", want)
				}
			}
		})
		t.Run(platform+"/all-443", func(t *testing.T) {
			data, err := Build(platform, "", Rules{DPI: DPIBypass{Enabled: true}})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), `"port":"443"`) {
				t.Fatalf("expected fallback port 443 DPI rule: %s", string(data))
			}
		})
	}
	if _, err := Build("windows", "", Rules{}); err == nil {
		t.Fatal("expected error when neither profile nor DPI bypass is set")
	}
	if err := ValidateDPI(DPIBypass{Enabled: true, FragLength: "bad"}); err == nil {
		t.Fatal("expected invalid fragment length error")
	}
}

func TestDisableIPv6Windows(t *testing.T) {
	profile := "vless://00000000-0000-4000-8000-000000000001@192.0.2.1:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.samsung.com&fp=chrome&pbk=W0HSDGjtb-96ftx_cu7Fiz2lNttZGV3chOfPnuVo6HA&sid=0123456789abcdef&type=tcp"
	data, err := Build("windows", profile, Rules{DisableIPv6: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "::/0") || strings.Contains(string(data), "fd87:77::1") {
		t.Fatalf("IPv6 was not stripped from windows config: %s", string(data))
	}
}

func TestDomains(t *testing.T) {
	good, err := Domains([]string{"пример.рф"})
	if err != nil || len(good) != 1 || good[0] != "domain:xn--e1afmkfd.xn--p1ai" {
		t.Fatal(good, err)
	}
	for _, s := range []string{"https://example.org/a", "127.0.0.1", "*.example.org", "a..org", "example.org:443", "example.org/"} {
		if _, err := Domains([]string{s}); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
