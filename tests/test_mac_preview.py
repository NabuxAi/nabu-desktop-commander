"""Exercise the real AppKit preview renderer without reading anyone's display."""
from pathlib import Path
import subprocess
import sys
import unittest

ROOT = Path(__file__).resolve().parents[1]


@unittest.skipUnless(sys.platform == "darwin", "Requires AppKit")
class Preview(unittest.TestCase):
    def test_red_image_survives_scaling_and_jpeg_encoding(self):
        source = (ROOT / "macos/NabuReview.swift").read_text()
        renderer = source[source.index("func scaledPreview("):source.index("func primaryImage(")]
        check = """
import AppKit
func deny(_ message: String) -> Never { fatalError(message) }
""" + renderer + """
for (w, h, expectedWidth, expectedHeight) in [(2880, 1800, 1440, 900), (48, 64, 48, 64)] {
    let image = NSImage(size: NSSize(width: CGFloat(w), height: CGFloat(h)), flipped: false) { rect in
        NSColor.red.setFill()
        rect.fill()
        return true
    }
    let preview = scaledPreview(image)
    guard let bitmap = preview.representations.first as? NSBitmapImageRep,
          let jpeg = bitmap.representation(using: .jpeg, properties: [.compressionFactor: 0.74]),
          let decoded = NSBitmapImageRep(data: jpeg),
          decoded.pixelsWide == expectedWidth, decoded.pixelsHigh == expectedHeight,
          let pixel = decoded.colorAt(x: 10, y: 10)?.usingColorSpace(.deviceRGB),
          pixel.redComponent > 0.8, pixel.greenComponent < 0.2, pixel.blueComponent < 0.2
    else { fatalError("Preview size, encoding or colors changed") }
}
print("Preview checks passed")
"""
        result = subprocess.run(["xcrun", "swift", "-"], input=check, text=True,
                                capture_output=True, timeout=90)
        self.assertEqual(result.returncode, 0, result.stderr[:1200])
        self.assertIn("Preview checks passed", result.stdout)


if __name__ == "__main__":
    unittest.main()
