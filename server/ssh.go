// Package server installs the bundled Debian service on one explicitly selected SSH host.
package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"embed"
	"errors"
	"fmt"
	"io"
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

func Install(c Login, confirm func(endpoint, fingerprint string) bool) (string, error) {
	ip, err := netip.ParseAddr(c.IP)
	if err != nil || !ip.Is4() || c.Port < 1 || c.Port > 65535 {
		return "", errors.New("проверьте IPv4 и SSH-порт")
	}
	var auth ssh.AuthMethod
	if c.Key != "" {
		signer, err := ssh.ParsePrivateKey([]byte(c.Key))
		var encrypted *ssh.PassphraseMissingError
		if errors.As(err, &encrypted) {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(c.Key), []byte(c.Password))
		}
		if err != nil {
			return "", errors.New("не удалось открыть SSH-ключ: проверьте формат и парольную фразу")
		}
		auth = ssh.PublicKeys(signer)
	} else {
		if c.Password == "" {
			return "", errors.New("введите пароль root или выберите SSH-ключ")
		}
		auth = ssh.Password(c.Password)
	}
	endpoint := net.JoinHostPort(ip.String(), strconv.Itoa(c.Port))
	conn, err := net.DialTimeout("tcp", endpoint, 15*time.Second)
	if err != nil {
		return "", fmt.Errorf("соединение SSH: %w", err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Minute))
	config := &ssh.ClientConfig{User: "root", Auth: []ssh.AuthMethod{auth}, HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if !confirm(endpoint, ssh.FingerprintSHA256(key)) {
			return errors.New("ключ сервера не подтверждён")
		}
		return nil
	}}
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
	session.Stdin = bytes.NewReader(payload)
	session.Stdout = out
	session.Stderr = io.Discard
	command := `set -eu; d=$(mktemp -d); trap 'rm -rf -- "$d"' EXIT; cd "$d"; tar xzf -; bash install.sh ` + ip.String()
	if err = session.Run(command); err != nil {
		return "", fmt.Errorf("установка прервана (%w). Проверьте Debian 12, доступ к GitHub и порт 443", err)
	}
	profile := strings.TrimSpace(out.buf.String())
	host, err := clientconfig.Address(profile)
	if err != nil || host != ip.String() {
		return "", errors.New("сервер вернул неверный профиль")
	}
	return profile, nil
}
