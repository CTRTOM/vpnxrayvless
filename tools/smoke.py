"""Local VLESS/REALITY interoperability and failure checks; no VPS credentials required."""
import contextlib
import http.server
import json
from pathlib import Path
import secrets
import socket
import ssl
import struct
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
import uuid
import zipfile

from fetch import CACHE, ROOT, fetch
sys.path.insert(0, str(ROOT / "server"))
from configure import generate


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def init_reality_keys(xray_exe, directory: Path):
    out = subprocess.check_output([xray_exe, "x25519"], text=True)
    priv = pub = ""
    for line in out.splitlines():
        if line.startswith("PrivateKey:"):
            priv = line.split(":", 1)[1].strip()
        elif line.startswith("Password") or line.startswith("Public"):
            pub = line.split(":", 1)[1].strip()
    if not priv or not pub:
        raise RuntimeError(f"Unable to parse xray x25519 output:\n{out}")
    (directory / "reality.key").write_text(priv + "\n")
    (directory / "reality.pub").write_text(pub + "\n")
    (directory / "reality.sid").write_text(secrets.token_hex(8) + "\n")


@contextlib.contextmanager
def tls13_decoy(directory: Path):
    """Minimal local TLS 1.3 target so REALITY handshakes run fully offline on loopback."""
    key = directory / "decoy.key"
    crt = directory / "decoy.crt"
    subprocess.run(
        ["openssl", "req", "-new", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256",
         "-nodes", "-days", "1", "-subj", "/CN=example.test", "-keyout", key, "-out", crt],
        check=True, stderr=subprocess.DEVNULL,
    )
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_3
    ctx.load_cert_chain(str(crt), str(key))
    srv = socket.socket()
    srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    srv.bind(("127.0.0.1", 0))
    srv.listen(16)
    srv.settimeout(0.2)
    stop = threading.Event()

    def serve():
        while not stop.is_set():
            try:
                conn, _ = srv.accept()
            except socket.timeout:
                continue
            except OSError:
                break
            threading.Thread(target=handle_conn, args=(conn,), daemon=True).start()

    def handle_conn(raw):
        try:
            with raw, ctx.wrap_socket(raw, server_side=True) as tls:
                tls.settimeout(1.0)
                try:
                    tls.recv(1024)
                except OSError:
                    pass
                tls.sendall(b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nOK")
        except OSError:
            pass

    thread = threading.Thread(target=serve, daemon=True)
    thread.start()
    try:
        yield srv.getsockname()[1]
    finally:
        stop.set()
        srv.close()
        thread.join(timeout=2)


@contextlib.contextmanager
def core(exe, config, port):
    # Exercise the stdin entry point used by the Windows application.
    p = subprocess.Popen([exe, "run", "-format", "json", "-c", "stdin:"], stdin=subprocess.PIPE,
                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        p.stdin.write(json.dumps(config).encode())
        p.stdin.close()
        for _ in range(100):
            if p.poll() is not None:
                raise RuntimeError(f"Xray stopped, exit {p.returncode}")
            try:
                with socket.create_connection(("127.0.0.1", port), timeout=0.1):
                    break
            except OSError:
                time.sleep(0.04)
        else:
            raise TimeoutError("Xray listener")
        yield
    finally:
        p.terminate()
        p.wait(timeout=5)


def receive(stream, count):
    data = b""
    while len(data) < count:
        chunk = stream.recv(count - len(data))
        if not chunk:
            raise ConnectionError("Unexpected EOF from SOCKS")
        data += chunk
    return data


def check_udp(port, echo):
    def respond():
        packet, peer = echo.recvfrom(1024)
        echo.sendto(packet, peer)
    threading.Thread(target=respond, daemon=True).start()
    with socket.create_connection(("127.0.0.1", port), timeout=4) as control, socket.socket(type=socket.SOCK_DGRAM) as udp:
        control.sendall(bytes.fromhex("05 01 02"))
        assert receive(control, 2) == bytes.fromhex("05 02")
        control.sendall(b"\x01\x04vpnx\x0blocal-check")
        assert receive(control, 2) == bytes.fromhex("01 00")
        control.sendall(bytes.fromhex("05 03 00 01 00 00 00 00 00 00"))
        assert receive(control, 4) == bytes.fromhex("05 00 00 01")
        relay = (socket.inet_ntoa(receive(control, 4)), struct.unpack("!H", receive(control, 2))[0])
        header = bytes.fromhex("00 00 00 01 7f 00 00 01") + struct.pack("!H", echo.getsockname()[1])
        udp.settimeout(4)
        udp.sendto(header + b"vpnx-udp", relay)
        assert udp.recv(128) == header + b"vpnx-udp"
        print("PASS UDP echo")


class Endpoint(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"vpnx-vless-test")
    def log_message(self, *args):
        pass


def main():
    CACHE.mkdir(exist_ok=True)
    fetch("linux.zip")
    with socket.socket(type=socket.SOCK_DGRAM) as echo, tempfile.TemporaryDirectory() as tmp, http.server.HTTPServer(("127.0.0.1", 0), Endpoint) as web:
        echo.bind(("127.0.0.1", 0))
        path = Path(tmp)
        exe = Path(zipfile.ZipFile(CACHE / "linux.zip").extract("xray", path))
        exe.chmod(0o700)
        init_reality_keys(exe, path)
        generate(path, "127.0.0.1", "example.test")
        profile = (path / "profile.next").read_text().strip()
        generate(path, "127.0.0.1", "example.test")
        assert profile == (path / "profile.next").read_text().strip()
        # Run the same preflight as the server installer on the production .next config.
        subprocess.run([exe, "run", "-test", "-config", path / "config.next.json", "-format", "json"], check=True)
        server = json.loads((path / "config.next.json").read_text())
        # Allow only the local test fixtures while keeping private IP blocking verified by config test.
        server["routing"]["rules"] = []
        server["outbounds"][0]["settings"] = {"finalRules": [
            {"action": "allow", "ip": ["127.0.0.1"], "port": web.server_port, "network": "tcp"},
            {"action": "allow", "ip": ["127.0.0.1"], "port": echo.getsockname()[1], "network": "udp"},
        ]}
        parsed = urllib.parse.urlparse(profile)
        q = urllib.parse.parse_qs(parsed.query)
        user = parsed.username
        pbk = q["pbk"][0]
        sid = q["sid"][0]
        sni = q["sni"][0]

        with tls13_decoy(path) as decoy_port:
            inbound = server["inbounds"][0]
            inbound.update(listen="127.0.0.1", port=free_port())
            inbound["streamSettings"]["realitySettings"]["target"] = f"127.0.0.1:{decoy_port}"
            threading.Thread(target=web.serve_forever, daemon=True).start()
            with core(exe, server, inbound["port"]):
                for case in ("valid", "wrong pbk", "wrong UUID"):
                    client = (ROOT / "common/client.json").read_text()
                    client = client.replace("__IP__", "127.0.0.1")
                    client = client.replace("__UUID__", str(uuid.uuid4()) if case == "wrong UUID" else user)
                    client = client.replace("__PBK__", ("A" * 43) if case == "wrong pbk" else pbk)
                    client = client.replace("__SID__", sid)
                    client = client.replace("__SNI__", sni)
                    client = json.loads(client.replace("__PASSWORD__", "local-check"))
                    port = free_port()
                    client["inbounds"][0]["port"] = port
                    client["outbounds"][0]["settings"]["vnext"][0]["port"] = inbound["port"]
                    with core(exe, client, port):
                        result = subprocess.run(
                            ["curl", "-q", "--silent", "--fail", "--noproxy", "", "--max-time", "5",
                             "--proxy", f"socks5h://127.0.0.1:{port}", "--proxy-user", "vpnx:local-check",
                             f"http://127.0.0.1:{web.server_port}/"],
                            capture_output=True,
                        )
                        if case == "valid":
                            assert result.returncode == 0 and result.stdout == b"vpnx-vless-test", result
                            check_udp(port, echo)
                        else:
                            assert result.returncode != 0 and not result.stdout
                        print(f"PASS {case}")
        web.shutdown()


if __name__ == "__main__":
    main()
