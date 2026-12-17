"""Build a Finder drag-install image with dmgbuild and Pillow."""
from pathlib import Path
import subprocess
import sys
import tempfile
import dmgbuild
from PIL import Image, ImageDraw, ImageFont

app = Path(sys.argv[1]).resolve()
output = Path(sys.argv[2]).resolve()
subprocess.run(["codesign", "--verify", "--deep", "--strict", app], check=True)
with tempfile.TemporaryDirectory() as folder:
    background = Path(folder) / "install.png"
    image = Image.new("RGB", (680, 414), "#0d131b")
    draw = ImageDraw.Draw(image)
    mint = "#78ebbd"
    def label(y, text, size, color, bold=False):
        font = ImageFont.truetype("/System/Library/Fonts/Helvetica.ttc", size, index=1 if bold else 0)
        draw.text((340, y), text, anchor="mm", fill=color, font=font)
    label(42, "NABU   /   DESKTOP COMMANDER", 14, mint, True)
    label(86, "Drag Commander to Applications", 30, "#f6fafc", True)
    draw.line((285, 202, 390, 202), fill=mint, width=5)
    draw.line([(370, 183), (390, 202), (370, 221)], fill=mint, width=5)
    draw.line((70, 322, 610, 322), fill="#30414b")
    label(356, "Open Commander from Applications, then sign in", 17, "#d4e1e8")
    label(382, "and click Verify in your browser.", 17, "#d4e1e8")
    image.save(background)
    dmgbuild.build_dmg(str(output), "Install Nabu Commander", settings={
        "files": [str(app)], "symlinks": {"Applications": "/Applications"},
        "icon_locations": {app.name: (159, 201), "Applications": (521, 201)},
        "window_rect": ((150, 130), (680, 414)), "icon_size": 104,
        "text_size": 13, "background": str(background), "format": "UDZO",
        "icon": str(app / "Contents/Resources/Commander.icns"),
        "show_toolbar": False, "show_status_bar": False,
        "show_pathbar": False, "show_sidebar": False,
    })
