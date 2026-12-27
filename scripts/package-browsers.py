"""Produce unpacked development bundles, without store signing or publication."""

from pathlib import Path
import sys, json
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED

root = Path(__file__).resolve().parents[1] / "chrome"
chrome = root / "extension"
out = Path(sys.argv[1] if len(sys.argv) > 1 else "dist").resolve()
out.mkdir(parents=True, exist_ok=True)
base = json.loads((chrome / "manifest.json").read_text())
for family in ("Chrome", "Firefox", "Safari"):
    manifest = dict(base)
    if family == "Chrome":
        files = {
            p.relative_to(chrome).as_posix(): p.read_bytes()
            for p in chrome.rglob("*")
            if p.is_file()
        }
        files["README.md"] = (root / "README.md").read_bytes()
    else:
        manifest = {
            k: v
            for k, v in manifest.items()
            if k in ("manifest_version", "icons", "action")
        }
        manifest["action"]["default_title"] = "Nabu Pilot"
        manifest.update(
            name="Nabu Pilot Tabs",
            description="Search and manage ordinary web tabs across windows on this device.",
            version="0.1.0",
            permissions=["tabs"],
        )
        if family == "Firefox":
            manifest["browser_specific_settings"] = {
                "gecko": {
                    "id": "pilot-tabs@nabuxai.com",
                    "strict_min_version": "142.0",
                    "data_collection_permissions": {"required": ["none"]},
                }
            }
        files = {
            p: (chrome / p).read_bytes()
            for p in [
                *base["icons"].values(),
                "Vazirmatn.ttf",
                "Vazirmatn-OFL.txt",
                "LICENSE.txt",
            ]
        }
        files.update(
            {
                n: (root / "portable" / n).read_bytes()
                for n in ("popup.html", "popup.css", "popup.js")
            }
        )
        files["manifest.json"] = json.dumps(
            manifest, ensure_ascii=False, indent=2
        ).encode()
        files["README.md"] = (root / "portable" / "README.md").read_bytes()
    name = out / f"Nabu-{family}-Pilot-{manifest['version']}.zip"
    with ZipFile(name, "w") as z:
        for path, data in sorted(files.items()):
            info = ZipInfo(path)
            info.external_attr = 0o100644 << 16
            z.writestr(info, data, compress_type=ZIP_DEFLATED)
    with ZipFile(name) as z:
        assert z.testzip() is None
        assert json.loads(z.read("manifest.json")) == manifest
        assert set(manifest["icons"].values()) <= set(z.namelist())
        assert manifest["action"]["default_popup"] in z.namelist()
        print(name.name, len(files))
