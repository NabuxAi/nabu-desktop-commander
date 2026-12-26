"""Copy the standalone board into the two native bundles. Run with --check in CI."""
from pathlib import Path
import sys

root = Path(__file__).resolve().parents[1]
board = (root / "src/pilot_mobile.html").read_bytes()
for name in ("android/app/src/main/assets/pilot.html", "ios/pilot.html"):
    dest = root / name
    if "--check" in sys.argv:
        if not dest.exists() or dest.read_bytes() != board:
            raise SystemExit("Out of date " + name)
    else:
        dest.parent.mkdir(exist_ok=True)
        dest.write_bytes(board)
