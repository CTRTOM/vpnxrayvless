#!/usr/bin/env bash
# VPNX server: Xray VLESS + REALITY + XTLS-Vision for Debian 12 (amd64/arm64),
# with an XHTTP fallback on the same TCP port and Hysteria2 (Salamander) on UDP.
#
#   install.sh install [--host IP] [--sni DOMAIN|auto|new] [--port 443] [--name NAME]
#     auto: keep the saved camouflage site or choose one; new: choose again
#   install.sh add NAME          add a user and print the link
#   install.sh remove NAME|UUID  remove a user
#   install.sh list              print all links
#   install.sh status            service status
#   install.sh check             health check ("VPNX-CHECK ok|warn|fail <text>" lines)
#   install.sh uninstall         remove everything
#
# Machine-readable lines: "VPNX-LINK <name> <vless://...>", "VPNX-OK", "VPNX-ERROR <msg>".
set -Eeuo pipefail
export LC_ALL=C DEBIAN_FRONTEND=noninteractive

XRAY_VERSION="${XRAY_VERSION:-26.3.27}"
APP=/opt/vpnx
ETC=/etc/vpnx
STATE=$ETC/state.env
CLIENTS=$ETC/clients
CONFIG=$ETC/config.json
UNIT=/etc/systemd/system/vpnx.service

# Sites with TLS 1.3, HTTP/2 and X25519 that are not behind Cloudflare.
# The fastest one from the VPS is used as REALITY camouflage target.
SNI_CANDIDATES=(
  www.microsoft.com www.samsung.com www.nvidia.com www.amd.com www.intel.com
  www.cisco.com www.oracle.com www.logitech.com www.asus.com www.dell.com
  www.lenovo.com www.hp.com www.mozilla.org addons.mozilla.org www.apple.com
  swdist.apple.com dl.google.com www.google.com www.yahoo.com www.ebay.com
)

# Messages go to stderr so that $(...) captures only real values.
log()  { echo "[vpnx] $*" >&2; }
die()  { echo "VPNX-ERROR $*" >&2; exit 1; }
trap 'echo "VPNX-ERROR line $LINENO: command failed: $BASH_COMMAND" >&2' ERR

need_root() { [[ $(id -u) -eq 0 ]] || die "run as root (or via sudo)"; }

