"""Download pinned build inputs into an expendable cache."""
from pathlib import Path
import hashlib
import sys
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from tempfile import NamedTemporaryFile

ROOT = Path(__file__).resolve().parents[1]
CACHE = ROOT / ".build"
XRAY = "https://github.com/XTLS/Xray-core/releases/download/v26.11.9/"
HEV = "https://github.com/heiher/hev-socks5-tunnel/releases/download/2.20.0/"
SDK = "https://dl.google.com/android/repository/"
FILES = {
    "go.tar.gz": ("https://dl.google.com/go/go1.26.11.linux-amd64.tar.gz", "9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec"),
    "android.zip": (XRAY + "Xray-android-arm64-v8a.zip", "edcefc25b9b3195b11e18624c8269a969d6aabc39c6298a9a5ab29de15d46f3b"),
    "linux.zip": (XRAY + "Xray-linux-64.zip", "b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82"),
    "windows.zip": (XRAY + "Xray-windows-64.zip", "1262522266337b824f07beb8e1375786b437683b3890105469088f8e17e0a69d"),
    "hev.aar": (HEV + "hev-socks5-tunnel.aar", "ae8a2e96b80b4eccccd037805a4bb4a278090c89dbcae8bc6fcb7634e9a255b9"),
    "ecj.jar": ("https://repo.maven.apache.org/maven2/org/eclipse/jdt/ecj/3.39.0/ecj-3.39.0.jar", "01f5a92ac19bb2b3bf85e295a68f2c73c264369109158b566ce9b490af982948"),
    "platform.zip": (SDK + "platform-35_r02.zip", "0bb560a90a7a2cbd0dd8348224d518b638fe7949"),
    "buildtools.zip": (SDK + "build-tools_r35_linux.zip", "2cfaa0bbb2336e9ec18ed3ecea84fa2e2af607bc"),
}

def fetch(name):
    url, digest = FILES[name]
    target = CACHE / name
    algorithm = "sha1" if len(digest) == 40 else "sha256"
    if target.exists() and hashlib.new(algorithm, target.read_bytes()).hexdigest() == digest:
        return
    with urllib.request.urlopen(url, timeout=120) as response:
        data = response.read()
    if hashlib.new(algorithm, data).hexdigest() != digest:
        raise ValueError(f"Checksum mismatch: {name}")
    with NamedTemporaryFile(dir=CACHE, delete=False) as tmp:
        tmp.write(data)
    Path(tmp.name).replace(target)

if __name__ == "__main__":
    CACHE.mkdir(exist_ok=True)
    with ThreadPoolExecutor(4) as pool:
        list(pool.map(fetch, sys.argv[1:] or FILES))
