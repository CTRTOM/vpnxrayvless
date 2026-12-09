// vpnx: command-line tool and Android helper.
//
//	vpnx install -host IP [-port 22] [-user root] [-key FILE] [-sni auto] [-name NAME]
//	vpnx add|remove -host IP -name NAME ...
//	vpnx list|status|uninstall -host IP ...
//	vpnx socks [-listen 127.0.0.1:10808] [-settings FILE] LINK
//	vpnx config [-platform windows|android|socks] [-settings FILE] LINK
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/term"

	"vpnx/internal/deploy"
	"vpnx/internal/engine"
	"vpnx/internal/geodata"
	"vpnx/internal/profile"
	"vpnx/internal/qr"
	"vpnx/internal/xcfg"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "install", "add", "remove", "list", "status", "uninstall":
		err = cliDeploy(cmd, args)
	case "socks":
		err = cliSocks(args)
	case "config":
		err = cliConfig(args)
	case "version":
		fmt.Println("vpnx", version, "xray", engine.Version())
	case "app-hostkey":
		err = appHostKey()
	case "app-deploy":
		err = appDeploy()
	case "android-run":
		err = androidRun(args)
	case "app-qr":
		err = appQR()
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `vpnx `+version+`
  vpnx install -host IP [-port 22] [-user root] [-key FILE] [-sni auto|DOMAIN] [-name NAME]
  vpnx add|remove -host IP -name NAME [ssh flags]
  vpnx list|status|uninstall -host IP [ssh flags]
  vpnx socks [-listen 127.0.0.1:10808] [-settings FILE] VLESS_LINK
  vpnx config [-platform windows|android|socks] [-settings FILE] VLESS_LINK
`)
	os.Exit(2)
}

func cliDeploy(action string, args []string) error {
	fs := flag.NewFlagSet(action, flag.ExitOnError)
	var r deploy.Request
	var keyFile string
	fs.StringVar(&r.Host, "host", "", "server IP")
	fs.IntVar(&r.Port, "port", 22, "SSH port")
	fs.StringVar(&r.User, "user", "root", "SSH user")
	fs.StringVar(&keyFile, "key", "", "private key file (otherwise password is asked)")
	fs.StringVar(&r.SNI, "sni", "auto", "REALITY camouflage domain")
	fs.StringVar(&r.Name, "name", "", "user name")
	fs.IntVar(&r.VPNPort, "vpn-port", 0, "VPN TCP port (default 443)")
	fs.Parse(args)
	r.Action = action
	if keyFile != "" {
		b, err := os.ReadFile(keyFile)
		if err != nil {
			return err
		}
		r.Key = string(b)
		if strings.Contains(r.Key, "ENCRYPTED") {
			r.Passphrase = askSecret("Парольная фраза ключа: ")
		}
	} else {
		r.Password = askSecret(fmt.Sprintf("Пароль %s@%s: ", r.User, r.Host))
	}
	ctx := context.Background()
	fp, err := deploy.HostKey(ctx, r)
	if err != nil {
		return err
	}
	fmt.Printf("Отпечаток ключа сервера: %s\nПродолжить? [y/N] ", fp)
	ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" && a != "д" && a != "да" {
		return fmt.Errorf("отменено")
	}
	r.Fingerprint = fp
	res, err := deploy.Run(ctx, r, func(s string) { fmt.Println(s) })
	if err != nil {
		return err
	}
	for _, l := range res.Links {
		fmt.Printf("\n%s:\n%s\n", l.Name, l.URL)
	}
	return nil
}

func askSecret(prompt string) string {
	fmt.Fprint(os.Stderr, prompt)
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, _ := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b)
	}
	s, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(s)
}

func loadSettings(file string) (xcfg.Settings, error) {
	s := xcfg.Defaults()
	if file == "" {
		return s, nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

func cliConfig(args []string) error {
	fs := flag.NewFlagSet("config", flag.ExitOnError)
	platform := fs.String("platform", "socks", "windows|android|socks")
	sfile := fs.String("settings", "", "settings JSON")
	iface := fs.String("interface", "", "bind interface")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}
	p, err := profile.Parse(fs.Arg(0))
	if err != nil {
		return err
	}
	s, err := loadSettings(*sfile)
	if err != nil {
		return err
	}
	b, err := xcfg.Build(p, s, xcfg.Options{Platform: *platform, Interface: *iface})
	if err != nil {
		return err
	}
	os.Stdout.Write(append(b, '\n'))
	return nil
}

func cliSocks(args []string) error {
	fs := flag.NewFlagSet("socks", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:10808", "SOCKS5 listen address")
	sfile := fs.String("settings", "", "settings JSON")
	assets := fs.String("assets", "", "dir for geo files (default: temp)")
	loglevel := fs.String("log", "warning", "log level")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}
	p, err := profile.Parse(fs.Arg(0))
	if err != nil {
		return err
	}
	s, err := loadSettings(*sfile)
	if err != nil {
		return err
	}
	if *assets == "" {
		*assets = os.TempDir() + "/vpnx-assets"
	}
	if err := geodata.Extract(*assets); err != nil {
		return err
	}
	b, err := xcfg.Build(p, s, xcfg.Options{Platform: "socks", SocksListen: *listen, LogLevel: *loglevel})
	if err != nil {
		return err
	}
	inst, err := engine.Start(b, *assets)
	if err != nil {
		return err
	}
	defer inst.Close()
	fmt.Println("SOCKS5 прокси:", *listen)
	waitSignal(nil)
	return nil
}

func waitSignal(extra <-chan struct{}) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-ch:
	case <-extra:
	}
}

// ---- machine interface used by the Android app ----

func emit(kind, msg string) {
	fmt.Println(kind + " " + strings.ReplaceAll(msg, "\n", " "))
}

func readRequest() (deploy.Request, error) {
	var r deploy.Request
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

func appHostKey() error {
	r, err := readRequest()
	if err != nil {
		emit("ERROR", err.Error())
		return nil
	}
	fp, err := deploy.HostKey(context.Background(), r)
	if err != nil {
		emit("ERROR", err.Error())
		return nil
	}
	emit("RESULT", fp)
	return nil
}

func appDeploy() error {
	r, err := readRequest()
	if err != nil {
		emit("ERROR", err.Error())
		return nil
	}
	res, err := deploy.Run(context.Background(), r, func(s string) { emit("LOG", s) })
	if err != nil {
		emit("ERROR", err.Error())
		return nil
	}
	b, _ := json.Marshal(res)
	emit("RESULT", string(b))
	return nil
}

// appQR reads a link on stdin and prints "RESULT <base64 PNG>" with its QR code.
func appQR() error {
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	png, err := qr.PNG(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	fmt.Println("RESULT " + base64.StdEncoding.EncodeToString(png))
	return nil
}