urlenc() {
  local s=$1 out='' c i
  for ((i = 0; i < ${#s}; i++)); do
    c=${s:i:1}
    case $c in [a-zA-Z0-9._~-]) out+=$c ;; *) out+=$(printf '%%%02X' "'$c") ;; esac
  done
  printf '%s' "$out"
}

check_os() {
  [[ -r /etc/os-release ]] || die "unknown OS"
  . /etc/os-release
  if [[ ${ID:-} != debian || ${VERSION_ID:-} != 12 ]]; then
    log "warning: designed for Debian 12, detected ${PRETTY_NAME:-unknown}; continuing"
  fi
  command -v systemctl >/dev/null || die "systemd is required"
}

install_packages() {
  log "installing packages"
  local pkgs=(curl unzip openssl ca-certificates iproute2)
  local missing=()
  for p in "${pkgs[@]}"; do dpkg -s "$p" >/dev/null 2>&1 || missing+=("$p"); done
  if ((${#missing[@]})); then
    apt-get update -qq || apt-get update -qq
    apt-get install -y -qq --no-install-recommends "${missing[@]}" >/dev/null
  fi
}

install_xray() {
  local arch
  case $(uname -m) in
    x86_64 | amd64) arch=64 ;;
    aarch64 | arm64) arch=arm64-v8a ;;
    *) die "unsupported CPU $(uname -m)" ;;
  esac
  if [[ -x $APP/xray ]] && [[ $($APP/xray version 2>/dev/null | head -1) == "Xray $XRAY_VERSION "* ]]; then
    log "xray $XRAY_VERSION already installed"
    return
  fi
  log "downloading Xray $XRAY_VERSION"
  local tmp url
  tmp=$(mktemp -d)
  url="https://github.com/XTLS/Xray-core/releases/download/v$XRAY_VERSION/Xray-linux-$arch.zip"
  curl -fsSL --retry 4 --retry-delay 3 -o "$tmp/x.zip" "$url" || die "cannot download $url"
  curl -fsSL --retry 4 --retry-delay 3 -o "$tmp/x.dgst" "$url.dgst" || die "cannot download checksum"
  local want got
  want=$(awk -F'= ' '/^SHA2-256=/{print $2}' "$tmp/x.dgst")
  got=$(sha256sum "$tmp/x.zip" | cut -d' ' -f1)
  [[ -n $want && $want == "$got" ]] || die "Xray archive checksum mismatch"
  mkdir -p "$APP"
  unzip -qo "$tmp/x.zip" xray geoip.dat geosite.dat -d "$tmp/u"
  install -m 0755 "$tmp/u/xray" "$APP/xray.new"
  install -m 0644 "$tmp/u/geoip.dat" "$tmp/u/geosite.dat" "$APP/"
  mv -f "$APP/xray.new" "$APP/xray"
  rm -rf "$tmp"
}

public_ip() {
  local ip=
  ip=$(curl -4 -fsS --max-time 8 https://api.ipify.org 2>/dev/null || true)
  [[ $ip =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || ip=$(curl -4 -fsS --max-time 8 https://ifconfig.me 2>/dev/null || true)
  [[ $ip =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || ip=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<NF;i++) if($i=="src") print $(i+1)}')
  printf '%s' "$ip"
}

# Prints "<ms> <domain>" when the site is usable as REALITY target.
# With a second argument the certificate must also be valid for the domain.
probe_sni() {
  local d=$1 t0 t1 out
  t0=$(date +%s%N)
  out=$(timeout 6 openssl s_client -connect "$d:443" -servername "$d" -verify_hostname "$d" -tls1_3 -alpn h2 -groups X25519 </dev/null 2>&1) || return 0
  t1=$(date +%s%N)
  grep -q 'TLSv1.3' <<<"$out" || return 0
  grep -q 'ALPN protocol: h2' <<<"$out" || return 0
  [[ -z ${2:-} ]] || grep -q 'Verify return code: 0 ' <<<"$out" || return 0
  echo "$(((t1 - t0) / 1000000)) $d"
}

# Domains from the TLS certificates of servers next to this VPS (same /24).
neighbour_domains() {
  local ip=$1 base
  [[ $ip =~ ^([0-9]+\.[0-9]+\.[0-9]+)\.([0-9]+)$ ]] || return 0
  base=${BASH_REMATCH[1]}
  # shellcheck disable=SC2016
  seq 1 254 | grep -vx "${BASH_REMATCH[2]}" |
    xargs -P 64 -I{} bash -c 'timeout 4 openssl s_client -connect "$0:443" -tls1_3 -alpn h2 </dev/null 2>/dev/null |
      openssl x509 -noout -ext subjectAltName 2>/dev/null' "$base.{}" |
    grep -oE 'DNS:[A-Za-z0-9.-]+' | cut -d: -f2 | grep -v '^[*.]' | grep -E '\.[A-Za-z]{2,}$' |
    good_camouflage | sort -u | head -60 || true
}

# Drops names that make poor camouflage: dynamic DNS and tunnel services
# (home servers that may vanish), internal names, and deep/odd subdomains.
# Only "domain.tld" and "www.domain.tld" (incl. two-part TLDs like co.uk) stay.
good_camouflage() {
  grep -viE '(^|\.)(duckdns\.org|ddns\.net|no-ip\.[a-z.]+|noip\.[a-z]+|dynu\.[a-z]+|afraid\.org|freedns\.[a-z.]+|dyndns\.[a-z]+|nip\.io|sslip\.io|hopto\.org|zapto\.org|servehttp\.com|myftp\.[a-z]+|ngrok[a-z.-]*|trycloudflare\.com|keenetic\.[a-z]+|mykeenetic\.[a-z]+|synology\.me|myds\.me|router\.[a-z]+|local|lan|internal|localhost|home\.arpa)$' |
    grep -viE '(^|\.)(mail|smtp|imap|pop|mx|ns[0-9]*|cpanel|webmail|panel|vps|server|srv|host|node|static|dyn|ip|test|dev|stage|staging|vpn)[0-9-]*\.' |
    grep -vE '[0-9]{3,}' |
    awk -F. '{ n = NF; if ($1 == "www") n--; if (n == 2 || (n == 3 && length($(NF-1)) <= 3)) print }'
}

# Prints "<ms> <domain>" for neighbour domains that resolve into our /24 and are
# valid REALITY targets: the camouflage then matches the server's own network.
probe_neighbour() {
  local d=$1 base=$2 addrs
  addrs=$(getent ahostsv4 "$d" 2>/dev/null | awk '{print $1}' | sort -u) || return 0
  grep -q "^${base//./\\.}\." <<<"$addrs" || return 0
  probe_sni "$d" verify
}

pick_sni() {
  local results='' d base=''
  if [[ ${HOST:-} =~ ^([0-9]+\.[0-9]+\.[0-9]+)\.[0-9]+$ ]]; then
    base=${BASH_REMATCH[1]}
    log "looking for camouflage sites next to this server ($base.0/24)"
    local doms
    doms=$(neighbour_domains "$HOST")
    if [[ -n $doms ]]; then
      results=$(for d in $doms; do probe_neighbour "$d" "$base" & done; wait)
    fi
  fi
  if [[ -n $results ]]; then
    log "found $(wc -l <<<"$results") site(s) in the same network"
  else
    log "testing well-known camouflage sites"
    results=$(for d in "${SNI_CANDIDATES[@]}"; do probe_sni "$d" & done; wait)
  fi
  [[ -n $results ]] || die "no camouflage site reachable over TLS 1.3 from this VPS"
  sort -n <<<"$results" | head -1 | cut -d' ' -f2
}

port_busy() {
  ss -Hltn "sport = :$1" | grep -q . && ! ss -Hltnp "sport = :$1" | grep -q '"xray"'
}

# shellcheck disable=SC1090
load_state() { [[ -r $STATE ]] && . "$STATE"; return 0; }

save_state() {
  umask 077
  cat >"$STATE.tmp" <<EOF
HOST='$HOST'
PORT='$PORT'
SNI='$SNI'
PRIVATE_KEY='$PRIVATE_KEY'
PUBLIC_KEY='$PUBLIC_KEY'
SHORT_IDS='$SHORT_IDS'
XPATH='${XPATH:-}'
HY_OBFS='${HY_OBFS:-}'
HY_PIN='${HY_PIN:-}'
EOF
  mv -f "$STATE.tmp" "$STATE"
}

gen_keys() {
  local out
  out=$("$APP/xray" x25519)
  PRIVATE_KEY=$(awk -F': *' 'tolower($1) ~ /private/ {print $2; exit}' <<<"$out")
  PUBLIC_KEY=$(awk -F': *' 'tolower($1) ~ /public|password/ {print $2; exit}' <<<"$out")
  [[ -n $PRIVATE_KEY && -n $PUBLIC_KEY ]] || die "cannot generate x25519 keys: $out"
  SHORT_IDS="$(openssl rand -hex 8),$(openssl rand -hex 4),$(openssl rand -hex 6)"
}

valid_name() { [[ $1 =~ ^[A-Za-z0-9._-]{1,32}$ ]] || die "user name must be 1-32 chars of A-Z a-z 0-9 . _ -"; }

add_client() {
  local name=$1 id
  valid_name "$name"
  touch "$CLIENTS"
  if awk -v n="$name" '$2 == n {f=1} END {exit !f}' "$CLIENTS"; then
    log "user $name already exists"
    return
  fi
  id=$("$APP/xray" uuid)
  echo "$id $name" >>"$CLIENTS"
}

# Hysteria2 needs a TLS certificate: a self-signed one, pinned by the clients.
ensure_hysteria() {
  local crt=$ETC/hy2.crt key=$ETC/hy2.key changed=0
  if [[ ! -s $crt || ! -s $key ]]; then
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 3650 \
      -keyout "$key" -out "$crt" -subj "/CN=$SNI" -addext "subjectAltName=DNS:$SNI" >/dev/null 2>&1 ||
      die "cannot create the Hysteria2 certificate"
    changed=1
  fi
  chgrp vpnx "$crt" "$key"
  chmod 0640 "$crt" "$key"
  local pin
  pin=$(openssl x509 -in "$crt" -outform der | sha256sum | cut -d' ' -f1)
  [[ $pin == "${HY_PIN:-}" ]] || { HY_PIN=$pin; changed=1; }
  [[ ${HY_OBFS:-} =~ ^[a-f0-9]{32}$ ]] || { HY_OBFS=$(openssl rand -hex 16); changed=1; }
  ((changed == 0)) || save_state
}

write_config() {
  local clients='' xclients='' hclients='' first=1 id name sid sids='' tmp=${CONFIG%.json}.new.json
  # secret path of the XHTTP transport (older installs get one here)
  if [[ ! ${XPATH:-} =~ ^/[a-f0-9]+$ ]]; then
    XPATH=/$(openssl rand -hex 6)
    save_state
  fi
  ensure_hysteria
  while read -r id name; do
    [[ -n $id ]] || continue
    ((first)) || { clients+=","; xclients+=","; hclients+=","; }
    first=0
    clients+=$(printf '\n          {"id": "%s", "email": "%s", "flow": "xtls-rprx-vision"}' "$id" "$name")
    xclients+=$(printf '\n          {"id": "%s", "email": "%s"}' "$id" "$name")
    hclients+=$(printf '\n          {"auth": "%s", "email": "%s"}' "$id" "$name")
  done <"$CLIENTS"
  first=1
  IFS=, read -ra sid <<<"$SHORT_IDS"
  for id in "${sid[@]}"; do
    ((first)) || sids+=", "
    first=0
    sids+="\"$id\""
  done
  umask 027
  cat >"$tmp" <<EOF
{
  "log": {"loglevel": "warning", "access": "none"},
  "inbounds": [
    {
      "tag": "vless-reality",
      "listen": "0.0.0.0",
      "port": $PORT,
      "protocol": "vless",
      "settings": {
        "clients": [$clients
        ],
        "decryption": "none",
        "fallbacks": [{"dest": "@vpnx-xhttp", "xver": 0}]
      },
      "streamSettings": {
        "network": "tcp",
        "security": "reality",
        "realitySettings": {
          "show": false,
          "target": "$SNI:443",
          "xver": 0,
          "serverNames": ["$SNI"],
          "privateKey": "$PRIVATE_KEY",
          "shortIds": [$sids],
          "limitFallbackUpload": {"afterBytes": 4194304, "bytesPerSec": 262144, "burstBytesPerSec": 1048576},
          "limitFallbackDownload": {"afterBytes": 4194304, "bytesPerSec": 262144, "burstBytesPerSec": 1048576}
        },
        "sockopt": {"tcpFastOpen": true, "tcpKeepAliveIdle": 300}
      },
      "sniffing": {"enabled": true, "destOverride": ["http", "tls", "quic"], "routeOnly": true}
    },
    {
      "tag": "vless-xhttp",
      "listen": "@vpnx-xhttp",
      "protocol": "vless",
      "settings": {
        "clients": [$xclients
        ],
        "decryption": "none"
      },
      "streamSettings": {"network": "xhttp", "xhttpSettings": {"path": "$XPATH"}},
      "sniffing": {"enabled": true, "destOverride": ["http", "tls", "quic"], "routeOnly": true}
    },
    {
      "tag": "hysteria",
      "listen": "0.0.0.0",
      "port": $PORT,
      "protocol": "hysteria",
      "settings": {
        "version": 2,
        "clients": [$hclients
        ]
      },
      "streamSettings": {
        "network": "hysteria",
        "security": "tls",
        "tlsSettings": {
          "alpn": ["h3"],
          "certificates": [{"certificateFile": "$ETC/hy2.crt", "keyFile": "$ETC/hy2.key"}]
        },
        "hysteriaSettings": {"version": 2},
        "finalmask": {"udp": [{"type": "salamander", "settings": {"password": "$HY_OBFS"}}]}
      },
      "sniffing": {"enabled": true, "destOverride": ["http", "tls", "quic"], "routeOnly": true}
    }
  ],
  "outbounds": [
    {"tag": "direct", "protocol": "freedom", "settings": {"domainStrategy": "UseIPv4v6"}},
    {"tag": "block", "protocol": "blackhole"}
  ],
  "reverse": {
    "portals": [
      {"tag": "pc-portal", "domain": "pc.vpnx.internal"}
    ]
  },
  "dns": {"servers": ["https+local://1.1.1.1/dns-query", "https+local://8.8.8.8/dns-query", "localhost"], "queryStrategy": "UseIP"},
  "routing": {
    "domainStrategy": "IPIfNonMatch",
    "rules": [
      {"type": "field", "domain": ["full:pc.vpnx.internal", "domain:pc.vpnx"], "outboundTag": "pc-portal"},
      {"type": "field", "ip": ["10.99.0.1/32"], "outboundTag": "pc-portal"},
      {"type": "field", "ip": ["geoip:private"], "outboundTag": "block"},
      {"type": "field", "protocol": ["bittorrent"], "outboundTag": "block"},
      {"type": "field", "port": "25,465,587", "outboundTag": "block"}
    ]
  },
  "policy": {"levels": {"0": {"handshake": 4, "connIdle": 300, "uplinkOnly": 2, "downlinkOnly": 5}}}
}
EOF
  chgrp vpnx "$tmp"
  chmod 0640 "$tmp"
  XRAY_LOCATION_ASSET=$APP "$APP/xray" run -test -config "$tmp" >/dev/null 2>&1 ||
    die "xray rejected config: $(XRAY_LOCATION_ASSET=$APP "$APP/xray" run -test -config "$tmp" 2>&1 | tail -3 | tr '\n' ' ')"
  mv -f "$tmp" "$CONFIG"
}

write_unit() {
  id vpnx >/dev/null 2>&1 || useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin vpnx
  cat >"$UNIT.tmp" <<EOF
[Unit]
Description=VPNX (Xray VLESS REALITY)
After=network-online.target
Wants=network-online.target

[Service]
User=vpnx
Group=vpnx
Environment=XRAY_LOCATION_ASSET=$APP
ExecStart=$APP/xray run -config $CONFIG
Restart=on-failure
RestartSec=3
RestartPreventExitStatus=23
LimitNOFILE=1048576
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadOnlyPaths=$ETC $APP

[Install]
WantedBy=multi-user.target
EOF
  mv -f "$UNIT.tmp" "$UNIT"
  systemctl daemon-reload
}

tune_network() {
  cat >/etc/sysctl.d/90-vpnx.conf <<'EOF'
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
net.ipv4.tcp_fastopen = 3
net.ipv4.tcp_slow_start_after_idle = 0
net.ipv4.tcp_mtu_probing = 1
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
net.ipv4.tcp_rmem = 4096 131072 16777216
net.ipv4.tcp_wmem = 4096 65536 16777216
EOF
  modprobe tcp_bbr 2>/dev/null || true
  sysctl -q -p /etc/sysctl.d/90-vpnx.conf 2>/dev/null || log "warning: some sysctl settings were not applied"
}

open_firewall() {
  if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q 'Status: active'; then
    ufw allow "$PORT/tcp" >/dev/null && ufw allow "$PORT/udp" >/dev/null && log "ufw: opened $PORT/tcp and $PORT/udp"
  fi
  if command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
    firewall-cmd -q --permanent --add-port="$PORT/tcp" && firewall-cmd -q --permanent --add-port="$PORT/udp" &&
      firewall-cmd -q --reload && log "firewalld: opened $PORT/tcp and $PORT/udp"
  fi
}

restart_service() {
  systemctl enable --now vpnx >/dev/null 2>&1 || true
  systemctl restart vpnx
  local i
  for i in $(seq 1 20); do
    if ss -Hltn "sport = :$PORT" | grep -q .; then
      systemctl is-active -q vpnx && return 0
    fi
    sleep 0.5
  done
  journalctl -u vpnx -n 20 --no-pager || true
  die "service did not start"
}

print_links() {
  local id name i=0 sid sids
  IFS=, read -ra sids <<<"$SHORT_IDS"
  while read -r id name; do
    [[ -n $id ]] || continue
    sid=${sids[i % ${#sids[@]}]}
    i=$((i + 1))
    echo "VPNX-LINK $name vless://$id@$HOST:$PORT?encryption=none&flow=xtls-rprx-vision&security=reality&sni=$SNI&fp=firefox&pbk=$PUBLIC_KEY&sid=$sid&spx=$(urlenc "/")&type=tcp&headerType=none&xpath=$(urlenc "$XPATH")&hy2=$PORT&hyobfs=$HY_OBFS&hypin=$HY_PIN#$(urlenc "VPNX $name")"
  done <"$CLIENTS"
}

cmd_install() {
  local host='' sni=auto port=443 name=default
  while (($#)); do
    case $1 in
      --host) host=$2; shift 2 ;;
      --sni) sni=$2; shift 2 ;;
      --port) port=$2; shift 2 ;;
      --name) name=$2; shift 2 ;;
      *) die "unknown option $1" ;;
    esac
  done
  [[ $port =~ ^[0-9]+$ && $port -ge 1 && $port -le 65535 ]] || die "bad port $port"
  valid_name "$name"
  check_os
  install_packages
  mkdir -p "$ETC"
  chmod 0750 "$ETC"
  load_state
  install_xray
  id vpnx >/dev/null 2>&1 || useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin vpnx
  chgrp vpnx "$ETC"

  if [[ -z ${PORT:-} || $port != 443 ]]; then PORT=$port; fi
  if port_busy "$PORT"; then
    die "TCP port $PORT is used by another program: $(ss -Hltnp "sport = :$PORT" | head -1)"
  fi
  if [[ -n $host ]]; then
    [[ $host =~ ^[A-Za-z0-9.:-]+$ ]] || die "bad host $host"
    HOST=$host
  fi
  [[ -n ${HOST:-} ]] || HOST=$(public_ip)
  [[ -n ${HOST:-} ]] || die "cannot detect public IP, pass --host"
  if [[ $HOST == *:* && $HOST != \[* ]]; then HOST="[$HOST]"; fi
  # drop a broken value left by an earlier failed run
  [[ ${SNI:-} =~ ^[A-Za-z0-9.-]+$ ]] || SNI=''
  if [[ $sni == new ]]; then
    SNI=$(pick_sni)
    [[ $SNI =~ ^[A-Za-z0-9.-]+$ ]] || die "cannot choose a camouflage site, pass --sni"
  elif [[ $sni == auto ]]; then
    [[ -n $SNI ]] || SNI=$(pick_sni)
    [[ $SNI =~ ^[A-Za-z0-9.-]+$ ]] || die "cannot choose a camouflage site, pass --sni"
  else
    [[ $sni =~ ^[A-Za-z0-9.-]+$ ]] || die "bad SNI $sni"
    [[ -n $(probe_sni "$sni") ]] || log "warning: $sni does not look like a TLS 1.3 + h2 + X25519 site"
    SNI=$sni
  fi
  log "camouflage site: $SNI"
  [[ -n ${PRIVATE_KEY:-} ]] || gen_keys
  save_state
  [[ -s $CLIENTS ]] || add_client "$name"
  write_config
  write_unit
  tune_network
  open_firewall
  restart_service
  log "VLESS + REALITY + Vision (and XHTTP fallback) on TCP $PORT, Hysteria2 on UDP $PORT"
  print_links
  echo "VPNX-OK"
}

require_installed() { [[ -r $STATE && -x $APP/xray ]] || die "VPNX is not installed on this server"; load_state; }

cmd_add() {
  require_installed
  local name=${1:-}
  [[ -n $name ]] || die "usage: add NAME"
  add_client "$name"
  write_config
  restart_service
  print_links | awk -v n="$name" '$2 == n'
  echo "VPNX-OK"
}

cmd_remove() {
  require_installed
  local who=${1:-}
  [[ -n $who ]] || die "usage: remove NAME|UUID"
  awk -v w="$who" '$1 == w || $2 == w {f=1} END {exit !f}' "$CLIENTS" || die "no such user: $who"
  awk -v w="$who" '!($1 == w || $2 == w)' "$CLIENTS" >"$CLIENTS.tmp"
  [[ -s $CLIENTS.tmp ]] || { rm -f "$CLIENTS.tmp"; die "cannot remove the last user"; }
  mv -f "$CLIENTS.tmp" "$CLIENTS"
  write_config
  restart_service
  echo "VPNX-OK"
}

cmd_list() {
  require_installed
  print_links
  echo "VPNX-OK"
}

cmd_status() {
  require_installed
  systemctl --no-pager status vpnx | head -5 || true
  echo "VPNX-OK"
}

ck() { echo "VPNX-CHECK $1 $2"; }

cmd_check() {
  require_installed
  if systemctl is-active -q vpnx; then ck ok "служба VPN работает"; else ck fail "служба VPN остановлена: systemctl status vpnx"; fi
  if ss -Hltn "sport = :$PORT" | grep -q .; then ck ok "TCP $PORT (REALITY, XHTTP) принимает подключения"; else ck fail "TCP $PORT не слушается"; fi
  if grep -q '"protocol": "hysteria"' "$CONFIG"; then
    if ss -Hlun "sport = :$PORT" | grep -q .; then ck ok "UDP $PORT (Hysteria2) принимает подключения"; else ck fail "UDP $PORT не слушается"; fi
  else
    ck warn "Hysteria2 не настроен — нажмите «Установить», чтобы обновить сервер"
  fi
  if grep -q '"pc-portal"' "$CONFIG"; then
    ck ok "Xray Reverse (удалённый доступ к ПК) включён"
  else
    ck warn "Xray Reverse не настроен — нажмите «Установить», чтобы обновить сервер"
  fi
  local r
  r=$(probe_sni "$SNI")
  if [[ -n $r ]]; then ck ok "сайт маскировки $SNI доступен (${r%% *} мс)"; else ck fail "сайт маскировки $SNI недоступен — переустановите с SNI new"; fi
  if curl -4 -fsS -o /dev/null --max-time 8 https://www.gstatic.com/generate_204; then ck ok "сервер выходит в интернет"; else ck fail "сервер не может открыть www.gstatic.com"; fi
  local v
  v=$($APP/xray version 2>/dev/null | head -1 | awk '{print $2}')
  ck ok "Xray $v"
  if [[ $(timedatectl show -p NTPSynchronized --value 2>/dev/null) == yes ]]; then ck ok "часы синхронизированы"
  else ck warn "часы не синхронизированы (REALITY чувствителен ко времени): timedatectl set-ntp true"; fi
  if [[ $(sysctl -n net.ipv4.tcp_congestion_control 2>/dev/null) == bbr ]]; then ck ok "BBR включён"; else ck warn "BBR выключен"; fi
  local disk mem
  disk=$(df -Pm / | awk 'NR==2 {print $4}')
  if ((disk > 500)); then ck ok "свободно на диске: ${disk} МБ"; else ck warn "мало места на диске: ${disk} МБ"; fi
  mem=$(awk '/MemAvailable/ {print int($2/1024)}' /proc/meminfo)
  if ((mem > 100)); then ck ok "свободно памяти: ${mem} МБ"; else ck warn "мало свободной памяти: ${mem} МБ"; fi
  ck ok "пользователей: $(grep -c . "$CLIENTS"), нагрузка: $(cut -d' ' -f1-3 /proc/loadavg), $(uptime -p 2>/dev/null || true)"
  echo "VPNX-OK"
}

cmd_uninstall() {
  systemctl disable --now vpnx >/dev/null 2>&1 || true
  rm -f "$UNIT" /etc/sysctl.d/90-vpnx.conf
  systemctl daemon-reload
  rm -rf "$APP" "$ETC"
  userdel vpnx >/dev/null 2>&1 || true
  log "VPNX removed"
  echo "VPNX-OK"
}

main() {
  need_root
  local c=${1:-install}
  shift || true
  case $c in
    install) cmd_install "$@" ;;
    add) cmd_add "$@" ;;
    remove) cmd_remove "$@" ;;
    list) cmd_list ;;
    status) cmd_status ;;
    check) cmd_check ;;
    uninstall) cmd_uninstall ;;
    *) die "unknown command $c" ;;
  esac
}

[[ -n ${VPNX_SOURCE_ONLY:-} ]] || main "$@"
