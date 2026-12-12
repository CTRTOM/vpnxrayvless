// Package server installs the bundled service on one explicitly selected SSH host.
package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"embed"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"vpnx/clientconfig"
)

//go:embed configure.py install.sh vpnxray.service
var files embed.FS

type Login struct {
	IP       string
	Port     int
	Password string
	Key      string
	SNI      string
}

func bundle() ([]byte, error) {
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tarball := tar.NewWriter(gz)
	for _, name := range []string{"configure.py", "install.sh", "vpnxray.service"} {
		data, err := files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		err = tarball.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data))})
		if err != nil {
			return nil, err
		}
		if _, err = tarball.Write(data); err != nil {
			return nil, err
		}
	}
	if err := tarball.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type limitedOutput struct{ buf bytes.Buffer }

func (o *limitedOutput) Write(p []byte) (int, error) {
	if o.buf.Len()+len(p) > 2048 {
		return 0, errors.New("слишком длинный ответ установщика")
	}
	return o.buf.Write(p)
}

// tailBuffer keeps the last max bytes of stderr for actionable error reporting.
type tailBuffer struct {
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) LastLines(n int) string {
	s := strings.TrimSpace(string(t.buf))
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func Install(c Login, confirm func(endpoint, fingerprint string) bool) (string, error) {
	ip, err := netip.ParseAddr(c.IP)
	if err != nil || !ip.Is4() || c.Port < 1 || c.Port > 65535 {
		return "", errors.New("проверьте IPv4 и SSH-порт")
	}
	sni := strings.TrimSpace(c.SNI)
	if sni != "" {
		if _, err := clientconfig.Domains([]string{sni}); err != nil {
			return "", fmt.Errorf("некорректный SNI: %w", err)
		}
	}
	var auths []ssh.AuthMethod
	if c.Key != "" {
		signer, err := ssh.ParsePrivateKey([]byte(c.Key))
		var encrypted *ssh.PassphraseMissingError
		if errors.As(err, &encrypted) {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(c.Key), []byte(c.Password))
		}
		if err != nil {
			return "", errors.New("не удалось открыть SSH-ключ: проверьте формат и парольную фразу")
		}
		auths = append(auths, ssh.PublicKeys(signer))
	} else {
		if c.Password == "" {
			return "", errors.New("введите пароль root или выберите SSH-ключ")
		}
		pw := c.Password
		auths = append(auths,
			ssh.Password(pw),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = pw
				}
				return answers, nil
			}),
		)
	}
	endpoint := net.JoinHostPort(ip.String(), strconv.Itoa(c.Port))
	conn, err := net.DialTimeout("tcp", endpoint, 15*time.Second)
	if err != nil {
		return "", fmt.Errorf("соединение SSH: %w", err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Minute))
	config := &ssh.ClientConfig{
		User: "root",
		Auth: auths,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if !confirm(endpoint, ssh.FingerprintSHA256(key)) {
				return errors.New("ключ сервера не подтверждён")
			}
			return nil
		},
	}
	sc, ch, req, err := ssh.NewClientConn(conn, endpoint, config)
	if err != nil {
		return "", fmt.Errorf("SSH: %w", err)
	}
	client := ssh.NewClient(sc, ch, req)
	defer client.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Minute))
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	payload, err := bundle()
	if err != nil {
		return "", err
	}
	out := new(limitedOutput)
	errBuf := &tailBuffer{max: 8192}
	session.Stdin = bytes.NewReader(payload)
	session.Stdout = out
	session.Stderr = errBuf
	command := `set -eu; d=$(mktemp -d); trap 'rm -rf -- "$d"' EXIT; cd "$d"; tar xzf -; bash install.sh ` + ip.String()
	if sni != "" {
		command += " " + sni
	}
	if err = session.Run(command); err != nil {
		detail := errBuf.LastLines(6)
		if detail != "" {
			return "", fmt.Errorf("установка прервана (%w):\n%s", err, detail)
		}
		return "", fmt.Errorf("установка прервана (%w). Проверьте ОС (Debian 12+/Ubuntu 22.04+), доступ к GitHub и порт 443", err)
	}
	profile := strings.TrimSpace(out.buf.String())
	host, err := clientconfig.Address(profile)
	if err != nil || host != ip.String() {
		return "", errors.New("сервер вернул неверный профиль")
	}
	return profile, nil
}
