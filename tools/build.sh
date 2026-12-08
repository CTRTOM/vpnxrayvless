#!/usr/bin/env bash
# Builds everything except the APK packaging step (needs Android SDK, see .github/workflows/build.yml).
#   VERSION=1.0.0 tools/build.sh
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION=${VERSION:-dev}
XRAY_VERSION=26.3.27
WINTUN_SHA256=${WINTUN_SHA256:-}
mkdir -p dist .build
export CGO_ENABLED=0
LDFLAGS="-s -w -buildid= -X main.version=$VERSION"

# wintun.dll from the official Xray Windows build (checksum-verified)
if [[ ! -f cmd/vpnx-windows/wintun.dll ]]; then
  url=https://github.com/XTLS/Xray-core/releases/download/v$XRAY_VERSION/Xray-windows-64.zip
  curl -fsSL -o .build/xray-win.zip "$url"
  curl -fsSL -o .build/xray-win.zip.dgst "$url.dgst"
  want=$(awk -F'= ' '/^SHA2-256=/{print $2}' .build/xray-win.zip.dgst)
  got=$(sha256sum .build/xray-win.zip | cut -d' ' -f1)
  [[ $want == "$got" ]] || { echo "checksum mismatch" >&2; exit 1; }
  unzip -qo .build/xray-win.zip wintun.dll LICENSE-wintun.txt -d cmd/vpnx-windows/
fi

# Windows resources (icon, admin manifest, version)
(cd cmd/vpnx-windows && go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64 \
  --file-version "${VERSION#v}.0" --product-version "${VERSION#v}.0" 2>/dev/null || \
  go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64)

GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS -H windowsgui" -o .build/win/VPNX.exe ./cmd/vpnx-windows
cp cmd/vpnx-windows/wintun.dll .build/win/
[[ -f cmd/vpnx-windows/LICENSE-wintun.txt ]] && cp cmd/vpnx-windows/LICENSE-wintun.txt .build/win/
cp LICENSE .build/win/LICENSE.txt
(cd .build/win && rm -f ../../dist/VPNX-$VERSION-windows-x64.zip && zip -q -9 ../../dist/VPNX-$VERSION-windows-x64.zip *)

# Android helper (Xray + SSH installer), shipped inside the APK as libvpnx.so
mkdir -p android/app/src/main/jniLibs/arm64-v8a
GOOS=android GOARCH=arm64 go build -trimpath -ldflags "$LDFLAGS" -o android/app/src/main/jniLibs/arm64-v8a/libvpnx.so ./cmd/vpnx

# Command-line tool
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o dist/vpnx-$VERSION-linux-amd64 ./cmd/vpnx
cp server/install.sh dist/vpnx-server-install.sh
ls -la dist
