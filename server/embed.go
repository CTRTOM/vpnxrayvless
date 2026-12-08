// Package server holds the VPS installer script shipped inside the apps.
package server

import _ "embed"

//go:embed install.sh
var Script []byte
