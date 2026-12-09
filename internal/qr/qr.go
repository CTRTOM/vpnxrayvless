// Package qr renders share links as QR codes.
package qr

import qrcode "github.com/skip2/go-qrcode"

// PNG returns a 640×640 PNG of text with a quiet zone.
func PNG(text string) ([]byte, error) {
	return qrcode.Encode(text, qrcode.Medium, 640)
}
