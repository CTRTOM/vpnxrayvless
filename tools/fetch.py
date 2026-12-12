"""Download pinned build inputs into an expendable cache."""
from pathlib import Path
import hashlib
import sys
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from tempfile import NamedTemporaryFile

ROOT = Path(__file__).resolve().parents[1]
CACHE = ROOT / ".build"
XRAY = "https://github.com/XTLS/Xray-core/releases/download/v26.11.9/"
MOBILE = "https://github.com/2dust/AndroidLibXrayLite/releases/download/v26.12.2/"
SDK = "https://dl.google.com/android/repository/"
FILES = {
    "core.aar": (MOBILE + "libv2ray.aar", "dbee918663f4f84d647de39858a0432af0d0f06de8df52145fe4c60e5fd2d9c2"),
    "go.tar.gz": ("https://dl.google.com/go/go1.26.11.linux-amd64.tar.gz", "9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec"),
    "linux.zip": (XRAY + "Xray-linux-64.zip", "b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82"),
    "windows.zip": (XRAY + "Xray-windows-64.zip", "1262522266337b824f07beb8e1375786b437683b3890105469088f8e17e0a69d"),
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
    last_err = None
    for attempt in range(4):
        try:
            req = urllib.request.Request(url, headers={"User-Agent": "vpnx-build/1.4"})
            with urllib.request.urlopen(req, timeout=120) as response:
                data = response.read()
            if hashlib.new(algorithm, data).hexdigest() != digest:
                raise ValueError(f"Checksum mismatch: {name}")
            with NamedTemporaryFile(dir=CACHE, delete=False) as tmp:
                tmp.write(data)
            Path(tmp.name).replace(target)
            return
        except Exception as exc:
            last_err = exc
            if attempt < 3:
                time.sleep(2 ** attempt)
    raise RuntimeError(f"Failed to fetch {name}: {last_err}") from last_err


if __name__ == "__main__":
    CACHE.mkdir(exist_ok=True)
    with ThreadPoolExecutor(4) as pool:
        list(pool.map(fetch, sys.argv[1:] or FILES))
