// Package deploy installs and manages the VPNX server on a VPS over SSH.
package deploy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"vpnx/server"
)

// Request describes one SSH operation.
type Request struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	Password    string `json:"password,omitempty"`
	Key         string `json:"key,omitempty"`        // private key text (OpenSSH/PEM)
	Passphrase  string `json:"passphrase,omitempty"` // for an encrypted key
	Fingerprint string `json:"fingerprint,omitempty"`
	// Action: install, add, remove, list, status, check, uninstall
	Action  string `json:"action"`
	SNI     string `json:"sni,omitempty"`
	Name    string `json:"name,omitempty"`
	VPNPort int    `json:"vpnPort,omitempty"`
}

// Link is a client profile created on the server.
type Link struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Result of an action.
type Result struct {
	Links       []Link `json:"links"`
	Fingerprint string `json:"fingerprint"`
	Problems    int    `json:"problems"` // failed checks (action "check")
}

// ErrHostKeyMismatch is returned when the server key differs from the expected one.
var ErrHostKeyMismatch = errors.New("ключ SSH-сервера не совпадает с подтверждённым — возможна атака «человек посередине»")

var nameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

func (r *Request) normalize() error {
	r.Host = strings.TrimSpace(r.Host)
	r.Host = strings.TrimSuffix(strings.TrimPrefix(r.Host, "["), "]")
	if r.Host == "" {
		return errors.New("укажите IP-адрес сервера")
	}
	if r.Port == 0 {
		r.Port = 22
	}
	if r.User == "" {
		r.User = "root"
	}
	if r.Password == "" && strings.TrimSpace(r.Key) == "" {
		return errors.New("укажите пароль или приватный ключ SSH")
	}
	if r.Action == "" {
		r.Action = "install"
	}
	if r.Name != "" && !nameRe.MatchString(r.Name) {
		return errors.New("имя пользователя: 1–32 символа латиницы, цифр, . _ -")
	}
	if r.SNI != "" && r.SNI != "auto" && !regexp.MustCompile(`^[A-Za-z0-9.-]+$`).MatchString(r.SNI) {
		return errors.New("неверный домен маскировки")
	}
	return nil
}

func (r *Request) authMethods() ([]ssh.AuthMethod, error) {
	var m []ssh.AuthMethod
	if k := strings.TrimSpace(r.Key); k != "" {
		var signer ssh.Signer
		var err error
		if r.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(k+"\n"), []byte(r.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(k + "\n"))
		}
		if err != nil {
			var pm *ssh.PassphraseMissingError
			if errors.As(err, &pm) {
				return nil, errors.New("ключ зашифрован — введите парольную фразу")
			}
			return nil, fmt.Errorf("не удалось прочитать ключ: %w", err)
		}
		m = append(m, ssh.PublicKeys(signer))
	}
	if r.Password != "" {
		pw := r.Password
		m = append(m, ssh.Password(pw))
		m = append(m, ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
			a := make([]string, len(qs))
			for i := range a {
				a[i] = pw
			}
			return a, nil
		}))
	}
	return m, nil
}

// Dialer can be replaced on platforms without a usable system resolver.
var Dialer = &net.Dialer{Timeout: 15 * time.Second}

func dial(ctx context.Context, r *Request, check func(string) error) (*ssh.Client, string, error) {
	if err := r.normalize(); err != nil {
		return nil, "", err
	}
	auth, err := r.authMethods()
	if err != nil {
		return nil, "", err
	}
	var seen string
	cfg := &ssh.ClientConfig{
		User: r.User,
		Auth: auth,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = ssh.FingerprintSHA256(key)
			return check(seen)
		},
		Timeout: 20 * time.Second,
	}
	addr := net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
	conn, err := Dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, seen, fmt.Errorf("нет соединения с %s: %w", addr, err)
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		if errors.Is(err, ErrHostKeyMismatch) || errors.Is(err, errProbe) {
			return nil, seen, err
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, seen, errors.New("SSH: неверный логин, пароль или ключ")
		}
		return nil, seen, fmt.Errorf("SSH: %w", err)
	}
	return ssh.NewClient(c, chans, reqs), seen, nil
}

var errProbe = errors.New("probe")

// HostKey connects and returns the SHA256 fingerprint of the server host key without logging in.
func HostKey(ctx context.Context, r Request) (string, error) {
	if r.Password == "" && r.Key == "" {
		r.Password = "x"
	}
	_, fp, err := dial(ctx, &r, func(string) error { return errProbe })
	if fp != "" {
		return fp, nil
	}
	if err == nil {
		err = errors.New("сервер не прислал ключ")
	}
	return "", err
}

