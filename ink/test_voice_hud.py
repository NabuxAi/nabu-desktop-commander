import os

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
import unittest
from unittest.mock import patch
from pathlib import Path
from tempfile import TemporaryDirectory
from PySide6.QtWidgets import QApplication

import models
from nabu_ink import Toolbar
from resident import Resident
from voice_hud import open_target

app = QApplication.instance() or QApplication([])


class VoicePanelTests(unittest.TestCase):
    def setUp(self):
        legacy = patch("desktop_locale.DESKTOP", False)
        legacy.start()
        self.addCleanup(legacy.stop)
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        cache = patch.object(models, "CACHE", Path(tmp.name))
        cache.start()
        self.addCleanup(cache.stop)
        self.r = Resident(Toolbar(), False)
        self.bar = self.r.bar
        self.h = self.r.hud
        self.addCleanup(self.close_all)

    def close_all(self):
        self.r.quitting = True
        self.r.cleanup()
        self.bar.session.keys.stop()
        self.bar.close()
        for w in (self.h, self.r.panel, self.bar, self.r.menu):
            w.hide()
            w.deleteLater()
        app.processEvents()

    def test_launch_and_stop(self):
        with (
            patch.object(self.bar.voice, "start_session") as start,
            patch.object(self.bar.voice, "stop") as stop,
        ):
            self.r.open_voice(False)
            self.assertFalse(self.bar.mic.isChecked())
            self.assertTrue(self.h.isVisible())
            self.assertLess(
                (
                    self.h.frameGeometry().center()
                    - self.h.screen().availableGeometry().center()
                ).manhattanLength(),
                3,
            )
            self.h.toggle.click()
            start.assert_called_once()
            self.bar.voice.active.emit()
            self.assertTrue(self.bar.mic.isChecked())
            self.bar.voice.partial.emit("ستاره بنفش")
            self.assertEqual(self.h.phrase.text(), "ستاره بنفش")
            self.bar.voice.phrase.emit("بالا سمت چپ ستاره بنفش بکش")
            board = self.bar.boards[app.primaryScreen()]
            self.assertEqual(board.items[0][1], "purple")
            self.h.hide()
            stop.assert_called()
            self.bar.voice.phrase.emit("فلش آبی")
            self.assertEqual(len(board.items), 1)
            self.assertFalse(self.bar.mic.isChecked())

    def test_keyboard_toggle(self):
        with (
            patch("pilot_ui.shortcut_state", return_value=(False, True)),
            patch.object(self.bar.voice, "start_session"),
        ):
            self.bar.session.settings["shortcut"] = True
            self.bar.session.poll()
            self.assertTrue(self.h.isVisible() and self.bar.mic.isChecked())
            self.bar.session.poll()
            self.assertTrue(self.bar.mic.isChecked())
            self.bar.session.prev = (False, False)
            self.bar.session.poll()
            self.assertFalse(self.h.isVisible() or self.bar.mic.isChecked())

    def test_exact_open_and_no_input_by_default(self):
        apps = {"Google Chrome": "/Applications/Google Chrome.app"}
        self.assertEqual(open_target("کروم رو باز کن", apps), apps["Google Chrome"])
        self.assertEqual(open_target("ماشین حساب رو باز کن", {}), "calculator")
        for bad in (
            "کروم باز نکن",
            "کروم رو باز کن ;",
            "[unk] کروم باز کن",
            "ترمینال رو باز کن",
            "نابو",
            "open /tmp/a",
        ):
            self.assertIsNone(open_target(bad, apps))
        self.r.open_voice(False)
        self.bar.session.settings["allow_desktop_control"] = False
        with (
            patch.object(self.h, "handoff") as handoff,
            patch("voice_hud.launch_approved", return_value=True) as run,
        ):
            self.h.dispatch("ماشین حساب رو باز کن")
            self.h.dispatch("کلیک کن")
            self.h.dispatch("کروم رو باز نکن")
            self.h.dispatch("تایپ کن سلام")
            run.assert_called_once_with("calculator")
            handoff.assert_not_called()
            self.bar.session.settings["allow_desktop_control"] = True
            self.h.dispatch("تایپ کن سلام")
            handoff.assert_called_once_with(2, "تایپ کن سلام")

    def test_linux_install_link(self):
        import install_panel

        with (
            TemporaryDirectory() as d,
            patch.object(Path, "home", return_value=Path(d)),
        ):
            f = Path(d) / "User Name" / "app"
            link = install_panel.linux_link(f)
            self.assertIn(
                'Exec="' + str(f) + "/.venv/bin/python" + '"', link.read_text()
            )
            self.assertEqual(link, install_panel.linux_link(f))
            with self.assertRaises(ValueError):
                install_panel.linux_link(f / "%u")
