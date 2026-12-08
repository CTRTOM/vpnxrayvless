//go:build android

package main

import (
	"context"
	"net"
	"time"

	"vpnx/internal/deploy"
)

// Android has no /etc/resolv.conf for the pure Go resolver.
func init() {
	deploy.Dialer.Resolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 5 * time.Second}
			c, err := d.DialContext(ctx, network, "8.8.8.8:53")
			if err != nil {
				c, err = d.DialContext(ctx, network, "1.1.1.1:53")
			}
			return c, err
		},
	}
}