// Run executes the action. logf receives progress lines.
func Run(ctx context.Context, r Request, logf func(string)) (*Result, error) {
	if logf == nil {
		logf = func(string) {}
	}
	logf(fmt.Sprintf("Подключение к %s:%d…", r.Host, r.Port))
	client, fp, err := dial(ctx, &r, func(fp string) error {
		if r.Fingerprint != "" && r.Fingerprint != fp {
			return ErrHostKeyMismatch
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	defer client.Close()
	go func() {
		<-ctx.Done()
		client.Close()
	}()
	logf("Вход выполнен, ключ сервера " + fp)

	sudo := ""
	if r.User != "root" {
		sudo = "sudo -S -p '' "
		if r.Password == "" {
			sudo = "sudo -n "
		}
	}

	rnd := make([]byte, 6)
	rand.Read(rnd)
	path := "/tmp/vpnx-" + hex.EncodeToString(rnd) + ".sh"
	if err := upload(client, path, server.Script); err != nil {
		return nil, fmt.Errorf("не удалось загрузить скрипт: %w", err)
	}

	args := []string{r.Action}
	switch r.Action {
	case "install":
		args = append(args, "--host", r.Host)
		if r.SNI != "" {
			args = append(args, "--sni", r.SNI)
		}
		if r.VPNPort != 0 {
			args = append(args, "--port", strconv.Itoa(r.VPNPort))
		}
		if r.Name != "" {
			args = append(args, "--name", r.Name)
		}
	case "add", "remove":
		if r.Name == "" {
			return nil, errors.New("укажите имя пользователя")
		}
		args = append(args, r.Name)
	case "list", "status", "check", "uninstall":
	default:
		return nil, fmt.Errorf("неизвестное действие %q", r.Action)
	}
	for i, a := range args {
		args[i] = shellQuote(a)
	}
	cmd := fmt.Sprintf("%sbash %s %s; rc=$?; rm -f %s; exit $rc", sudo, path, strings.Join(args, " "), path)

	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	var stdin io.WriteCloser
	if stdin, err = sess.StdinPipe(); err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	sess.Stdout = pw
	sess.Stderr = pw
	if err := sess.Start(cmd); err != nil {
		return nil, err
	}
	if sudo != "" && r.Password != "" {
		io.WriteString(stdin, r.Password+"\n")
	}
	stdin.Close()

	res := &Result{Fingerprint: fp}
	var lastErr string
	ok := false
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			switch {
			case strings.HasPrefix(line, "VPNX-LINK "):
				f := strings.SplitN(line, " ", 3)
				if len(f) == 3 {
					res.Links = append(res.Links, Link{Name: f[1], URL: f[2]})
				}
			case strings.HasPrefix(line, "VPNX-CHECK "):
				f := strings.SplitN(line, " ", 3)
				if len(f) == 3 {
					mark := map[string]string{"ok": "✔", "warn": "⚠", "fail": "✖"}[f[1]]
					if f[1] == "fail" {
						res.Problems++
					}
					logf(mark + " " + f[2])
				}
			case line == "VPNX-OK":
				ok = true
			case strings.HasPrefix(line, "VPNX-ERROR "):
				lastErr = strings.TrimPrefix(line, "VPNX-ERROR ")
				logf("Ошибка: " + lastErr)
			case strings.HasPrefix(line, "[vpnx] "):
				logf(strings.TrimPrefix(line, "[vpnx] "))
			default:
				if strings.TrimSpace(line) != "" {
					logf(line)
				}
			}
		}
	}()
	werr := sess.Wait()
	pw.Close()
	<-done
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !ok {
		if lastErr != "" {
			return nil, errors.New(lastErr)
		}
		if werr != nil {
			return nil, fmt.Errorf("скрипт завершился с ошибкой: %v", werr)
		}
		return nil, errors.New("скрипт завершился без результата")
	}
	return res, nil
}

func upload(c *ssh.Client, path string, data []byte) error {
	s, err := c.NewSession()
	if err != nil {
		return err
	}
	defer s.Close()
	s.Stdin = bytes.NewReader(data)
	var out bytes.Buffer
	s.Stderr = &out
	if err := s.Run("umask 077; cat > " + shellQuote(path)); err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
