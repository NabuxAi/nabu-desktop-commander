"""Run from ink with python -m unittest -v. No display or mic required."""

import os

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
import tempfile
import unittest
from pathlib import Path
from PySide6.QtWidgets import QApplication
from PySide6.QtCore import Qt, QPoint, QPointF
from PySide6.QtTest import QTest
from nabu_ink import Toolbar
from commands import parse, remote, SHAPES, Command
from canvas import positioned

APP = QApplication.instance() or QApplication([])


class Commands(unittest.TestCase):
    def test_farsi(self):
        self.assertEqual(
            parse("بالا سمت راست یه دایره‌ بزرگ قرمز بکش"), Command("circle", "red", 0.8, 0.2, "large")
        )
        self.assertEqual(parse("دور ماوس حلقه آبی بکش"), Command("circle", "blue", cursor=True))
        self.assertEqual(parse("دور موس خط بکش").kind, "circle")
        self.assertEqual(parse("مربع كوچيك زرد پايين چپ"), Command("box", "yellow", 0.2, 0.8, "small"))
        self.assertEqual(parse("گوش نده").kind, "stop")
        self.assertEqual(parse("پاک کن").kind, "clear")
        self.assertEqual(parse("پاکسازی").kind, "clear")
        self.assertEqual(parse("برگرد").kind, "undo")
        self.assertEqual(parse("draw a blue arrow here"), Command("arrow", "blue", cursor=True))

    def test_unclear(self):
        for phrase in [
            "قلب نکش",
            "چپ راست فلش",
            "ستاره آبی سبز",
            "پاک رو",
            "سلام",
            "پاک نکن",
            "فلش و ستاره",
            "ماشین حساب باز کن",
        ]:
            self.assertIsNone(parse(phrase), phrase)

    def test_alien(self):
        self.assertEqual(parse("یک ادم فضایی").kind,"alien")
        self.assertEqual(parse("یه آدم فضایی سبز بکش").color,"green")
        self.assertIsNone(parse("آدم فضایی نکش"))

    def test_remote(self):
        for name in SHAPES:
            c = remote(name + " white 800 200 medium")
            self.assertEqual(c, Command(name, "white", 0.8, 0.2))
            bounds = positioned(c, 1366, 768).boundingRect()
            self.assertGreater(bounds.width(), 0)
            self.assertGreater(bounds.left(), 920)
            self.assertLess(bounds.bottom(), 270)
        for bad in [
            "clear all",
            "mic on",
            "star red 1001 200 small",
            "circle blue 80 080 medium",
            "پنجره",
        ]:
            self.assertIsNone(remote(bad))

    def test_anchor(self):
        point = QPointF(476, 367)
        self.assertEqual(positioned(parse("دور موس"), 1200, 800, point).boundingRect().center(), point)


class Overlay(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.window = Toolbar()
        self.addCleanup(self.window.close)
        self.window.bridge.root = Path(self.temp.name) / "inbox"
        self.window.bridge.session = self.window.bridge.root / "active"
        self.window.show()
        APP.processEvents()
        self.board = self.window.boards[APP.primaryScreen()]

    def test_draw(self):
        w, b = self.window, self.board
        self.assertFalse(w.voice.isRunning())
        self.assertFalse(w.bridge.timer.isActive())
        self.assertTrue(b.windowFlags() & Qt.WindowTransparentForInput)
        w.pen.click()
        self.assertFalse(b.windowFlags() & Qt.WindowTransparentForInput)
        QTest.mousePress(b, Qt.LeftButton, pos=QPoint(120, 200))
        QTest.mouseMove(b, QPoint(175, 230))
        QTest.mouseRelease(b, Qt.LeftButton, pos=QPoint(240, 250))
        self.assertEqual(len(b.items), 1)
        self.assertEqual(b.items[0][0].currentPosition(), QPointF(240, 250))
        self.assertGreater(b.grab().toImage().pixelColor(120, 200).alpha(), 200)
        QTest.mouseClick(b, Qt.RightButton)
        self.assertTrue(b.windowFlags() & Qt.WindowTransparentForInput)
        self.assertFalse(b.pen)
        w.back.click()
        self.assertEqual(b.items, [])
        w.forward.click()
        self.assertEqual(len(b.items), 1)
        w.entry.setText("قلب بنفش")
        QTest.keyClick(w.entry, Qt.Key_Return)
        self.assertEqual(b.items[-1][1], "purple")
        w.command("پاک کن")
        self.assertFalse(b.items)
        self.assertFalse(b.future)

    def test_remote_session(self):
        w, b = self.window, self.board
        self.assertFalse(w.receive(remote("clear")))
        w.command("دایره سبز")
        w.cloud.click()
        self.assertTrue(w.bridge.owns_session())

        def send(text):
            base = w.bridge.root / (w.bridge.nonce + "-" + "f" * 32)
            base.with_suffix(".ink").write_text(text, encoding="ascii")
            w.bridge.poll()
            ack = base.with_suffix(".ok")
            ok = ack.exists()
            ack.unlink(missing_ok=True)
            return ok

        self.assertFalse(send("mic on"))
        self.assertTrue(send("star yellow 800 200 medium"))
        self.assertEqual(len(b.remote_items), 1)
        self.assertFalse(w.voice.isRunning())
        self.assertTrue(send("clear"))
        self.assertEqual(len(b.items), 1)
        self.assertFalse(b.remote_items)
        self.assertTrue(send("circle green 50 50 small"))
        w.cloud.click()
        self.assertFalse(b.remote_items)
        self.assertFalse(w.bridge.session.exists())
        self.assertFalse(w.receive(remote("clear")))
        self.assertEqual(len(b.items), 1)
