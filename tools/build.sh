#!/usr/bin/env bash
# Linux x86_64; runs from any directory.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
b=$root/.build
mkdir -p dist "$b"
python3 tools/fetch.py
mkdir -p "$b/toolchain"
tar -xzf "$b/go.tar.gz" -C "$b/toolchain"
export PATH="$b/toolchain/go/bin:$PATH" GOCACHE="$b/go-cache" GOTOOLCHAIN=local GOFLAGS=-buildvcs=false
unzip -qo "$b/buildtools.zip" -d "$b/sdk"
sdk="$b/sdk/android-15"
unzip -qo "$b/platform.zip" android-35/android.jar -d "$b/sdk"
platform=$b/sdk/android-35/android.jar
stage=$(mktemp -d "$b/build-XXXXXX")
trap 'rm -rf -- "$stage"' EXIT
mkdir -p "$stage"/{classes,lib/arm64-v8a,assets,win}
unzip -p "$b/android.zip" xray > "$stage/lib/arm64-v8a/libxray.so"
unzip -p "$b/hev.aar" jni/arm64-v8a/libhev-socks5-tunnel.so > "$stage/lib/arm64-v8a/libhev-socks5-tunnel.so"
unzip -p "$b/hev.aar" classes.jar > "$stage/hev.jar"
unzip -p "$b/android.zip" LICENSE > "$stage/assets/LICENSE-Xray"
cp licenses/hev.txt common/client.json "$stage/assets/"
java -jar "$b/ecj.jar" -nowarn -1.8 -encoding UTF-8 -bootclasspath "$platform:$sdk/core-lambda-stubs.jar" -classpath "$stage/hev.jar" -d "$stage/classes" android/src/net/vpnx/client/*.java
(cd "$stage/classes" && zip -q -r "$stage/app.jar" .)
"$sdk/d8" --min-api 30 --lib "$platform" --output "$stage" "$stage/app.jar" "$stage/hev.jar"
"$sdk/aapt2" link -I "$platform" --manifest android/AndroidManifest.xml -A "$stage/assets" -o "$stage/base.apk"
(cd "$stage" && zip -q base.apk classes.dex lib/arm64-v8a/*.so)
"$sdk/zipalign" -f -p 4 "$stage/base.apk" "$stage/aligned.apk"
if [[ ! -f $b/debug.p12 ]]; then
  keytool -genkeypair -keystore "$b/debug.p12" -storetype PKCS12 -storepass android -alias vpnx-dev -keyalg RSA -keysize 3072 -validity 3650 -dname CN=VPNX-Development
fi
"$sdk/apksigner" sign --ks "$b/debug.p12" --ks-pass pass:android --out "$stage/VPNX-arm64.apk" "$stage/aligned.apk"
"$sdk/apksigner" verify "$stage/VPNX-arm64.apk"
(cd windows && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o "$stage/win/VPNX.exe" .)
unzip -q "$b/windows.zip" xray.exe wintun.dll LICENSE LICENSE-Wintun -d "$stage/win"
(cd "$stage/win" && zip -q "$stage/VPNX-windows-x64.zip" *)
mv "$stage/VPNX-arm64.apk" "$stage/VPNX-windows-x64.zip" dist/
zip -q "$stage/VPNX-installer.zip" deploy.py server/configure.py server/install.sh server/vpnxray.service README.md
mv "$stage/VPNX-installer.zip" dist/
