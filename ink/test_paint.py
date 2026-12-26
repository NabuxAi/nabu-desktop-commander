"""Regression coverage for local drawings, voice references and the isolated remote layer."""

import os

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
import tempfile
import unittest
from pathlib import Path
from PySide6.QtCore import QPointF
from PySide6.QtGui import QPainterPath, QImage, QPainterPathStroker
from PySide6.QtWidgets import QApplication
from commands import parse, Command, remote
from nabu_ink import Toolbar
from canvas import freehand

APP = QApplication.instance() or QApplication([])


class DrawTests(unittest.TestCase):
    def setUp(self):
        self.bar = Toolbar()
        self.addCleanup(self.bar.close)
        self.board = next(iter(self.bar.boards.values()))
        self.board.resize(1120, 720)
        self.items = lambda: self.board.items

    def do(self, *commands):
        for command in commands:
            self.assertTrue(self.bar.command(command), command)

    def test_last_star(self):
        self.do("یه ستاره چپ بکش", "یه ستاره راست بکش", "یه دایره بکش")
        target = self.items()[1]
        self.bar.select("yellow")
        self.bar.mic.setChecked(True)
        self.bar.voice.phrase.emit("آخرین ستاره رو رنگ کن")
        self.assertEqual([m.fill for m in self.items()], ["", "yellow", ""])
        self.bar.voice.phrase.emit("حالا فلش بکش به سمتش")
        self.bar.mic.setChecked(False)
        self.assertEqual(len(self.items()), 4)
        a = self.items()[-1]
        self.assertEqual(a.points_at, target.order)
        e = a.path.elementAt(1)
        tip = QPointF(e.x, e.y)
        border = QPainterPathStroker()
        border.setWidth(24)
        self.assertTrue(border.createStroke(target.path).contains(tip))
        self.assertFalse(target.interior.contains(tip))
        self.do("آبی‌ش کن")
        self.assertEqual(self.items()[1].fill, "blue")
        self.do("undo", "undo", "undo")
        self.assertEqual(self.items()[1], target)
        self.do("redo", "redo", "redo")
        self.assertEqual(self.items()[1].fill, "blue")

    def test_missing(self):
        self.do("یه مربع بکش")
        self.assertFalse(self.bar.command("آخرین ستاره رنگ کن"))
        self.assertFalse(self.bar.command("به سمت ستاره فلش بکش"))
        self.assertFalse(self.bar.command("رنگ ستاره رو پاک کن"))
        self.assertFalse(self.bar.command("مربع دوم رو رنگ کن"))
        self.assertEqual(len(self.items()), 1)
        self.do("clear")
        self.assertFalse(self.bar.command("حالا فلش بکش به سمتش"))

    def test_sides_and_order(self):
        self.do(
            "draw a star on the left",
            "draw a star on the right",
            "اولین ستاره رو با رنگ آبی رنگ کن",
            "به سمتش فلش بکش",
        )
        self.assertEqual(self.items()[0].fill, "blue")
        self.assertEqual(self.items()[-1].points_at, self.items()[0].order)
        self.do("ستاره سمت راست رو انتخاب کن", "draw an arrow to it")
        self.assertEqual(self.items()[-1].points_at, self.items()[1].order)
        self.do("ستاره سمت راست رو بنفش کن", "رنگشو پاک کن")
        self.assertEqual([m.fill for m in self.items()[:2]], ["blue", ""])

    def test_between(self):
        self.do(
            "draw a circle on the left",
            "draw a star on the right",
            "از دایره به ستاره فلش بکش",
        )
        path = self.items()[-1].path
        self.assertLess(path.elementAt(0).x, path.elementAt(1).x)
        self.assertFalse(self.bar.command("از قلب به ستاره فلش بکش"))

    def test_multi(self):
        self.do(
            "دایره بکش",
            "دایره بکش",
            "همهٔ دایره‌ها رو سبز کن",
            "فقط دور دایره رو بنفش کن",
        )
        self.assertEqual([m.fill for m in self.items()], ["green", "green"])
        self.assertEqual([m.color for m in self.items()], ["red", "purple"])
        self.do("undo", "undo")
        self.assertFalse(any(m.fill for m in self.items()))

    def test_pick(self):
        self.do("دایره بکش", "ستاره بکش")
        self.bar.select("#0fc3cb")
        self.bar.set_opacity(65)
        self.bar.use_bucket("gradient")
        self.bar.paint_at(self.board, QPointF(560, 360))
        self.assertEqual(self.items()[0].fill, "")
        self.assertTrue(self.items()[1].gradient)
        self.assertEqual(self.items()[1].fill, "#0fc3cb")
        self.assertEqual(self.items()[1].opacity, 65)
        self.do("فقط دور ستاره رو بنفش کن")
        self.assertEqual(self.items()[1].fill, "#0fc3cb")
        self.do("داخل ستاره رو قرمز کن")
        self.assertFalse(self.items()[1].gradient)

    def test_scenes(self):
        for draw, fill, part in [
            ("منظره بکش", "آسمون رو بنفش کن", "sky"),
            ("یه سفینه بکش", "بدنه رو قرمز کن", "body"),
            ("پروانه بکش", "بال پروانه رو بنفش کن", "wing"),
            ("یه منظره حرفه‌ای بکش", "سقف خونه رو نارنجی کن", "roof"),
        ]:
            self.do("clear", draw, fill)
            a = self.items()[0]
            self.assertEqual(a.part, part)
            self.assertIn(part, dict(a.art.changes))
            self.assertFalse(a.area(part).isEmpty())
            self.do("به سمتش فلش بکش")
            self.assertEqual(self.items()[-1].points_at, a.order)
            self.do("رنگشو پاک کن")
            self.assertEqual(self.items()[0].art.changes, ())
        self.do("آب رو سبز کن", "کوه رو زرد کن")
        self.assertEqual(len(self.items()[0].art.changes), 2)
        self.do("undo")
        self.assertEqual(len(self.items()[0].art.changes), 1)
        self.assertEqual(self.items()[0].part, "water")

    def test_local_export(self):
        self.do("یه نقاشی حرفه‌ای بکش")
        self.board.draw(remote("star yellow 100 100 medium pink"), cloud=True)
        self.assertEqual(self.board.remote_items[0].fill, "pink")
        self.assertFalse(self.bar.command("آخرین ستاره رو رنگ کن"))
        with tempfile.TemporaryDirectory() as tmp:
            dst = str(Path(tmp) / "drawing.png")
            self.assertTrue(self.board.export_png(dst))
            img = QImage(dst)
            self.assertEqual(img.width(), 2240)
            self.assertEqual(img.pixelColor(224, 144).alpha(), 0)
            self.assertEqual(img.pixelColor(1120, 720).alpha(), 255)

    def test_freehand(self):
        p = QPainterPath(QPointF(100, 100))
        for xy in [(130, 80), (180, 130), (150, 190), (80, 190)]:
            p.lineTo(*xy)
        self.assertTrue(freehand(p, "yellow", 5).interior.isEmpty())
        p.lineTo(103, 107)
        self.assertFalse(freehand(p, "yellow", 5).interior.isEmpty())

    def test_parser_guards(self):
        for phrase in [
            "نکش",
            "ستاره رو رنگ نکن",
            "فلش و ستاره",
            "داخل ستاره رو پر نکن",
            "به سمتش فلش نکش",
        ]:
            self.assertIsNone(parse(phrase))
        self.assertEqual(parse("فلش بکش"), Command("arrow"))
        self.assertEqual(parse("حالا فلش بکش به سمتش").kind, "point")
        self.assertEqual(parse("یه ستاره براق بکش").gradient, True)
        self.assertEqual(parse("آخرین ستاره رنگ کن").paint, "fill")
