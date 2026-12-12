"""Provision a Debian/Ubuntu VPS over OpenSSH and save its private client profile."""
import argparse
import io
import ipaddress
import os
from pathlib import Path
import re
import subprocess
import tarfile

REALITY_URI = re.compile(
    rb"vless://[a-f0-9-]{36}@[0-9.]+:443\?encryption=none&flow=xtls-rprx-vision&security=reality"
    rb"&sni=[a-zA-Z0-9.-]+&fp=[a-z0-9_-]+&pbk=[A-Za-z0-9_-]{43,44}&sid=[a-fA-F0-9]{1,16}&type=tcp"
)
LEGACY_TLS_URI = re.compile(
    rb"vless://[a-f0-9-]{36}@[0-9.]+:443\?encryption=none&security=tls&type=tcp&pcs=[a-f0-9]{64}"
)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ssh_target", help="root@host or a root SSH config alias")
    parser.add_argument("public_ipv4", type=ipaddress.IPv4Address)
    parser.add_argument("profile", type=Path, help="new local .vless file")
    parser.add_argument("--sni", default="", help="optional REALITY cover SNI (default: www.samsung.com)")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.@-]*", args.ssh_target):
        parser.error("Invalid SSH target")
    if args.sni and not re.fullmatch(r"[a-zA-Z0-9.-]+", args.sni):
        parser.error("Invalid SNI hostname")
    archive = io.BytesIO()
    with tarfile.open(fileobj=archive, mode="w:gz") as tar:
        for name in ("configure.py", "install.sh", "vpnxray.service"):
            tar.add(Path(__file__).resolve().parent / "server" / name, arcname=name)
    extra = f" {args.sni}" if args.sni else ""
    remote = (
        'set -eu; d=$(mktemp -d); trap \'rm -rf -- "$d"\' EXIT; '
        f'cd "$d"; tar xzf -; bash install.sh {args.public_ipv4}{extra}'
    )
    fd = os.open(args.profile, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    try:
        with os.fdopen(fd, "wb") as profile:
            result = subprocess.run(
                ["ssh", "-T", args.ssh_target, remote],
                input=archive.getvalue(),
                stdout=subprocess.PIPE,
                check=True,
            )
            data = result.stdout.strip()
            if not (REALITY_URI.fullmatch(data) or LEGACY_TLS_URI.fullmatch(data)):
                raise ValueError("Unexpected SSH response")
            profile.write(data + b"\n")
    except BaseException:
        args.profile.unlink(missing_ok=True)
        raise
    print(f"Profile saved to {args.profile}")


if __name__ == "__main__":
    main()
