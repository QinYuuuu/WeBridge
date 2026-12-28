"""Prepare the pinned Frida sources for the Linux Node binding build."""

import hashlib
import json
import os
from pathlib import Path
import runpy
import subprocess
import urllib.request

# Keep the archive digests in sync with third_party/WMPFDebugger/yarn.lock.
version = json.loads(Path("package.json").read_text())["version"]
if version != "17.18.0":
    raise SystemExit(f"Update the Frida source archive digests for {version}")

base = (os.environ.get("FRIDA_SOURCE") or "https://codeload.github.com/frida").rstrip("/")
archives = {
    "frida-node": "359953b07f99eabf2611d0c00aa753a531ffbfefe0129d392c02f99660f41915",
    "frida-core": "af0d29123740d020d80283605746fa976cb3836ce1d2b45c7223eee485e0dfb6",
    "frida-gum": "57a003ee4a1cd103b0e66b61cbe8341f9d496a7f2de2c952a935f883ea94cf4d",
}

for name, digest in archives.items():
    url = f"{base}/{name}/tar.gz/refs/tags/{version}"
    print(f"Downloading {url}", flush=True)
    with urllib.request.urlopen(url, timeout=60) as response:
        # The largest pinned archive is under 15 MiB.
        archive = response.read(32 * 1024 * 1024)
    if hashlib.sha256(archive).hexdigest() != digest:
        raise SystemExit(f"SHA-256 mismatch for {name} {version}")

    if name == "frida-node":
        # Meson requires this file even though npm omits it from the package.
        target = Path(".")
        files = [f"{name}-{version}/package-lock.json"]
    else:
        target = Path("subprojects") / name
        target.mkdir(exist_ok=True)
        files = []
    subprocess.run(
        ["tar", "-xzf", "-", "--strip-components=1", *files],
        cwd=target,
        input=archive,
        check=True,
    )

# Use the matching headers and node-gyp shipped in the Node 24 Linux image.
# Seed Frida's ABI cache to avoid a separate nodejs.org download.
headers = Path("/usr/local/include/node")
gyp = Path("/usr/local/lib/node_modules/npm/node_modules/node-gyp/gyp/pylib")
load_defines = runpy.run_path("scripts/fetch-abi-bits.py")["load_node_defines"]
abi = Path("build/abi-bits")
abi.mkdir(parents=True, exist_ok=True)
(abi / "abi-bits.json").write_text(json.dumps({
    "flavor": "linux|x64",
    "node_defines": load_defines("linux", "x64", headers, gyp),
    "node_incdirs": [str(headers)],
    "node_libs": [],
}))
