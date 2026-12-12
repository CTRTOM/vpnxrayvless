#!/bin/bash
set -euo pipefail
umask 077

source /etc/os-release
supported=0
if [[ ${ID:-} == debian && ${VERSION_ID:-0} =~ ^[0-9]+$ && ${VERSION_ID:-0} -ge 12 ]]; then
  supported=1
elif [[ ${ID:-} == ubuntu ]]; then
  major=${VERSION_ID%%.*}
  if [[ $major =~ ^[0-9]+$ && $major -ge 22 ]]; then
    supported=1
  fi
fi
if [[ $supported -ne 1 || $EUID -ne 0 ]] || ! command -v systemctl >/dev/null 2>&1; then
  echo "Debian 12+/Ubuntu 22.04+ with systemd and root required (found: ${PRETTY_NAME:-unknown}, uid=$EUID)" >&2
  exit 1
fi

case "$(dpkg --print-architecture)" in
  amd64) arch=64; hash=b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82 ;;
  arm64) arch=arm64-v8a; hash=64ed6858982a7f5eb85d88b811089063bd4f17561f4c8f44e0f1dc8e6f6430be ;;
  *) echo "Unsupported architecture: $(dpkg --print-architecture)" >&2; exit 2 ;;
esac

exec 8>/run/vpnxray-install.lock
flock -x 8

# Check if port 443 is occupied by a non-vpnxray process before proceeding.
if command -v ss >/dev/null 2>&1; then
  holder=$(ss -H -ltnp 'sport = :443' 2>/dev/null || true)
  if [[ -n $holder && $holder != *'"xray"'* ]]; then
    echo "Port 443/TCP is already in use by another service: $holder" >&2
    exit 3
  fi
fi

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

if [[ ! -s $conf/reality.key || ! -s $conf/reality.pub ]]; then
  keys=$(./xray x25519)
  priv=$(printf '%s\n' "$keys" | awk -F': ' '/^PrivateKey:/{print $2; exit}')
  pub=$(printf '%s\n' "$keys" | awk -F': ' '/^(Password|Public)/{print $2; exit}')
  if [[ -z $priv || -z $pub ]]; then
    echo "Failed to parse xray x25519 output" >&2
    exit 4
  fi
  printf '%s\n' "$priv" > reality.key
  printf '%s\n' "$pub" > reality.pub
  install -m 0640 -g vpnxray reality.key reality.pub "$conf"
fi

if [[ ! -s $conf/reality.sid ]]; then
  openssl rand -hex 8 > reality.sid
  install -m 0640 -g vpnxray reality.sid "$conf"
fi

sni="${2:-}"
if [[ -z $sni && -s $conf/reality.sni ]]; then
  sni=$(cat "$conf/reality.sni")
fi
python3 configure.py "$conf" "$1" "$sni"
chgrp vpnxray "$conf/config.next.json"
chmod 0640 "$conf/config.next.json"
./xray run -test -config "$conf/config.next.json" -format json >&2

install -d -m 0755 /usr/local/lib/vpnxray
install -m 0755 xray /usr/local/lib/vpnxray/xray.next
install -m 0755 configure.py /usr/local/lib/vpnxray/configure.py
mv /usr/local/lib/vpnxray/xray.next /usr/local/lib/vpnxray/xray
mv "$conf/config.next.json" "$conf/config.json"

# Enable TCP BBR where supported by the host kernel (best-effort in containers).
if [[ -w /proc/sys/net/ipv4/tcp_congestion_control ]]; then
  cat >/etc/sysctl.d/99-vpnxray-bbr.conf <<'EOF'
net.core.default_qdisc=fq
net.ipv4.tcp_congestion_control=bbr
EOF
  sysctl -p /etc/sysctl.d/99-vpnxray-bbr.conf >/dev/null 2>&1 || true
fi

unit=/etc/systemd/system/vpnxray.service
if ! cmp -s vpnxray.service "$unit"; then
  install -m 0644 vpnxray.service "$unit.next"
  mv -fT "$unit.next" "$unit"
fi
systemctl daemon-reload
systemctl enable vpnxray.service >&2
systemctl restart vpnxray.service

python3 - <<'PY'
import socket, time
for attempt in range(30):
    try:
        with socket.create_connection(('127.0.0.1', 443), timeout=2):
            break
    except ConnectionRefusedError:
        if attempt == 29:
            raise
        time.sleep(0.2)
PY

systemctl is-active --quiet vpnxray.service
mv "$conf/profile.next" "$conf/client.vless"
sync -f "$conf" /usr/local/lib/vpnxray /etc/systemd/system
cat "$conf/client.vless"
