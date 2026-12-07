#!/bin/bash
set -euo pipefail
umask 077
source /etc/os-release
[[ $ID == debian && $VERSION_ID == 12 && $EUID == 0 ]] || { echo "Debian 12 and root required" >&2; exit 1; }
case "$(dpkg --print-architecture)" in
  amd64) arch=64; hash=b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82 ;;
  arm64) arch=arm64-v8a; hash=64ed6858982a7f5eb85d88b811089063bd4f17561f4c8f44e0f1dc8e6f6430be ;;
  *) exit 2 ;;
esac
exec 8>/run/vpnxray-install.lock
flock -x 8
export DEBIAN_FRONTEND=noninteractive
apt-get update >&2
apt-get install -y --no-install-recommends curl ca-certificates unzip openssl python3 >&2
curl -fLsS --retry 3 "https://github.com/XTLS/Xray-core/releases/download/v26.11.9/Xray-linux-$arch.zip" -o xray.zip
echo "$hash  xray.zip" | sha256sum -c - >&2
unzip -qo xray.zip xray
chmod 0755 xray
if ! getent passwd vpnxray >/dev/null; then
  useradd --system --user-group --no-create-home --shell /usr/sbin/nologin vpnxray
fi
conf=/etc/vpnxray
install -d -m 0750 -o root -g vpnxray "$conf"
if [[ ! -e $conf/server.key && ! -e $conf/server.crt ]]; then
  openssl req -new -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 825 -subj /CN=vpnxray -keyout server.key -out server.crt >&2
  install -m 0640 -g vpnxray server.key server.crt "$conf"
fi
python3 configure.py "$conf" "$1"
chgrp vpnxray "$conf/config.next.json"
chmod 0640 "$conf/config.next.json"
./xray run -test -config "$conf/config.next.json" -format json >&2
install -d -m 0755 /usr/local/lib/vpnxray
install -m 0755 xray /usr/local/lib/vpnxray/xray.next
mv /usr/local/lib/vpnxray/xray.next /usr/local/lib/vpnxray/xray
mv "$conf/config.next.json" "$conf/config.json"
unit=/etc/systemd/system/vpnxray.service
if ! cmp -s vpnxray.service "$unit"; then
  install -m 0644 vpnxray.service "$unit.next"
  mv -fT "$unit.next" "$unit"
fi
systemctl daemon-reload
systemctl enable vpnxray.service >&2
systemctl restart vpnxray.service
python3 - "$conf" <<'PY'
import hashlib, socket, ssl, sys, time
from pathlib import Path
expected = ssl.PEM_cert_to_DER_cert((Path(sys.argv[1]) / 'server.crt').read_text())
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
ctx.check_hostname = False
ctx.load_verify_locations(cadata=ssl.DER_cert_to_PEM_cert(expected))
for attempt in range(30):
    try:
        with socket.create_connection(('127.0.0.1',443),timeout=2) as raw, ctx.wrap_socket(raw) as tls:
            if tls.getpeercert(binary_form=True) != expected:
                sys.exit("Unexpected TLS certificate on port 443")
        break
    except ConnectionRefusedError:
        if attempt == 29: raise
        time.sleep(0.2)
PY
systemctl is-active --quiet vpnxray.service
mv "$conf/profile.next" "$conf/client.vless"
sync -f "$conf" /usr/local/lib/vpnxray /etc/systemd/system
cat "$conf/client.vless"
