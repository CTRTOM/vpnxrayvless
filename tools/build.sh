#!/usr/bin/env bash
# Linux x86_64; runs from any directory.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
version=$(tr -d '[:space:]' < VERSION)
b=$root/.build
mkdir -p dist "$b"
python3 tools/fetch.py
mkdir -p "$b/toolchain"
tar -xzf "$b/go.tar.gz" -C "$b/toolchain"
export PATH="$b/toolchain/go/bin:$PATH" GOCACHE="$b/go-cache" GOPATH="$b/gopath" GOMODCACHE="$b/go-mod" GOTOOLCHAIN=local GOFLAGS="-buildvcs=false -mod=readonly"
unzip -qo "$b/buildtools.zip" -d "$b/sdk"
sdk="$b/sdk/android-15"
unzip -qo "$b/platform.zip" android-35/android.jar -d "$b/sdk"
platform=$b/sdk/android-35/android.jar
stage=$(mktemp -d "$b/build-XXXXXX")
trap 'rm -rf -- "$stage"' EXIT
mkdir -p "$stage"/{classes,lib/arm64-v8a,assets,win}
CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "$stage/lib/arm64-v8a/libvpnxhelper.so" ./cmd/mobile
unzip -p "$b/core.aar" jni/arm64-v8a/libgojni.so > "$stage/lib/arm64-v8a/libgojni.so"
unzip -p "$b/core.aar" classes.jar > "$stage/core.jar"
cp licenses/android-lib-xray.txt licenses/xray.txt "$stage/assets/"
java -jar "$b/ecj.jar" -nowarn -1.8 -encoding UTF-8 -bootclasspath "$platform:$sdk/core-lambda-stubs.jar" -classpath "$stage/core.jar" -d "$stage/classes" android/src/net/vpnx/client/*.java
(cd "$stage/classes" && zip -q -r "$stage/app.jar" .)
"$sdk/d8" --min-api 30 --lib "$platform" --output "$stage" "$stage/app.jar" "$stage/core.jar"
"$sdk/aapt2" link -I "$platform" --manifest android/AndroidManifest.xml -A "$stage/assets" -o "$stage/base.apk"
(cd "$stage" && zip -q base.apk classes.dex lib/arm64-v8a/*.so)
"$sdk/zipalign" -f -p 4 "$stage/base.apk" "$stage/aligned.apk"
if [[ ! -f $b/debug.p12 ]]; then
  keytool -genkeypair -keystore "$b/debug.p12" -storetype PKCS12 -storepass android -alias vpnx-dev -keyalg RSA -keysize 3072 -validity 3650 -dname CN=VPNX-Development
fi
"$sdk/apksigner" sign --ks "$b/debug.p12" --ks-pass pass:android --out "$stage/VPNX-arm64.apk" "$stage/aligned.apk"
"$sdk/apksigner" verify "$stage/VPNX-arm64.apk"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui -s -w" -o "$stage/win/VPNX.exe" ./windows
unzip -q "$b/windows.zip" xray.exe wintun.dll LICENSE LICENSE-Wintun -d "$stage/win"
(cd "$stage/win" && zip -q "$stage/VPNX-windows-x64.zip" *)
mv "$stage/VPNX-arm64.apk" "$stage/VPNX-windows-x64.zip" dist/
zip -q "$stage/VPNX-installer.zip" deploy.py server/configure.py server/install.sh server/vpnxray.service README.md VERSION
mv "$stage/VPNX-installer.zip" dist/
(cd dist && zip -q -0 "$stage/VPNX-$version-Android-Windows.zip" VPNX-arm64.apk VPNX-windows-x64.zip)
mv "$stage/VPNX-$version-Android-Windows.zip" dist/
