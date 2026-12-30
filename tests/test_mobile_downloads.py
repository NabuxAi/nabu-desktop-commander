"""Test the mobile download verifier without fetching anything from GitHub."""
import hashlib
import io
from pathlib import Path
import re
import runpy
import unittest

ROOT = Path(__file__).resolve().parents[1]
verify_downloads = runpy.run_path(str(ROOT/"scripts/check-public-web.py"))["verify_downloads"]


class MobileLinks(unittest.TestCase):
    def setUp(self):
        self.landing = (ROOT / "src/landing.html").read_bytes()
        urls = re.findall(rb'href="(https://raw\.githubusercontent\.com/[^"]+)"', self.landing)
        self.files = {url.decode(): b"PK\x03\x04"+url for url in urls}
        self.apk, = (url for url in self.files if url.endswith(".apk"))
        self.files[self.apk[:-4]+".aab"] = b"PK\x03\x04bundle"
        lines = [hashlib.sha256(data).hexdigest()+"  "+url.rsplit("/",1)[1]
                 for url, data in self.files.items()]
        self.files[self.apk.rsplit("/",1)[0]+"/SHA256SUMS"] = "\n".join(lines).encode()

    def open(self, url, **kwargs):
        return io.BytesIO(self.files[url])

    def test_all_downloads_and_manifest(self):
        verify_downloads(self, self.landing)

    def test_reject_changed_file(self):
        self.files[self.apk] += b"changed"
        with self.assertRaisesRegex(ValueError, "checksum"):
            verify_downloads(self, self.landing)

    def test_reject_unpinned_or_offsite_link(self):
        for bad in (self.landing.replace(b"raw.githubusercontent.com",b"example.invalid",1),
                    re.sub(rb"/[a-f0-9]{64}/downloads/",b"/main/downloads/",self.landing)):
            with self.assertRaisesRegex(ValueError,"links"):
                verify_downloads(self, bad)


if __name__ == "__main__":
    unittest.main()
