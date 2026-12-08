// Package engine runs Xray-core in-process.
package engine

import (
	"bytes"
	"os"

	"github.com/xtls/xray-core/core"
	_ "github.com/xtls/xray-core/main/distro/all"
)

// Start launches Xray with a JSON config. assetDir holds geoip.dat / geosite.dat.
func Start(config []byte, assetDir string) (*core.Instance, error) {
	if assetDir != "" {
		os.Setenv("XRAY_LOCATION_ASSET", assetDir)
	}
	cfg, err := core.LoadConfig("json", bytes.NewReader(config))
	if err != nil {
		return nil, err
	}
	inst, err := core.New(cfg)
	if err != nil {
		return nil, err
	}
	if err := inst.Start(); err != nil {
		inst.Close()
		return nil, err
	}
	return inst, nil
}

// Version returns the Xray-core version.
func Version() string { return core.Version() }
