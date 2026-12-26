import os

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path
import threading
import numpy as np
from PySide6.QtWidgets import QApplication
from PySide6.QtGui import QColor, QImage
from PySide6.QtTest import QTest

import models
import find_models
from pilot_ui import different, simple_task
from nabu_ink import Toolbar

app = QApplication.instance() or QApplication([])


class PlanTest(unittest.TestCase):
    def test_choice(self):
        def choose(os_name, arch, cores, total, ram, gpu, disk, tiny):
            return models.plan(models.Hardware(os_name, arch, cores, total, ram, gpu, disk, tiny))[:2]

        self.assertEqual(choose("Windows", "x64", 2, 4, 0.8, 0, 10, False), ("vosk", ""))
        self.assertEqual(choose("Darwin", "arm64", 8, 8, 5, 0, 30, True), ("tinyasr", "guiowl-2b"))
        self.assertEqual(
            choose("Windows", "x64", 12, 32, 17, 11, 42, False), ("whisper-small", "guiowl-8b")
        )
        self.assertEqual(
            choose("Windows", "x64", 12, 64, 42, 30, 80, False), ("whisper-small", "guiowl-32b")
        )
        self.assertEqual(choose("Darwin", "arm64", 8, 16, 10, 0, 0.3, True), ("vosk", ""))

    def test_names(self):
        with tempfile.TemporaryDirectory() as td:
            f = Path(td)
            (f / "Nabu-Pilot-2b.gguf").touch()
            (f / "unrelated.txt").touch()
            (f / "notes.gguf").touch()
            files, denied, limited = find_models.search([f], threading.Event(), lambda s: None)
            self.assertEqual(files, [str(f / "Nabu-Pilot-2b.gguf")])
            self.assertEqual((denied, limited), (0, False))

    def test_catalog(self):
        for item in models.CATALOG:
            self.assertRegex(item["sha256"], "^[0-9a-f]{64}$")
            self.assertEqual(Path(item["file"]).name, item["file"])
            self.assertGreater(item["size"], 0)

    def test_direct(self):
        self.assertEqual(simple_task("برو پایین", [123, 456])["dy"], 3)
        self.assertEqual(simple_task("تایپ کن سلام", [0, 0])["text"], "سلام")
        self.assertIsNone(simple_task("پاک نکن", [0, 0]))

    def test_changed_screen(self):
        original = np.zeros((80, 128), dtype=np.uint8)
        changed = original.copy()
        changed[38:42, 62:68] = 180
        self.assertTrue(different(original, changed, {"x": 500, "y": 500}))
        self.assertFalse(different(original, changed, {"x": 99, "y": 200}))


class SessionTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        patcher = patch.object(models, "CACHE", Path(self.temp.name))
        patcher.start()
        self.addCleanup(patcher.stop)
        self.w = Toolbar()
        self.w.show()
        self.s = self.w.session
        self.s.settings.update(allow_desktop_control=True, speed=250)
        self.s.mode.blockSignals(True)
        self.s.mode.setCurrentIndex(2)
        self.s.mode.blockSignals(False)
        self.addCleanup(self.w.close)
        self.img = QImage(400, 250, QImage.Format_RGB32)
        self.img.fill(QColor("white"))
        self.s.frame = lambda: self.img
        app.processEvents()

    def test_stop_during_capture(self):
        self.w.command("اسکرول پایین")
        self.w.escape()
        QTest.qWait(300)
        self.assertFalse(self.s.busy)
        self.assertTrue(self.w.isVisible())
        self.assertIsNone(self.s.pending)

    def test_watch_stop_and_change(self):
        import time

        self.s.mode.blockSignals(True)
        self.s.mode.setCurrentIndex(1)
        self.s.mode.blockSignals(False)
        self.s.screen = app.primaryScreen()
        self.s.geometry = self.s.screen.geometry()
        self.s.until = time.monotonic() + 60
        self.s.observe()
        self.img.fill(QColor("black"))
        with patch.object(self.s, "next") as trigger:
            self.s.observe()
            trigger.assert_called_once()
        self.s.watch.start()
        self.s.stop()
        self.assertFalse(self.s.watch.isActive())
        self.assertIsNone(self.s.observed)

    def test_abort_on_change(self):
        self.w.command("اسکرول پایین")
        QTest.qWait(300)
        self.assertTrue(self.s.approve.isEnabled())
        self.img.fill(QColor("black"))
        with patch("pilot_ui.pilot") as mock:
            self.s.approve.click()
            QTest.qWait(330)
            mock.assert_not_called()
            self.assertIn("تغییر", self.s.info.text())

    def test_manual_and_guide(self):
        with patch("pilot_ui.pilot", return_value={"applied": True}) as mock:
            self.w.command("کلیک کن")
            QTest.qWait(300)
            mock.assert_not_called()
            self.s.approve.click()
            QTest.qWait(1050)
            mock.assert_called_once()
            self.assertEqual(len(self.s.history), 1)
            self.s.mode.blockSignals(True)
            self.s.mode.setCurrentIndex(1)
            self.s.mode.blockSignals(False)
            self.w.command("کلیک کن")
            QTest.qWait(300)
            self.assertFalse(self.s.approve.isEnabled())
            mock.assert_called_once()
