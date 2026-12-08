package clientconfig

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClientRouting(t *testing.T) {
	profile := "vless://00000000-0000-4000-8000-000000000001@192.0.2.1:443?encryption=none&security=tls&type=tcp&pcs=" + strings.Repeat("a", 64)
	for _, platform := range []string{"windows", "android"} {
		for _, tc := range []struct {
			name  string
			rules Rules
			want  int
		}{
			{"full", Rules{}, 0}, {"sites", Rules{Sites: []string{"Example.Org."}}, 1}, {"apps", Rules{Apps: []string{"12345"}}, 1},
			{"union", Rules{Apps: []string{"12345"}, Sites: []string{"Example.Org.", "example.org"}}, 2},
		} {
			t.Run(platform+"/"+tc.name, func(t *testing.T) {
				data, err := Build(platform, profile, tc.rules)
				if err != nil {
					t.Fatal(err)
				}
				var cfg struct {
					Outbounds []struct{ Protocol, Tag string }
					Routing   struct {
						Rules []struct {
							OutboundTag     string
							Process, Domain []string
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
					if cfg.Outbounds[0].Protocol != "vless" {
						t.Fatal("expected full VPN")
					}
					return
				}
				if cfg.Outbounds[0].Protocol != "freedom" || cfg.Outbounds[1].Tag != "vpn" {
					t.Fatal("incorrect default or VPN route")
				}
				for _, r := range cfg.Routing.Rules {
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
