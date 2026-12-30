"""Read-only public gateway smoke test. No session or administrator token needed."""
import argparse
import hashlib
import json
import re
import sys
from urllib.request import HTTPRedirectHandler, Request, build_opener
from urllib.parse import urlsplit

ASSETS = {
    "base.css": "text/css", "dashboard.css": "text/css", "landing.css": "text/css",
    "space.woff2": "font/woff2", "Vazirmatn.ttf": "font/ttf",
    "commander.webp": "image/webp", "nabu.svg": "image/svg+xml",
}
LINK = re.compile(rb"/\?asset=([a-zA-Z0-9_.-]+)\.([0-9a-f]{16})")


class Direct(HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def verify_downloads(client, landing):
    links = re.findall(rb'href="(https://raw\.githubusercontent\.com/NabuxAi/nabu-desktop-commander/'
                       rb'(?:[0-9a-f]{40}|[0-9a-f]{64})/downloads/mobile-v[0-9a-z.-]+/[0-9A-Za-z.-]+)"', landing)
    if len(links) != 3 or len({url.rsplit(b"/", 1)[0] for url in links}) != 1:
        raise ValueError("Missing or inconsistent mobile download links")
    root = links[0].decode().rsplit("/", 1)[0]
    version = root.rsplit("/mobile-v", 1)[1]
    android = f"Nabu-Android-{version}"
    files = {f"{android}.apk", f"Nabu-Android-Studio-{version}.zip", f"Nabu-iOS-Xcode-{version}.zip"}
    if {url.decode().rsplit("/", 1)[1] for url in links} != files:
        raise ValueError("Unexpected mobile downloads")
    files.add(f"{android}.aab")
    with client.open(root + "/SHA256SUMS", timeout=25) as response:
        sums = response.read(4096).decode("ascii").splitlines()
    expected = {name: digest for digest, name in (line.split() for line in sums)}
    if len(sums) != len(files) or expected.keys() != files:
        raise ValueError("Incorrect mobile checksum manifest")
    for name in sorted(files):
        with client.open(root + "/" + name, timeout=30) as response:
            data = response.read(32 << 20)
        if (not data.startswith(b"PK\x03\x04") or len(data) == 32 << 20
                or hashlib.sha256(data).hexdigest() != expected[name]):
            raise ValueError(f"Bad mobile file or checksum for {name}")
    print(f"Mobile {version} OK • APK, AAB, Android Studio and Xcode downloads verified")


def check(origin, downloads=False):
    parts = urlsplit(origin)
    if (parts.scheme != "https" and not (parts.scheme == "http" and parts.hostname in ("127.0.0.1", "localhost", "::1"))) or (
            not parts.hostname or parts.username is not None or parts.path or parts.query or parts.fragment):
        raise ValueError("Use an HTTPS origin or an HTTP loopback origin")
    client = build_opener(Direct())

    def read(path, mime):
        with client.open(Request(origin + path, headers={"Cache-Control": "no-cache"}), timeout=15) as res:
            if res.status != 200 or res.headers.get_content_type() != mime:
                raise ValueError(f"Unexpected response for {path}")
            body = res.read(2 << 20)
            if not body or len(body) == 2 << 20:
                raise ValueError(f"Unexpected size for {path}")
            return body

    if json.loads(read("/health", "application/json")).get("status") != "ok":
        raise ValueError("Gateway health check failed")
    landing = read("/", "text/html")
    dashboard = read("/connect", "text/html")
    if b'id="terminal-start"' not in landing or b'data-interface="cloud"' not in dashboard:
        raise ValueError("The updated public landing page and cloud sign-in are not both live")
    if b'id="paper"' not in read("/?view=pilot", "text/html"):
        raise ValueError("Pilot board unavailable")
    if downloads:
        verify_downloads(client, landing)
    pending = [landing, dashboard]
    seen = set()
    while pending:
        for match in LINK.finditer(pending.pop()):
            name, digest = (group.decode() for group in match.groups())
            if name not in ASSETS:
                raise ValueError(f"Unexpected asset {name}")
            if (name, digest) in seen:
                continue
            seen.add((name, digest))
            data = read(match[0].decode(), ASSETS[name])
            if hashlib.sha256(data).hexdigest()[:16] != digest:
                raise ValueError(f"Stale or modified asset {name}")
            if name.endswith(".css"):
                pending.append(data)
    if len(seen) != len(ASSETS) or {name for name, _ in seen} != ASSETS.keys():
        raise ValueError("Missing or conflicting asset versions")
    print(f"{origin} OK • health, landing page, cloud sign-in, Pilot and {len(seen)} verified assets")


if __name__ == "__main__":
    try:
        parser = argparse.ArgumentParser(description=__doc__)
        parser.add_argument("origin", nargs="?", default="https://link.nabuxai.com")
        parser.add_argument("--downloads", action="store_true", help="Check the mobile downloads against SHA256SUMS")
        args = parser.parse_args()
        check(args.origin.rstrip("/"), args.downloads)
    except (ValueError, OSError) as exc:
        sys.exit(f"Public web check failed. {exc}")
