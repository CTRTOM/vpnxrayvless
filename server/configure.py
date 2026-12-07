"""Generate this service's server config and matching private profile."""
import hashlib
import ipaddress
import json
from pathlib import Path
import ssl
import sys
import uuid

def generate(directory, address):
    address = ipaddress.IPv4Address(address)
    identity = directory / "client-id"
    if not identity.exists():
        identity.write_text(str(uuid.uuid4()))
    user = str(uuid.UUID(identity.read_text().strip()))
    cert = directory / "server.crt"
    fingerprint = hashlib.sha256(ssl.PEM_cert_to_DER_cert(cert.read_text())).hexdigest()
    config = {
        "log": {"loglevel": "warning"},
        "inbounds": [{"listen": "0.0.0.0", "port": 443, "protocol": "vless",
                      "settings": {"decryption": "none", "clients": [{"id": user}]},
                      "streamSettings": {"network": "raw", "security": "tls",
                                         "tlsSettings": {"minVersion": "1.3", "certificates": [
                                             {"certificateFile": str(cert), "keyFile": str(directory / "server.key")} ]}}}],
        "outbounds": [{"protocol": "freedom"}]
    }
    (directory / "config.next.json").write_text(json.dumps(config, indent=2))
    (directory / "profile.next").write_text(
        f"vless://{user}@{address}:443?encryption=none&security=tls&type=tcp&pcs={fingerprint}\n")

if __name__ == "__main__":
    generate(Path(sys.argv[1]).resolve(), sys.argv[2])
