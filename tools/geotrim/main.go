// geotrim keeps only the categories VPNX uses from full geoip.dat / geosite.dat files.
//
//	go run ./tools/geotrim -geoip full-geoip.dat -geosite full-geosite.dat -out internal/geodata/data
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/xtls/xray-core/app/router"
	"google.golang.org/protobuf/proto"

	"vpnx/internal/xcfg"
)

func main() {
	ipIn := flag.String("geoip", "", "full geoip.dat")
	siteIn := flag.String("geosite", "", "full geosite.dat")
	out := flag.String("out", "internal/geodata/data", "output dir")
	flag.Parse()

	b, err := os.ReadFile(*ipIn)
	check(err)
	var ips router.GeoIPList
	check(proto.Unmarshal(b, &ips))
	want := set(xcfg.GeoIPCodes())
	var ipOut router.GeoIPList
	for _, e := range ips.Entry {
		if want[strings.ToLower(e.CountryCode)] {
			ipOut.Entry = append(ipOut.Entry, e)
			delete(want, strings.ToLower(e.CountryCode))
		}
	}
	missing(want, "geoip")

	b, err = os.ReadFile(*siteIn)
	check(err)
	var sites router.GeoSiteList
	check(proto.Unmarshal(b, &sites))
	want = set(xcfg.GeoSiteCodes())
	var siteOut router.GeoSiteList
	for _, e := range sites.Entry {
		if want[strings.ToLower(e.CountryCode)] {
			siteOut.Entry = append(siteOut.Entry, e)
			delete(want, strings.ToLower(e.CountryCode))
		}
	}
	missing(want, "geosite")

	check(os.MkdirAll(*out, 0o755))
	write(filepath.Join(*out, "geoip.dat"), &ipOut)
	write(filepath.Join(*out, "geosite.dat"), &siteOut)
}

func set(l []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range l {
		m[s] = true
	}
	return m
}

func missing(m map[string]bool, what string) {
	for k := range m {
		log.Fatalf("%s: category %q not found", what, k)
	}
}

func write(p string, m proto.Message) {
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	check(err)
	check(os.WriteFile(p, b, 0o644))
	log.Printf("%s: %d bytes", p, len(b))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
