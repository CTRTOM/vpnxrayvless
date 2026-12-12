"""Generate this service's VLESS REALITY server config and matching client profiles."""
import argparse
import ipaddress
import json
from pathlib import Path
import re
import sys
import uuid

DEFAULT_SNI = "www.samsung.com"
SNI_RE = re.compile(r"^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$")
PRIVATE_CIDRS = [
    "127.0.0.0/8",
    "10.0.0.0/8",
    "172.16.0.0/12",
    "192.168.0.0/16",
    "169.254.0.0/16",
    "100.64.0.0/10",
    "::1/128",
    "fc00::/7",
    "fe80::/10",
]


def load_clients(directory: Path) -> list[dict]:
    clients_file = directory / "clients.json"
    if clients_file.exists():
        data = json.loads(clients_file.read_text())
        if isinstance(data, list) and data:
            return [{"name": str(c["name"]), "id": str(uuid.UUID(c["id"]))} for c in data]
    # Seamless migration from v0.2.0 single client-id file.
    legacy = directory / "client-id"
    if legacy.exists():
        uid = str(uuid.UUID(legacy.read_text().strip()))
    else:
        uid = str(uuid.uuid4())
    clients = [{"name": "default", "id": uid}]
    clients_file.write_text(json.dumps(clients, indent=2) + "\n")
    return clients


def save_clients(directory: Path, clients: list[dict]) -> None:
    (directory / "clients.json").write_text(json.dumps(clients, indent=2) + "\n")


def validate_sni(sni: str) -> str:
    sni = sni.strip().lower().rstrip(".")
    if not sni:
        return DEFAULT_SNI
    if len(sni) > 253 or not SNI_RE.fullmatch(sni):
        raise ValueError(f"Invalid REALITY SNI: {sni}")
    return sni


def format_uri(user_id: str, address: ipaddress.IPv4Address, sni: str, public_key: str, short_id: str) -> str:
    return (
        f"vless://{user_id}@{address}:443"
        f"?encryption=none&flow=xtls-rprx-vision&security=reality"
        f"&sni={sni}&fp=chrome&pbk={public_key}&sid={short_id}&type=tcp"
    )


def generate(directory: Path, address, sni: str = DEFAULT_SNI, user_name: str = "default"):
    address = ipaddress.IPv4Address(address)
    sni = validate_sni(sni)
    clients = load_clients(directory)
    private_key = (directory / "reality.key").read_text().strip()
    public_key = (directory / "reality.pub").read_text().strip()
    short_id = (directory / "reality.sid").read_text().strip()
    if not private_key or not public_key or not short_id:
        raise ValueError("Missing REALITY key material in " + str(directory))

    config = {
        "log": {"loglevel": "warning"},
        "inbounds": [{
            "listen": "0.0.0.0",
            "port": 443,
            "protocol": "vless",
            "settings": {
                "decryption": "none",
                "clients": [{"id": c["id"], "flow": "xtls-rprx-vision"} for c in clients],
            },
            "streamSettings": {
                "network": "raw",
                "security": "reality",
                "realitySettings": {
                    "show": False,
                    "target": f"{sni}:443",
                    "xver": 0,
                    "serverNames": [sni],
                    "privateKey": private_key,
                    "shortIds": [short_id],
                },
            },
        }],
        "outbounds": [
            {"tag": "direct", "protocol": "freedom"},
            {"tag": "block", "protocol": "blackhole"},
        ],
        "routing": {
            "domainStrategy": "AsIs",
            "rules": [
                {"type": "field", "ip": PRIVATE_CIDRS, "outboundTag": "block"},
            ],
        },
    }
    (directory / "config.next.json").write_text(json.dumps(config, indent=2) + "\n")
    (directory / "reality.sni").write_text(sni + "\n")
    target = next((c for c in clients if c["name"] == user_name), clients[0])
    uri = format_uri(target["id"], address, sni, public_key, short_id)
    (directory / "profile.next").write_text(uri + "\n")
    return uri


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("address", nargs="?", default="")
    parser.add_argument("sni", nargs="?", default="")
    parser.add_argument("--add-user", dest="add_user", help="add a named client UUID and print its profile URI")
    parser.add_argument("--revoke-user", dest="revoke_user", help="remove a named client UUID")
    parser.add_argument("--list-users", action="store_true", help="list configured clients")
    args = parser.parse_args()
    directory = args.directory.resolve()

    if args.list_users:
        for c in load_clients(directory):
            print(f"{c['name']}\t{c['id']}")
        return

    sni = args.sni or ((directory / "reality.sni").read_text().strip() if (directory / "reality.sni").exists() else DEFAULT_SNI)

    if args.add_user:
        name = args.add_user.strip()
        if not re.fullmatch(r"[a-zA-Z0-9_.-]{1,32}", name):
            parser.error("Invalid user name")
        clients = load_clients(directory)
        if any(c["name"] == name for c in clients):
            parser.error(f"User already exists: {name}")
        clients.append({"name": name, "id": str(uuid.uuid4())})
        save_clients(directory, clients)
        uri = generate(directory, args.address, sni, user_name=name)
        print(uri)
        return

    if args.revoke_user:
        name = args.revoke_user.strip()
        clients = load_clients(directory)
        updated = [c for c in clients if c["name"] != name]
        if len(updated) == len(clients):
            parser.error(f"User not found: {name}")
        if not updated:
            parser.error("Cannot revoke the last remaining user")
        save_clients(directory, updated)
        generate(directory, args.address, sni)
        print(f"Revoked {name}. Reload vpnxray.service to apply.")
        return

    if not args.address:
        parser.error("address is required")
    generate(directory, args.address, sni)


if __name__ == "__main__":
    main()
