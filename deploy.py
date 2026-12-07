"""Provision a Debian VPS over OpenSSH and save its private client profile."""
import argparse
import io
import ipaddress
import os
from pathlib import Path
import re
import subprocess
import tarfile

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ssh_target", help="root@host or a root SSH config alias")
    parser.add_argument("public_ipv4", type=ipaddress.IPv4Address)
    parser.add_argument("profile", type=Path, help="new local .vless file")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.@-]*", args.ssh_target):
        parser.error("Invalid SSH target")
    archive = io.BytesIO()
    with tarfile.open(fileobj=archive, mode="w:gz") as tar:
        for name in ("configure.py", "install.sh", "vpnxray.service"):
            tar.add(Path(__file__).resolve().parent / "server" / name, arcname=name)
    remote = ('set -eu; d=$(mktemp -d); trap \'rm -rf -- "$d"\' EXIT; '
              f'cd "$d"; tar xzf -; bash install.sh {args.public_ipv4}')
    fd = os.open(args.profile, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    try:
        with os.fdopen(fd, "wb") as profile:
            result = subprocess.run(["ssh", "-T", args.ssh_target, remote],
                                    input=archive.getvalue(), stdout=subprocess.PIPE, check=True)
            data = result.stdout.strip()
            if not re.fullmatch(rb"vless://[a-f0-9-]{36}@[0-9.]+:443\?encryption=none&security=tls&type=tcp&pcs=[a-f0-9]{64}", data):
                raise ValueError("Unexpected SSH response")
            profile.write(data + b"\n")
    except BaseException:
        args.profile.unlink(missing_ok=True)
        raise
    print(f"Profile saved to {args.profile}")

if __name__ == "__main__":
    main()
