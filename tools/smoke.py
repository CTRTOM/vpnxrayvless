"""Local VLESS/TLS interoperability and failure checks; no VPS credentials required."""
import contextlib
import http.server
import json
from pathlib import Path
import socket
import struct
import subprocess
import sys
import tempfile
import threading
import time
import uuid
import zipfile

from fetch import CACHE, ROOT, fetch
sys.path.insert(0, str(ROOT / "server"))
from configure import generate

def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]

@contextlib.contextmanager
def core(exe, config, port):
    # Exercise the stdin entry point used by the Windows application.
    p = subprocess.Popen([exe,"run","-format","json","-c","stdin:"], stdin=subprocess.PIPE,
                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        p.stdin.write(json.dumps(config).encode())
        p.stdin.close()
        for attempt in range(100):
            if p.poll() is not None:
                raise RuntimeError(f"Xray stopped, exit {p.returncode}")
            try:
                with socket.create_connection(("127.0.0.1",port),timeout=.1):
                    break
            except OSError:
                time.sleep(.04)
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
    threading.Thread(target=respond,daemon=True).start()
    with socket.create_connection(("127.0.0.1",port),timeout=4) as control, socket.socket(type=socket.SOCK_DGRAM) as udp:
        control.sendall(bytes.fromhex("05 01 02"))
        assert receive(control,2) == bytes.fromhex("05 02")
        control.sendall(b"\x01\x04vpnx\x0blocal-check")
        assert receive(control,2) == bytes.fromhex("01 00")
        control.sendall(bytes.fromhex("05 03 00 01 00 00 00 00 00 00"))
        assert receive(control,4) == bytes.fromhex("05 00 00 01")
        relay = (socket.inet_ntoa(receive(control,4)), struct.unpack("!H",receive(control,2))[0])
        header = bytes.fromhex("00 00 00 01 7f 00 00 01") + struct.pack("!H",echo.getsockname()[1])
        udp.settimeout(4)
        udp.sendto(header+b"vpnx-udp",relay)
        assert udp.recv(128) == header+b"vpnx-udp"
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
    with socket.socket(type=socket.SOCK_DGRAM) as echo, tempfile.TemporaryDirectory() as tmp, http.server.HTTPServer(("127.0.0.1",0),Endpoint) as web:
        echo.bind(("127.0.0.1",0))
        path = Path(tmp)
        exe = Path(zipfile.ZipFile(CACHE/"linux.zip").extract("xray",path))
        exe.chmod(0o700)
        subprocess.run(["openssl","req","-new","-x509","-newkey","ec","-pkeyopt","ec_paramgen_curve:P-256",
                        "-nodes","-days","1","-subj","/CN=vpnxray","-keyout",path/"server.key","-out",path/"server.crt"],
                       check=True,stderr=subprocess.DEVNULL)
        generate(path,"127.0.0.1")
        profile = (path/"profile.next").read_text()
        generate(path,"127.0.0.1")
        assert profile == (path/"profile.next").read_text()
        # Run the same preflight as the Debian installer on the .next file.
        subprocess.run([exe,"run","-test","-config",path/"config.next.json","-format","json"], check=True)
        server = json.loads((path/"config.next.json").read_text())
        # Only the test server may reach the local HTTP fixture.
        server["outbounds"][0]["settings"] = {"finalRules": [
            {"action":"allow","ip":["127.0.0.1"],"port":web.server_port,"network":"tcp"},
            {"action":"allow","ip":["127.0.0.1"],"port":echo.getsockname()[1],"network":"udp"}]}
        inbound = server["inbounds"][0]
        inbound.update(listen="127.0.0.1", port=free_port())
        threading.Thread(target=web.serve_forever,daemon=True).start()
        pin = profile.strip().split("pcs=")[1]
        user = (path/"client-id").read_text()
        with core(exe,server,inbound["port"]):
            for case in ("valid", "wrong pin", "wrong UUID"):
                client = (ROOT/"common/client.json").read_text().replace("__IP__","127.0.0.1")
                client = client.replace("__UUID__",str(uuid.uuid4()) if case=="wrong UUID" else user)
                client = json.loads(client.replace("__PIN__","0"*64 if case=="wrong pin" else pin).replace("__PASSWORD__","local-check"))
                port = free_port()
                client["inbounds"][0]["port"] = port
                client["outbounds"][0]["settings"]["vnext"][0]["port"] = inbound["port"]
                with core(exe,client,port):
                    result = subprocess.run(["curl","-q","--silent","--fail","--noproxy","","--max-time","5",
                        "--proxy",f"socks5h://127.0.0.1:{port}","--proxy-user","vpnx:local-check",
                        f"http://127.0.0.1:{web.server_port}/"],capture_output=True)
                    if case=="valid":
                        assert result.returncode==0 and result.stdout==b"vpnx-vless-test",result
                        check_udp(port,echo)
                    else:
                        assert result.returncode!=0 and not result.stdout
                    print(f"PASS {case}")
        web.shutdown()

if __name__ == "__main__":
    main()
