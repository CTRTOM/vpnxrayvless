// Package probe finds a TLS fingerprint that gets through the local network.
//
// Some DPI systems drop particular ClientHello shapes (e.g. Chrome's large
// post-quantum one). Before connecting, the client checks the server with the
// fingerprint from the link and, if that fails, tries the others.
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

// Candidates are tried in this order after the link's own fingerprint.
var Candidates = []string{"firefox", "safari", "chrome", "ios", "edge", "android", "randomized"}

// TestHost and TestPort are fetched through the server to prove the tunnel works.
var (
	TestHost = "www.gstatic.com"
	TestPort = xnet.Port(80)
)

const timeout = 7 * time.Second

// Pick returns a fingerprint that works for p (p.Fingerprint first) and whether
// any did. sockopt is applied to the test connection (interface binding).
func Pick(p *profile.Profile, sockopt map[string]any, logf func(string)) (string, bool) {
	if p.Security != "reality" && p.Security != "tls" {
		return p.Fingerprint, true
	}
	first := p.Fingerprint
	err := try(p, first, sockopt)
	if err == nil {
		return first, true
	}
	logf("Проверка соединения с отпечатком " + first + " не прошла (" + err.Error() + "), подбираю другой")

	var rest []string
	for _, fp := range Candidates {
		if fp != first {
			rest = append(rest, fp)
		}
	}
	type res struct {
		fp  string
		err error
	}
	ch := make(chan res, len(rest))
	for _, fp := range rest {
		go func(fp string) { ch <- res{fp, try(p, fp, sockopt)} }(fp)
	}
	ok := map[string]bool{}
	for range rest {
		r := <-ch
		ok[r.fp] = r.err == nil
	}
	for _, fp := range rest {
		if ok[fp] {
			logf("Работает отпечаток " + fp)
			return fp, true
		}
	}
	logf("Ни один отпечаток не прошёл проверку — сервер недоступен или блокируется иначе")
	return first, false
}

func try(p *profile.Profile, fp string, sockopt map[string]any) error {
	q := *p
	q.Fingerprint = fp
	cfg, _ := json.Marshal(map[string]any{
		"log":       map[string]any{"loglevel": "none"},
		"outbounds": []any{q.Outbound("proxy", sockopt)},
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

var fpRe = regexp.MustCompile(`([?&])fp=[^&#]*`)

// SetFingerprint returns link with its fp parameter set to fp.
func SetFingerprint(link, fp string) string {
	if fpRe.MatchString(link) {
		return fpRe.ReplaceAllString(link, "${1}fp="+fp)
	}
	i := strings.IndexAny(link, "#")
	frag := ""
	if i >= 0 {
		link, frag = link[:i], link[i:]
	}
	sep := "?"
	if strings.Contains(link, "?") {
		sep = "&"
	}
	return link + sep + "fp=" + fp + frag
}
