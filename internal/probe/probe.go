// Package probe finds a transport and TLS fingerprint that get through the
// local network.
//
// Some DPI systems drop particular ClientHello shapes (e.g. Chrome's large
// post-quantum one) or particular traffic patterns. Before connecting, the
// client checks the server with the link's settings and, if that fails, tries
// the other fingerprints and the XHTTP fallback transport.
package probe

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/core"

	"vpnx/internal/engine"
	"vpnx/internal/profile"
)

// Fingerprints are tried in this order after the link's own one.
var Fingerprints = []string{"firefox", "safari", "chrome", "ios", "edge", "android", "randomized"}

// TestHost and TestPort are fetched through the server to prove the tunnel works.
var (
	TestHost = "www.gstatic.com"
	TestPort = xnet.Port(80)
)

const timeout = 7 * time.Second

// Pick returns the profile variant to use (transport and fingerprint) and
// whether it passed the check. If nothing passes, p is returned unchanged.
// sockopt is applied to the test connections (interface binding).
func Pick(p *profile.Profile, sockopt map[string]any, logf func(string)) (*profile.Profile, bool) {
	if p.Security != "reality" && p.Security != "tls" {
		return p, true
	}
	var all []*profile.Profile
	for _, n := range p.Transports() {
		if n == "hysteria" {
			// QUIC: the uTLS fingerprint does not apply
			all = append(all, p.As(n))
			continue
		}
		seen := map[string]bool{}
		for _, fp := range append([]string{p.Fingerprint}, Fingerprints...) {
			if seen[fp] {
				continue
			}
			seen[fp] = true
			v := p.As(n)
			v.Fingerprint = fp
			all = append(all, v)
		}
	}
	first := all[0]
	err := try(first, sockopt)
	if err == nil {
		return first, true
	}
	logf("Проверка соединения (" + describe(first) + ") не прошла: " + err.Error() + ". Подбираю другой вариант")

	rest := all[1:]
	ok := make([]bool, len(rest))
	done := make(chan int, len(rest))
	for i, v := range rest {
		go func(i int, v *profile.Profile) {
			ok[i] = try(v, sockopt) == nil
			done <- i
		}(i, v)
	}
	for range rest {
		<-done
	}
	for i, v := range rest {
		if ok[i] {
			logf("Работает: " + describe(v))
			return v, true
		}
	}
	logf("Ни один вариант не прошёл проверку: сервер недоступен или блокируется по IP")
	return p, false
}

func describe(p *profile.Profile) string {
	switch p.Network {
	case "tcp":
		return "TCP, отпечаток " + p.Fingerprint
	case "xhttp":
		return "XHTTP, отпечаток " + p.Fingerprint
	case "hysteria":
		return "Hysteria2 (UDP)"
	}
	return p.Network
}

// Check fetches the test page through p once.
func Check(p *profile.Profile, sockopt map[string]any) error { return try(p, sockopt) }

func try(p *profile.Profile, sockopt map[string]any) error {
	cfg, _ := json.Marshal(map[string]any{
		"log":       map[string]any{"loglevel": "none"},
		"outbounds": []any{p.Outbound("proxy", sockopt)},
	})
	inst, err := engine.Start(cfg, "")
	if err != nil {
		return err
	}
	defer inst.Close()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, err := core.Dial(ctx, inst, xnet.TCPDestination(xnet.ParseAddress(TestHost), TestPort))
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		_, err := conn.Write([]byte("HEAD /generate_204 HTTP/1.1\r\nHost: " + TestHost + "\r\nConnection: close\r\n\r\n"))
		if err == nil {
			var line string
			line, err = bufio.NewReader(conn).ReadString('\n')
			if err == nil && !strings.HasPrefix(line, "HTTP/") {
				err = errors.New("неожиданный ответ")
			}
		}
		done <- err
	}()
	select {
	case err = <-done:
	case <-ctx.Done():
		err = errors.New("таймаут")
	}
	conn.Close()
	return err
}

// Remember returns link updated with the variant that worked (fp and, when the
// server has an XHTTP fallback, the preferred transport).
func Remember(link string, v *profile.Profile) string {
	if v.Network != "hysteria" {
		link = SetParam(link, "fp", v.Fingerprint)
	}
	if v.XPath != "" || v.HyPort != 0 {
		link = SetParam(link, "prefer", v.Network)
	}
	return link
}

// SetParam returns link with query parameter key set to val.
func SetParam(link, key, val string) string {
	re := regexp.MustCompile(`([?&])` + regexp.QuoteMeta(key) + `=[^&#]*`)
	if re.MatchString(link) {
		return re.ReplaceAllString(link, "${1}"+key+"="+val)
	}
	frag := ""
	if i := strings.IndexByte(link, '#'); i >= 0 {
		link, frag = link[:i], link[i:]
	}
	sep := "?"
	if strings.Contains(link, "?") {
		sep = "&"
	}
	return link + sep + key + "=" + val + frag
}
