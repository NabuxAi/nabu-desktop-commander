"""Exercise local upgrades on disposable copies. No Apple credentials or UI."""
import base64
from contextlib import redirect_stderr, redirect_stdout
import io
import hashlib
import json
import os
from pathlib import Path
import plistlib
import shutil
import struct
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "macos"))
import upgrade

PIN = base64.b64encode(bytes(range(32))).decode()
NEW = "0.6.12"


class MacUpgrade(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.old = self.bundle("Applications", "0.6.5")
        self.new = self.bundle("Downloads", NEW)
        self.profile = self.root / "Library" / "Application Support" / "NabuCommander" / "agent.json"
        self.profile.parent.mkdir(parents=True)
        self.profile.write_bytes(b"preserve")
        self.actions = []
        self.signed = False
        self.refuse = ""
        self.stale = False
        self.badProbe = False
        for stub in (patch.object(upgrade, "run", side_effect=self.run_tool),
                     patch.object(upgrade, "public_pin", side_effect=lambda path: path.read_text()),
                     patch.object(upgrade, "exchange", side_effect=self.exchange)):
            stub.start()
            self.addCleanup(stub.stop)

    def bundle(self, parent, version):
        app = self.root / parent / upgrade.APP
        (app / upgrade.CLI).parent.mkdir(parents=True)
        (app / upgrade.CLI).write_text(PIN)
        (app / upgrade.GUI).write_text(version)
        (app / "Contents/Info.plist").write_bytes(plistlib.dumps(dict(
            CFBundleIdentifier=upgrade.BUNDLE_ID, CFBundleExecutable="NabuCommander",
            CFBundleShortVersionString=version)))
        return app

    def run_tool(self, *args, **kwargs):
        if args[0] == "/usr/bin/codesign":
            if args[1] == "--verify":
                return ""
            identity = "Authority=Developer ID Application: Example" if self.signed else "Signature=adhoc"
            digest = hashlib.sha256((args[-1] / upgrade.GUI).read_bytes()).hexdigest()
            return f"Identifier={upgrade.BUNDLE_ID}\n{identity}\nCDHash={digest}\n"
        if args[0] == "/usr/bin/ditto":
            shutil.copytree(*args[1:])
            return ""
        self.assertEqual(args[1:], ("update", "--status"))
        # The old CLI has no --status support and must never execute.
        self.assertEqual((args[0].parent / "NabuCommander").read_text(), NEW)
        pin = args[0].read_text()
        version = "9.9.9" if self.badProbe and args[0] == self.old / upgrade.CLI else NEW
        return json.dumps(dict(version=version, mode="pinned" if pin else "manual",
                               public_key_sha256=hashlib.sha256(base64.b64decode(pin)).hexdigest() if pin else None))

    def exchange(self, live, staged):
        self.actions.append("swap")
        hold = self.root / "hold"
        live.rename(hold)
        staged.rename(live)
        hold.rename(staged)

    def session(self, action, app, *args):
        self.assertEqual(app, self.old)
        self.actions.append(action)
        if action == self.refuse:
            if action == "review":
                return False
            raise upgrade.UpgradeError(action)
        if self.stale and action == "review":
            (app / upgrade.GUI).write_text("changed")
        return True

    def install(self):
        _, _, expected = upgrade.snapshot(self.old, NEW)
        with redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            upgrade.replace(self.old, self.new, NEW, expected, self.session)

    def test_preserves_public_pin_profile_and_backup(self):
        self.install()
        self.assertEqual(self.actions, ["review", "idle", "swap", "launch"])
        self.assertEqual(upgrade.inspect_bundle(self.old)[:2], (NEW, PIN))
        backup, = self.old.parent.glob(".nabu-backup-*/" + upgrade.APP)
        self.assertEqual(upgrade.inspect_bundle(backup)[:2], ("0.6.5", PIN))
        self.assertEqual(self.profile.read_bytes(), b"preserve")

    def test_auto_enroll_only_an_unpinned_app(self):
        (self.old / upgrade.CLI).write_text("")
        _, _, expected = upgrade.snapshot(self.old, NEW)
        calls = []
        def session(action, app, *values):
            calls.append((action, values))
            return self.session(action, app, *values)
        with patch.object(upgrade, "local_publisher_pin", return_value=PIN), redirect_stdout(io.StringIO()):
            upgrade.replace(self.old, self.new, NEW, expected, session, True)
        self.assertEqual(calls[0], ("review", ("0.6.5", NEW, "auto")))
        self.assertEqual(calls[-1], ("launch", ("auto",)))
        self.assertEqual(upgrade.inspect_bundle(self.old)[:2], (NEW, PIN))
        self.assertEqual(self.profile.read_bytes(), b"preserve")

    def test_auto_preserves_trust_and_rolls_back_manual_install(self):
        _, _, expected = upgrade.snapshot(self.old, NEW)
        (self.new / upgrade.CLI).write_text(base64.b64encode(bytes(32)).decode())
        with patch.object(upgrade, "local_publisher_pin", side_effect=AssertionError("must preserve pin")):
            with self.assertRaises(upgrade.UpgradeError):
                upgrade.replace(self.old, self.new, NEW, expected, self.session, True)
        self.assertFalse(self.actions)
        (self.old / upgrade.CLI).write_text("")
        (self.new / upgrade.CLI).write_text(PIN)
        _, _, expected = upgrade.snapshot(self.old, NEW)
        with patch.object(upgrade, "local_publisher_pin", side_effect=[PIN, "changed"]):
            with self.assertRaises(upgrade.UpgradeError):
                upgrade.replace(self.old, self.new, NEW, expected, self.session, True)
        self.assertNotIn("swap", self.actions)
        self.refuse = "launch"
        with patch.object(upgrade, "local_publisher_pin", return_value=PIN), redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            with self.assertRaises(upgrade.UpgradeError):
                upgrade.replace(self.old, self.new, NEW, expected, self.session, True)
        self.assertEqual(self.actions.count("swap"), 2)
        self.assertEqual(upgrade.inspect_bundle(self.old)[:2], ("0.6.5", ""))

    def test_local_pin_checks(self):
        with patch.object(Path, "home", return_value=self.root):
            pin = self.root / "Library/Application Support/NabuCommander/Publisher/mac-ota-public.txt"
            pin.parent.mkdir()
            pin.write_text(PIN)
            pin.chmod(0o600)
            self.assertEqual(upgrade.local_publisher_pin(), PIN)
            pin.chmod(0o666)
            with self.assertRaises(upgrade.UpgradeError):
                upgrade.local_publisher_pin()
            pin.unlink()
            pin.symlink_to(self.new / upgrade.CLI)
            with self.assertRaises(upgrade.UpgradeError):
                upgrade.local_publisher_pin()

    def test_preview_stays_manual(self):
        for app in (self.old, self.new):
            (app / upgrade.CLI).write_text("")
        self.install()
        self.assertEqual(upgrade.inspect_bundle(self.old)[:2], (NEW, ""))

    def test_preserves_developer_id_app(self):
        self.signed = True
        with self.assertRaisesRegex(upgrade.UpgradeError, "signing identity"):
            self.install()
        self.assertFalse(self.actions)

    def test_refuses_missing_or_changed_pin(self):
        for key in ("", base64.b64encode(bytes(32)).decode()):
            (self.new / upgrade.CLI).write_text(key)
            with self.assertRaisesRegex(upgrade.UpgradeError, "update key"):
                self.install()
        self.assertFalse(self.actions)

    def test_cancel_and_unclosed_app_never_swapped(self):
        self.refuse = "review"
        self.install()
        self.refuse = "idle"
        with self.assertRaisesRegex(upgrade.UpgradeError, "idle"):
            self.install()
        self.assertNotIn("swap", self.actions)
        self.assertEqual((self.old / upgrade.GUI).read_text(), "0.6.5")

    def test_rechecks_after_approval(self):
        self.stale = True
        with self.assertRaisesRegex(upgrade.UpgradeError, "changed"):
            self.install()
        self.assertNotIn("swap", self.actions)

    def test_failing_launch_or_probe_restores_prior_copy(self):
        for action in ("launch", "probe"):
            self.refuse = action
            self.badProbe = action == "probe"
            self.actions.clear()
            with self.assertRaises(upgrade.UpgradeError):
                self.install()
            self.assertEqual(self.actions.count("swap"), 2)
            self.assertEqual(upgrade.inspect_bundle(self.old)[:2], ("0.6.5", PIN))
            self.assertEqual(self.profile.read_bytes(), b"preserve")

    def test_rejects_same_older_and_symlink(self):
        for version in ("0.6.5", "0.6.4"):
            with self.assertRaisesRegex(upgrade.UpgradeError, "already"):
                upgrade.snapshot(self.old, version)
        link = self.root / upgrade.APP
        link.symlink_to(self.old, target_is_directory=True)
        with self.assertRaisesRegex(upgrade.UpgradeError, "links"):
            upgrade.snapshot(link, NEW)

    def test_launcher_selects_upgrade_without_owner_mode(self):
        for launcher, mode in (("Upgrade-Mac.command", "--upgrade"),
                               ("Upgrade-Auto-Mac.command", "--upgrade-auto"),
                               ("Start-Nabu-0.6.12.command", "--owner-sign")):
            path = self.root / launcher
            path.write_text((ROOT / launcher).read_text())
            builder = self.root / "Build-Mac.command"
            builder.write_text('version=0.6.5\necho wrong')
            self.assertNotEqual(subprocess.run(["bash", str(path)], capture_output=True).returncode, 0)
            builder.write_text('version=0.6.12\necho "$1"')
            self.assertEqual(subprocess.check_output(["bash", str(path)], text=True).strip(), mode)


class LegacyPin(unittest.TestCase):
    @staticmethod
    def macho(cpu, pin, *, duplicate=False):
        # One data segment, two nlist_64 records, no external tools required.
        data = struct.pack("<QQ", 0x1010, len(pin)) + pin.encode()
        names = b"\0_main.updatePublicKey\0_main.updatePublicKey.str\0"
        index = 1 if duplicate else names.index(b"_main.updatePublicKey.str")
        symbols = (struct.pack("<IBBHQ", 1, 14, 1, 0, 0x1000)
                   + struct.pack("<IBBHQ", index, 14, 1, 0, 0x1010))
        symoff = 128 + len(data)
        return (struct.pack("<8I", 0xfeedfacf, cpu, 3, 2, 2, 96, 0, 0)
                + struct.pack("<II16s4Q4I", 25, 72, b"__DATA", 0x1000, len(data), 128, len(data), 0, 0, 0, 0)
                + struct.pack("<6I", 2, 24, symoff, 2, symoff + len(symbols), len(names))
                + data + symbols + names)

    def test_universal_inspection_without_go_or_temporary_slices(self):
        intel, arm = 0x01000007, 0x0100000c
        def universal(a, b):
            return (struct.pack(">II", 0xcafebabe, 2)
                    + struct.pack(">5I", intel, 0, 48, len(a), 0)
                    + struct.pack(">5I", arm, 0, 48 + len(a), len(b), 0) + a + b)
        with tempfile.TemporaryDirectory() as tmp, \
                patch.object(subprocess, "run", side_effect=AssertionError("no nm or CLI")), \
                patch.object(tempfile, "TemporaryDirectory", side_effect=AssertionError("no temp files")):
            file = Path(tmp) / "Commander"
            for pin in ("", PIN):
                file.write_bytes(universal(self.macho(intel, pin), self.macho(arm, pin)))
                self.assertEqual(upgrade.public_pin(file), pin)
            a, b = self.macho(intel, PIN), self.macho(arm, PIN)
            for broken in (universal(a, self.macho(arm, "")), universal(b, a),
                           universal(a[:-1], b), universal(self.macho(intel, PIN, duplicate=True), b)):
                file.write_bytes(broken)
                with self.assertRaises(upgrade.UpgradeError):
                    upgrade.public_pin(file)

    def test_invalid_symbol_table_fails_closed(self):
        with tempfile.TemporaryDirectory() as tmp:
            file = Path(tmp) / "Commander"
            for offset, value in ((16, 257), (20, 95), (36, 8), (104, 0), (112, 0),
                                  (116, 1 << 31), (120, 0), (124, 1 << 31), (188, 9999), (172, 9999)):
                data = bytearray(self.macho(0x01000007, PIN))
                struct.pack_into("<I", data, offset, value)
                file.write_bytes(data)
                with self.subTest(offset=offset), self.assertRaises(upgrade.UpgradeError):
                    upgrade.public_pin(file)

    def test_universal_key_agreement(self):
        with tempfile.TemporaryDirectory() as tmp:
            file = Path(tmp) / "universal"
            cpus = (0x01000007, 0x0100000c)
            def make(start):
                rows = b"".join(struct.pack(">5I", cpu, 0, offset, 32, 0) for cpu, offset in zip(cpus, (48, start)))
                parts = b"".join(struct.pack("<II", 0xfeedfacf, cpu) + bytes(24) for cpu in cpus)
                return struct.pack(">II", 0xcafebabe, 2) + rows + parts
            file.write_bytes(make(80))
            with patch.object(upgrade, "thin_public_pin", side_effect=[PIN, PIN]):
                self.assertEqual(upgrade.public_pin(file), PIN)
            with patch.object(upgrade, "thin_public_pin", side_effect=[PIN, ""]):
                with self.assertRaises(upgrade.UpgradeError):
                    upgrade.public_pin(file)
            for offset in (48, 65, 1000):
                file.write_bytes(make(offset))
                with patch.object(upgrade, "thin_public_pin", return_value=""):
                    with self.assertRaises(upgrade.UpgradeError):
                        upgrade.public_pin(file)

    @unittest.skipUnless(shutil.which("go"), "Go unavailable")
    def test_old_darwin_linker_symbols(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            source = base / "main.go"
            source.write_text("package main\nvar updatePublicKey string\nfunc main(){ println(len(updatePublicKey)) }\n")
            for arch, pin in (("arm64", PIN), ("amd64", "")):
                exe = base / arch
                subprocess.run(["go", "build", "-trimpath", "-ldflags", "-X main.updatePublicKey="+pin,
                                "-o", str(exe), str(source)], check=True, timeout=150,
                               env=dict(os.environ, GOOS="darwin", GOARCH=arch, CGO_ENABLED="0"))
                with patch.object(subprocess, "run", side_effect=AssertionError("no nm or CLI")):
                    self.assertEqual(upgrade.public_pin(exe), pin)


if __name__ == "__main__":
    unittest.main()
