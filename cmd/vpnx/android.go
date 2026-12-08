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

	"golang.org/x/sys/unix"

	"vpnx/internal/engine"
	"vpnx/internal/geodata"
	"vpnx/internal/probe"
	"vpnx/internal/profile"
	"vpnx/internal/xcfg"
)

type runRequest struct {
	Link     string        `json:"link"`
	Settings xcfg.Settings `json:"settings"`
	LogLevel string        `json:"logLevel"`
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
	p, err := profile.Parse(req.Link)
	if err != nil {
		return err
	}
	// pick a transport and TLS fingerprint that pass this network's DPI;
	// the app stores what worked in the link
	v, _ := probe.Pick(p, nil, func(s string) { fmt.Println(s) })
	if v.Fingerprint != p.Fingerprint || v.Network != p.Network {
		fmt.Println("LINK " + probe.Remember(req.Link, v))
	}
	p = v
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
	waitSignal(gone)
	return nil
}
