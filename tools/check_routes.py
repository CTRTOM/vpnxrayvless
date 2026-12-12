"""Exercise both allow rules and the direct fallback using real TCP connections on Linux."""
import http.server
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import threading
import zipfile

from smoke import ROOT, CACHE, core, free_port, generate, init_reality_keys, tls13_decoy


class SourceAddress(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(self.client_address[0].encode())
    def log_message(self, *args):
        pass


def main():
    with tempfile.TemporaryDirectory() as tmp, http.server.HTTPServer(("127.0.0.1", 0), SourceAddress) as web:
        path = Path(tmp)
        helper = path / "vpnx-helper-check"
        go = CACHE / "toolchain/go/bin/go"
        env = dict(os.environ, GOCACHE=str(CACHE / "go-cache"), GOMODCACHE=str(CACHE / "go-mod"),
                   GOPATH=str(CACHE / "gopath"), GOTOOLCHAIN="local", CGO_ENABLED="0")
        subprocess.run([go, "build", "-mod=readonly", "-o", helper, "./cmd/mobile"], cwd=ROOT, env=env, check=True)
        with zipfile.ZipFile(CACHE / "linux.zip") as archive:
            xray = Path(archive.extract("xray", path))
        xray.chmod(0o700)
        selected = path / "vpnx-selected"
        curl = shutil.which("curl")
        shutil.copy2(curl, selected)
        init_reality_keys(xray, path)
        generate(path, "127.0.0.1", "example.test")
        req = {"mode": "config", "profile": (path / "profile.next").read_text(),
               "rules": {"apps": [str(selected)], "sites": ["example.org"]}}
        event = json.loads(subprocess.check_output([helper], input=json.dumps(req).encode()))
        client = json.loads(event["value"])
        server = json.loads((path / "config.next.json").read_text())
        server["routing"]["rules"] = []
        allow = {"finalRules": [{"action": "allow", "ip": ["127.0.0.1"], "port": web.server_port}]}
        # Different loopback source addresses identify the outbound that delivered each request.
        server["outbounds"][0].update(sendThrough="127.0.0.2", settings=allow)
        client["outbounds"][0].update(sendThrough="127.0.0.3", settings=allow)
        with tls13_decoy(path) as decoy_port:
            vp = free_port()
            server["inbounds"][0].update(listen="127.0.0.1", port=vp)
            server["inbounds"][0]["streamSettings"]["realitySettings"]["target"] = f"127.0.0.1:{decoy_port}"
            client["outbounds"][1]["settings"]["vnext"][0]["port"] = vp
            sp = free_port()
            # A local SOCKS entry lets Linux report the real originating process without a TUN device.
            client["inbounds"][0].update(listen="127.0.0.1", port=sp, protocol="socks", settings={})
            threading.Thread(target=web.serve_forever, daemon=True).start()
            with core(xray, server, vp), core(xray, client, sp):
                for app, host, source in [
                    (selected, "other.test", "127.0.0.2"),
                    (curl, "sub.example.org", "127.0.0.2"),
                    (selected, "example.org", "127.0.0.2"),
                    (curl, "notexample.org", "127.0.0.3"),
                ]:
                    result = subprocess.check_output([
                        app, "-q", "--silent", "--fail", "--noproxy", "", "--max-time", "8",
                        "--proxy", f"socks5://127.0.0.1:{sp}", "-H", "Host: " + host,
                        f"http://127.0.0.1:{web.server_port}/",
                    ])
                    if result.decode() != source:
                        raise AssertionError((app, host, result, source))
                    print(f"PASS {Path(app).name} {host}: {'VPN' if source.endswith('.2') else 'direct'}")
        web.shutdown()


if __name__ == "__main__":
    main()
