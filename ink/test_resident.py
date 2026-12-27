import os

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
import hashlib
import json
import plistlib
import tempfile
from pathlib import Path
import unittest
from unittest.mock import patch, MagicMock

from PySide6.QtWidgets import QApplication, QSystemTrayIcon, QMessageBox
from PySide6.QtCore import Qt
from PySide6.QtTest import QTest
import cloud_panel
import install_panel
import models
from nabu_ink import Toolbar
from resident import Resident

app = QApplication.instance() or QApplication([])


class PanelTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        change = patch.object(models, "CACHE", self.path)
        change.start()
        self.addCleanup(change.stop)
        self.c = Resident(Toolbar(), False)
        self.c.bar.bridge.root = self.path / "session"
        self.c.bar.bridge.session = self.c.bar.bridge.root / "active"
        self.addCleanup(self.dispose)
        self.p = self.c.panel
        app.processEvents()

    def dispose(self):
        self.c.quitting = True
        self.c.cleanup()
        self.c.bar.session.keys.stop()
        self.c.bar.close()
        self.p.hide()
        self.p.deleteLater()
        self.c.bar.deleteLater()
        self.c.menu.deleteLater()
        app.processEvents()

    def test_home_and_pen(self):
        self.assertFalse(self.c.icon.isNull())
        self.assertTrue(self.p.isVisible())
        self.assertFalse(self.c.bar.isVisible())
        self.assertFalse(self.c.bar.mic.isChecked())
        self.p.begin.click()
        b = self.c.bar
        self.assertTrue(b.isVisible())
        b.pen.click()
        self.assertTrue(b.pen.isChecked())
        b.cloud.click()
        self.assertTrue(b.bridge.owns_session())
        b.panel_button.click()
        self.assertFalse(b.bridge.owns_session())
        self.assertFalse(b.pen.isChecked())
        self.assertTrue(self.p.isVisible())
        self.assertTrue(all(not board.isVisible() for board in b.boards.values()))

    def test_tray_hide_cancels_and_reopens(self):
        self.c.tray = MagicMock()
        self.c.tray.isVisible.return_value = True
        b = self.c.bar
        with (
            patch.object(QSystemTrayIcon, "isSystemTrayAvailable", return_value=True),
            patch.object(b.voice, "start_session"),
            patch.object(b.voice, "stop") as stop,
        ):
            self.c.open_mode(0, True)
            self.assertTrue(b.mic.isChecked())
            b.close()
            stop.assert_called()
            self.assertFalse(b.mic.isChecked())
            self.assertFalse(b.isVisible())
            self.assertFalse(self.p.isVisible())
            self.c.activated(QSystemTrayIcon.Trigger)
            self.assertTrue(self.p.isVisible())
            self.assertFalse(b.mic.isChecked())

    def test_tray_fallback_and_navigation(self):
        self.p.close()
        self.assertTrue(self.p.isMinimized())
        self.c.connection()
        self.assertFalse(self.p.isMinimized())
        self.assertEqual(self.p.views.currentIndex(), 1)
        self.p.home_btn.click()
        self.assertEqual(self.p.views.currentIndex(), 0)
        with patch.object(QMessageBox, "question", return_value=QMessageBox.No):
            QTest.mouseClick(self.p.tiles[1], Qt.LeftButton)
            self.p.begin.click()
            self.assertEqual(self.c.bar.session.mode.currentIndex(), 0)
            self.assertFalse(self.c.bar.mic.isChecked())

    def test_hidden_cancels_pending_capture(self):
        with patch.object(QMessageBox, "question", return_value=QMessageBox.Yes):
            self.c.open_mode(1)
        b = self.c.bar
        with patch.object(b.session, "frame") as frame:
            b.command("راهنمایی کن")
            self.assertTrue(b.session.hidden)
            self.c.park()
            QTest.qWait(300)
            frame.assert_not_called()
            self.assertFalse(b.session.hidden)
            self.assertFalse(b.session.busy)
            self.assertFalse(b.isVisible())

    def test_online_no_duplicate(self):
        w = self.p.cloud
        with (
            patch("cloud_panel.status", return_value=("online", "test")),
            patch("cloud_panel.run_local") as launch,
        ):
            w.start()
            for i in range(60):
                if w.worker is None:
                    break
                QTest.qWait(10)
            self.assertIsNone(w.worker)
            self.assertIn("آنلاین", w.message.text())
            launch.assert_not_called()

    def test_grant_and_exit(self):
        w = self.p.cloud
        w.launch = True
        w.path = self.path / "agent.json"
        w.folder = "test"
        w.apps = {"App": "a"}
        w.roots = ["models"]
        w.web.setChecked(False)
        with (
            patch("cloud_panel.run_local") as launch,
            patch.object(QMessageBox, "exec", return_value=QMessageBox.Yes),
        ):
            w.checked(("offline", "testid"))
            argv, selected = launch.call_args.args
            self.assertEqual(argv[-1], "--panel")
            self.assertEqual(
                selected,
                {
                    "apps": {},
                    "folder": "",
                    "models": ["models"],
                    "draw": False,
                    "checks": True,
                    "navigate": False,
                    "device": "testid",
                },
            )
            w.stop()
            launch.return_value.stdin.close.assert_called_once()
            self.assertIsNone(w.proc)


class DeploymentTests(unittest.TestCase):
    def test_roaming_and_local(self):
        with (
            patch("cloud_panel.sys.platform", "win32"),
            patch.dict(
                os.environ, {"APPDATA": "/roam", "LOCALAPPDATA": "/local"}, clear=True
            ),
        ):
            self.assertEqual(
                cloud_panel.profiles()[0],
                Path("/roam/NabuCommander/agent-central.json"),
            )
            self.assertIn(
                Path("/local/NabuCommander/agent.json"), cloud_panel.profiles()
            )
        with (
            patch("cloud_panel.sys.platform", "darwin"),
            patch.dict(os.environ, {}, clear=True),
        ):
            self.assertEqual(
                cloud_panel.profiles()[0],
                Path.home()
                / "Library/Application Support/NabuCommander/agent-central.json",
            )

    def test_unrelated_profiles(self):
        with (
            tempfile.TemporaryDirectory() as td,
            patch("cloud_panel.http.client.HTTPSConnection") as call,
        ):
            p = Path(td) / "agent.json"
            p.write_text('{"server":"https://other.invalid"}')
            self.assertEqual(cloud_panel.status(p), ("other", ""))
            call.assert_not_called()

    def test_install_integrity_and_mac_metadata(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            src = d / "src"
            src.mkdir()
            files = {}
            for name in ["nabu_ink.py", "start.py", "commander.svg", "commander.icns"]:
                (src / name).write_bytes(b"test")
                files[name] = hashlib.sha256(b"test").hexdigest()
            (src / "bundle.json").write_text(
                json.dumps(dict(files=files, version=install_panel.VERSION))
            )
            target = d / "test dir's space"
            install_panel.copy_bundle(src, target)
            bundle = install_panel.mac_app(target, d / "apps")
            info = plistlib.loads((bundle / "Contents/Info.plist").read_bytes())
            runner = bundle / "Contents/MacOS" / info["CFBundleExecutable"]
            self.assertIn(".venv/bin/python", runner.read_text())
            self.assertIn("NSMicrophoneUsageDescription", info)
            (src / "start.py").write_bytes(b"corrupted")
            with self.assertRaises(ValueError):
                install_panel.copy_bundle(src, d / "other")
