// Android UI talks to this packaged executable through private process pipes.
package main

import (
	"encoding/json"
	"os"
	"vpnx/clientconfig"
	"vpnx/server"
)

type reply struct {
	Event string `json:"event"`
	Value string `json:"value"`
}

func main() {
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	var request struct {
		Mode, Profile string
		Login         server.Login
		Rules         clientconfig.Rules
	}
	if err := in.Decode(&request); err != nil {
		os.Exit(1)
	}
	var result string
	var err error
	switch request.Mode {
	case "install":
		result, err = server.Install(request.Login, func(_ string, fp string) bool {
			if out.Encode(reply{"hostKey", fp}) != nil {
				return false
			}
			var ok bool
			return in.Decode(&ok) == nil && ok
		})
	case "config":
		var data []byte
		data, err = clientconfig.Build("android", request.Profile, request.Rules)
		result = string(data)
	case "validate":
		_, err = clientconfig.Domains(request.Rules.Sites)
		if err == nil {
			err = clientconfig.ValidateDPI(request.Rules.DPI)
		}
	default:
		os.Exit(1)
	}
	if err != nil {
		out.Encode(reply{"error", err.Error()})
		os.Exit(1)
	}
	out.Encode(reply{"ok", result})
}
