import io
import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
from PySide6.QtCore import QSettings
from PySide6.QtWidgets import QApplication, QMessageBox

import windows_access as wa


class WindowsAccessTests(unittest.TestCase):
    def setUp(self):
        self.app = QApplication.instance() or QApplication([])
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.enterContext(patch.dict(os.environ, {"LOCALAPPDATA": tmp.name}))
        settings = QSettings(str(self.root / "test.ini"), QSettings.IniFormat)
        self.enterContext(patch.object(wa.loc, "prefs", return_value=settings))
        self.active = self.enterContext(
            patch.object(wa, "interactive", return_value=True)
        )
        self.enterContext(patch.object(wa, "pump"))
        self.actual_launch = wa.launch
        self.launch = self.enterContext(patch.object(wa, "launch"))
        self.proc = self.launch.return_value
        self.page = wa.WindowsAccess()
        self.addCleanup(self.page.deleteLater)
        self.addCleanup(self.page.stop)

    def send(self, key, value=""):
        self.page.events.put((key, value))
        self.page.tick()

    def test_no_automatic_activation(self):
        self.assertFalse(self.page.primary.isEnabled())
        self.page.toggle()
        self.launch.assert_not_called()
        self.page.select_all()
        self.launch.assert_not_called()
        self.page.toggle()
        self.launch.assert_called_once_with(
            {"files": True, "screen": True, "input": True, "apps": True, "display_off": True}
        )
        self.assertFalse(self.page.cards["screen"][0].isEnabled())
        self.page.stop()
        self.proc.stdin.write.assert_called_once_with(b"stop\n")
        self.assertFalse(self.page.timer.isActive())
        new = wa.WindowsAccess()
        self.addCleanup(new.deleteLater)
        self.assertFalse(new.scopes()["display_off"])
        self.assertFalse(any(new.scopes().values()))
        self.assertFalse(any(self.page.scopes().values()))
        self.assertIsNone(new.proc)
        self.launch.assert_called_once()

    def test_manual_selections_survive_preset_and_remain_editable(self):
        self.page.cards["files"][0].setChecked(True)
        self.page.toggle()
        self.page.stop()
        self.page.select.click()
        self.page.cards["input"][0].setChecked(False)
        self.page.toggle()
        self.assertFalse(self.launch.call_args.args[0]["input"])
        self.send("unconfigured")
        self.assertEqual(self.page.phase, "unconfigured")
        self.assertIsNone(self.page.proc)
        new = wa.WindowsAccess()
        self.addCleanup(new.deleteLater)
        self.assertTrue(new.scopes()["files"])
        self.assertEqual(sum(new.scopes().values()), 1)
        self.assertEqual(new.scopes(), self.page.scopes())

    def test_pair_wait_for_cloud_then_lock(self):
        self.page.cards["screen"][0].setChecked(True)
        self.page.toggle()
        self.launch.assert_called_once_with(
            {"files": False, "screen": True, "input": False, "apps": False, "display_off": False}
        )
        self.send("approval", "a" * 10)
        self.proc.stdin.write.assert_not_called()
        self.page.prompt.button(QMessageBox.Yes).click()
        self.proc.stdin.write.assert_called_once_with(b"allow aaaaaaaaaa\n")
        self.send("paired")
        self.assertEqual(self.page.phase, "waiting")
        self.send("heartbeat")
        self.assertEqual(self.page.phase, "live")
        self.active.return_value = False
        self.page.tick()
        self.assertEqual(self.page.phase, "locked")
        self.assertIsNone(self.page.proc)

    def test_monitors_only(self):
        self.page.cards["display_off"][0].setChecked(True)
        self.page.toggle()
        self.assertTrue(self.launch.call_args.args[0]["display_off"])
        self.assertEqual(sum(self.launch.call_args.args[0].values()), 1)
        self.page.stop()
        self.assertFalse(self.page.scopes()["display_off"])

    def test_deny(self):
        self.page.select_all()
        self.page.toggle()
        self.send("approval", "b" * 10)
        self.page.prompt.button(QMessageBox.No).click()
        self.proc.stdin.write.assert_called_once_with(b"stop\n")
        self.assertEqual(self.page.phase, "denied")

    def test_tab_timeout(self):
        self.page.select_all()
        self.page.toggle()
        self.send("heartbeat")
        self.page.last -= 105
        self.page.tick()
        self.assertEqual(self.page.phase, "timeout")
        self.assertIsNone(self.page.proc)

    def test_revoke_profile_only(self):
        p = wa.grant_path()
        p.parent.mkdir(parents=True)
        p.write_text("test")
        sibling = p.with_name("settings.json")
        sibling.write_text("intact")
        self.assertTrue(wa.paired())
        wa.forget()
        self.assertFalse(wa.paired())
        self.assertEqual(sibling.read_text(), "intact")

    def test_launch_uses_existing_core(self):
        core = self.root / "nabu-windows-amd64.exe"
        core.touch()
        p = Mock(stdin=io.BytesIO())
        with (
            patch.object(wa, "binary", return_value=core),
            patch.object(wa.subprocess, "Popen", return_value=p) as create,
        ):
            scopes = {"input": True}
            self.assertIs(self.actual_launch(scopes), p)
            self.assertEqual(create.call_args.args[0], [str(core), "access-panel"])
            self.assertEqual(json.loads(p.stdin.getvalue()), scopes)
