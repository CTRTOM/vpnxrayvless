//go:build android || linux

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"golang.org/x/sys/unix"

	"vpnx/internal/engine"
	"vpnx/internal/geodata"
	"vpnx/internal/probe"
	"vpnx/internal/profile"
	"vpnx/internal/xcfg"
)

type runServer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Link string `json:"link"`
}

type runRequest struct {
	Link     string        `json:"link"`
	Servers  []runServer   `json:"servers"` // selected first, then failover candidates
	Settings xcfg.Settings `json:"settings"`
	LogLevel string        `json:"logLevel"`
}

// pickServer probes the servers in order and returns the first that works
// (or the first one if none does). It prints "SERVER <id>" and, when the
// working transport/fingerprint changed, "LINK <id> <link>" for the app.
func pickServer(servers []runServer) (*profile.Profile, error) {
	logf := func(s string) { fmt.Println(s) }
	var first *profile.Profile
	firstID := ""
	for i, s := range servers {
		p, err := profile.Parse(s.Link)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			continue
		}
		if first == nil {
			first, firstID = p, s.ID
		}
		if i > 0 {
			fmt.Println("Подключение к " + s.Name + " (" + p.Address + ")")
		}
		v, ok := probe.Pick(p, nil, logf)
		if ok {
			fmt.Println("SERVER " + s.ID)
			if l := probe.Remember(s.Link, v); l != s.Link {
				fmt.Println("LINK " + s.ID + " " + l)
			}
			return v, nil
		}
		if i+1 < len(servers) {
			fmt.Println("Сервер " + s.Name + " недоступен, пробую следующий")
		}
	}
	if first == nil {
		return nil, errors.New("нет серверов")
	}
	if len(servers) > 1 {
		fmt.Println("Ни один сервер не прошёл проверку, подключаюсь к выбранному")
	}
	fmt.Println("SERVER " + firstID)
	return first, nil
}

// androidRun receives the VpnService TUN descriptor over an abstract unix socket
// from the app and runs Xray on it until the app closes the socket or kills us.
func androidRun(args []string) error {
	fs := flag.NewFlagSet("android-run", flag.ExitOnError)
	sock := fs.String("socket", "", "abstract socket name")
	assets := fs.String("assets", "", "dir for geo files")
	fs.Parse(args)

	var req runRequest
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &req); err != nil {
		return err
	}
	if len(req.Servers) == 0 && req.Link != "" {
		req.Servers = []runServer{{Link: req.Link}}
	}
	var p *profile.Profile
	if len(req.Servers) > 0 {
		// pick a server, transport and TLS fingerprint that pass this network's DPI
		p, err = pickServer(req.Servers)
		if err != nil {
			return err
		}
	} else if !req.Settings.DPIBypass {
		return errors.New("нет серверов")
	}
	if err := geodata.Extract(*assets); err != nil {
		return err
	}
	cfg, err := xcfg.Build(p, req.Settings, xcfg.Options{Platform: "android", LogLevel: req.LogLevel})
	if err != nil {
		return err
	}

	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: "@" + *sock, Net: "unix"})
	if err != nil {
		return fmt.Errorf("connect app socket: %w", err)
	}
	defer conn.Close()
	buf := make([]byte, 16)
	oob := make([]byte, unix.CmsgSpace(4))
	_, oobn, _, _, err := conn.ReadMsgUnix(buf, oob)
	if err != nil {
		return fmt.Errorf("receive tun fd: %w", err)
	}
	msgs, err := unix.ParseSocketControlMessage(oob[:oobn])
	if err != nil || len(msgs) == 0 {
		return errors.New("no tun fd received")
	}
	fds, err := unix.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) == 0 {
		return errors.New("no tun fd received")
	}
	os.Setenv("XRAY_TUN_FD", strconv.Itoa(fds[0]))

	inst, err := engine.Start(cfg, *assets)
	if err != nil {
		return err
	}
	defer inst.Close()
	fmt.Println("STARTED")
	conn.Write([]byte{1})

	gone := make(chan struct{})
	go func() {
		// The app keeps the socket open while the tunnel should run.
		io.Copy(io.Discard, conn)
		close(gone)
	}()
	// health check every minute; after two failures ask the app to reconnect
	// (it probes all servers again)
	lost := make(chan struct{})
	if p != nil {
		go func() {
			fails := 0
			for range time.Tick(time.Minute) {
				if err := probe.Check(p, nil); err != nil {
					if fails++; fails >= 2 {
						fmt.Println("Сервер не отвечает (" + err.Error() + "), переподключение")
						close(lost)
						return
					}
				} else {
					fails = 0
				}
			}
		}()
	}
	waitAny(gone, lost)
	select {
	case <-lost:
		fmt.Println("RECONNECT")
	default:
	}
	return nil
}

func waitAny(a, b <-chan struct{}) {
	merged := make(chan struct{})
	go func() {
		select {
		case <-a:
		case <-b:
		}
		close(merged)
	}()
	waitSignal(merged)
}
