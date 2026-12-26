"""Scalable controls for the Nabu desktop window."""

import desktop_locale as loc
from desktop_locale import tr
from functools import lru_cache
from pathlib import Path

from PySide6.QtCore import Qt, QRectF
from PySide6.QtGui import (
    QColor,
    QPainter,
    QPixmap,
    QIcon,
    QLinearGradient,
    QRadialGradient,
    QPen,
)
from PySide6.QtSvg import QSvgRenderer
from PySide6.QtWidgets import QAbstractButton, QWidget


def pix(svg, side):
    img = QPixmap(side, side)
    img.fill(Qt.transparent)
    p = QPainter(img)
    QSvgRenderer(svg).render(p)
    p.end()
    return img


def brand_icon():
    ic = QIcon()
    raw = (Path(__file__).parent / "commander.svg").read_bytes()
    for n in (16, 22, 32, 48, 64, 128, 256):
        ic.addPixmap(pix(raw, n))
    return ic


SYMBOLS = {
    "home": '<rect x="3" y="3" width="7" height="7" rx="2"/><rect x="14" y="3" width="7" height="7" rx="2"/><rect x="3" y="14" width="7" height="7" rx="2"/><rect x="14" y="14" width="7" height="7" rx="2"/>',
    "model": '<path d="M12 2 3 7v10l9 5 9-5V7zM3 7l9 5 9-5M12 12v10M8 4.5l9 5"/>',
    "search": '<circle cx="10" cy="10" r="7"/><path d="m15.5 15.5 5.5 5.5"/>',
    "cloud": '<path d="M7 19a5 5 0 0 1-1-10 6.2 6.2 0 0 1 12-1 5.6 5.6 0 0 1 0 11Z"/><path d="m9 13 2 2 4-4"/>',
    "quit": '<path d="M12 2v9M6.4 5.5a9 9 0 1 0 11.2 0"/>',
    "voice": '<rect x="9" y="2" width="6" height="13" rx="3"/><path d="M5 10a7 7 0 0 0 14 0m-7 7v5m-4 0h8"/>',
    "hide": '<path d="M3 6h18v13H3zM7 10h10m-6 5h5"/>',
    "close": '<path d="m6 6 12 12M6 18 18 6"/>',
    "min": '<path d="M5 12h14"/>',
    "max": '<rect x="5" y="5" width="14" height="14" rx="1.5"/>',
}


def line(key, color="#f3eaff"):
    return QIcon(
        pix(
            (
                '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="'
                + color
                + '" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">'
                + SYMBOLS[key]
                + "</svg>"
            ).encode(),
            64,
        )
    )


METAL = """<defs>
<linearGradient id="g" x1="0" y1="0" x2="0.8" y2="1"><stop stop-color="#fff"/><stop offset="0.23" stop-color="#c4f9ff"/><stop offset="0.64" stop-color="COLOR"/><stop offset="1" stop-color="#5944de"/></linearGradient>
<linearGradient id="k" x1="0" y1="0" x2="0.9" y2="1"><stop stop-color="#7157f8"/><stop offset="1" stop-color="#180b56"/></linearGradient>
<linearGradient id="w" x1="0" y1="0" x2="0.4" y2="1"><stop stop-color="#fff"/><stop offset="1" stop-color="#c6b8ff"/></linearGradient>
</defs>"""
ILLUSTRATIONS = [
    """<path d="M21 102Q45 88 60 99 T103 102" stroke="url(#g)" stroke-width="7" fill="none" stroke-linecap="round"/>
<g transform="rotate(42 65 59)"><rect x="52" y="8" width="26" height="81" rx="12" fill="#4425a5"/>
<rect x="48" y="5" width="26" height="84" rx="12" fill="url(#g)" stroke="#d3faff" stroke-width="1.4"/>
<path d="M48 25h26v7H48zM48 75h26v7H48z" fill="#4d20b0"/><path d="M49 82H74L61 111Z" fill="url(#w)"/>
<path d="M56 101L61 111l5-10z" fill="#24105c"/><path d="M54 38v27" stroke="#fff" stroke-width="4" stroke-linecap="round" opacity=".7"/></g>
<path d="M28 13Q30 25 42 27Q30 29 28 41Q26 29 14 27Q26 25 28 13" fill="#feffff"/>""",
    """<g transform="rotate(-7 64 60)"><path d="M58 78h14l5 21H51Z" fill="url(#g)"/><rect x="36" y="97" width="56" height="8" rx="4" fill="url(#w)"/>
<rect x="11" y="24" width="106" height="66" rx="12" fill="#3927ae"/><rect x="10" y="19" width="106" height="66" rx="12" fill="url(#g)" stroke="#f2faff" stroke-width="1.4"/><rect x="16" y="25" width="94" height="51" rx="7" fill="url(#k)"/>
<circle cx="63" cy="80" r="2" fill="white"/>
<path d="M48 31Q52 48 69 51Q52 54 48 71Q44 54 27 51Q44 48 48 31" fill="url(#g)"/>
<path d="M78 53L117 77 98 80 93 99Z" fill="url(#w)" stroke="#4932a0" stroke-width="2" stroke-linejoin="round"/></g>""",
    """<g transform="rotate(-12 61 65)"><rect x="28" y="14" width="71" height="99" rx="34" fill="#7a258f"/><rect x="25" y="10" width="71" height="99" rx="34" fill="url(#g)" stroke="#fff1fc" stroke-width="1.3"/>
<path d="M25 57V45A35 35 0 0 1 96 45V57Z" fill="#fff" opacity=".31"/>
<path d="M60 11v44M26 56h69" stroke="#652695" stroke-width="2.5"/>
<rect x="54" y="21" width="13" height="25" rx="6" fill="url(#k)"/><rect x="57" y="24" width="7" height="15" rx="3" fill="#fff"/>
<path d="M72 63L112 88 97 91 109 109 98 116 86 97 77 110Z" fill="url(#w)" stroke="#621d92" stroke-width="2" stroke-linejoin="round"/></g>""",
]
ACCENTS = ["#47efce", "#68caff", "#ff85db"]
TITLES = ['نقاشی روی صفحه', 'راهنمای صفحه', 'کنترل کامپیوتر']
SUB = ['قلم و فرمان صوتی', 'نمایش محل کلیک', 'با تأیید هر گام']


@lru_cache(3)
def illustration(i):
    return pix(
        (
            '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128">'
            + METAL.replace("COLOR", ACCENTS[i])
            + ILLUSTRATIONS[i]
            + "</svg>"
        ).encode(),
        320,
    )


class Tile(QAbstractButton):
    def __init__(self, i):
        super().__init__()
        self.i = i
        self.setCheckable(True)
        self.setAutoExclusive(True)
        self.setCursor(Qt.PointingHandCursor)
        self.setMinimumSize(145, 173)
        self.setAccessibleName(tr(TITLES[i]))
        self.setFocusPolicy(Qt.StrongFocus)

    def paintEvent(self, e):
        p = QPainter(self)
        p.setRenderHints(QPainter.Antialiasing | QPainter.SmoothPixmapTransform)
        r = QRectF(self.rect()).adjusted(3, 6, -3, -4)
        hot = self.isChecked()
        if self.underMouse() or self.hasFocus():
            r.translate(0, -3)
        c = QColor(ACCENTS[self.i])
        g = QLinearGradient(r.topLeft(), r.bottomRight())
        tint = QColor(c)
        tint.setAlpha(90 if hot else 48)
        g.setColorAt(0, tint)
        g.setColorAt(1, QColor(255, 255, 255, 35 if hot else 13))
        p.setPen(
            QPen(
                c if hot else QColor(255, 255, 255, 120 if self.underMouse() else 60),
                1.7 if hot else 1,
            )
        )
        p.setBrush(g)
        p.drawRoundedRect(r, 22, 22)
        size = min(129, int(r.height() - 70), int(r.width() - 12))
        mid = int(r.center().x())
        p.drawPixmap(
            mid - size // 2,
            int(r.y() + (r.height() - size - 58) * 0.5),
            size,
            size,
            illustration(self.i),
        )
        if hot:
            p.setPen(Qt.NoPen)
            p.setBrush(c)
            p.drawEllipse(int(r.left() + 12), int(r.top() + 12), 17, 17)
            p.setPen(QPen(QColor("#261545"), 2, Qt.SolidLine, Qt.RoundCap))
            x, y = int(r.left() + 17), int(r.top() + 21)
            p.drawLine(x, y, x + 2, y + 2)
            p.drawLine(x + 2, y + 2, x + 7, y - 4)
        for txt, sz, dy, color, bold in (
            (tr(TITLES[self.i]), 16, 62, "#ffffff", True),
            (tr(SUB[self.i]), 13, 35, "#e2dbfa", False),
        ):
            f = self.font()
            f.setPixelSize(sz)
            f.setBold(bold)
            p.setFont(f)
            p.setPen(QColor(color))
            p.drawText(
                QRectF(r.x()+10, r.bottom() - dy, r.width()-20, 26), (Qt.AlignAbsolute | Qt.AlignRight | Qt.AlignVCenter) if loc.DESKTOP and loc.rtl() else Qt.AlignCenter, p.fontMetrics().elidedText(txt,Qt.ElideRight,int(r.width()-20))
            )


class Orb(QAbstractButton):
    def __init__(self):
        super().__init__()
        self.setText(tr('شروع'))
        self.setFixedSize(128, 128)
        self.setAccessibleName(tr('شروع حالت انتخابی'))
        self.setCursor(Qt.PointingHandCursor)

    def paintEvent(self, e):
        p = QPainter(self)
        p.setRenderHint(QPainter.Antialiasing)
        p.translate(64, 64)
        scale = (
            0.96
            if self.isDown()
            else 1.045
            if self.underMouse() or self.hasFocus()
            else 1
        )
        p.scale(scale, scale)
        g = QRadialGradient(0, 0, 64)
        g.setColorAt(0.5, QColor("#ef38f7"))
        g.setColorAt(1, QColor(160, 70, 255, 0))
        p.setPen(Qt.NoPen)
        p.setBrush(g)
        p.drawEllipse(-64, -64, 128, 128)
        p.setBrush(QColor(255, 255, 255, 25))
        p.setPen(QPen(QColor("#e7a8ff"), 1))
        p.drawEllipse(-54, -54, 108, 108)
        bg = QLinearGradient(-23, -49, 19, 45)
        for f, c in [
            (0, "#ffa6f5"),
            (0.32, "#e243d7"),
            (0.77, "#9f29c4"),
            (1, "#762dce"),
        ]:
            bg.setColorAt(f, QColor(c))
        p.setPen(QPen(QColor("#ffc4ff"), 1.5))
        p.setBrush(bg)
        p.drawEllipse(-48, -48, 96, 96)
        font = self.font()
        font.setBold(True)
        font.setPixelSize(20)
        p.setFont(font)
        p.setPen(Qt.white)
        p.drawText(QRectF(-46, -25, 92, 50), Qt.AlignCenter, self.text())


class Sky(QWidget):
    def paintEvent(self, e):
        p = QPainter(self)
        p.setRenderHint(QPainter.Antialiasing)
        r = QRectF(self.rect()).adjusted(1, 1, -1, -1)
        g = QLinearGradient(0, 0, self.width(), self.height())
        for i, c in enumerate(
            ["#5c118b", "#390559", "#130b40"]
            if not self.cloud_view
            else ["#16347a", "#142051", "#0b153b"]
        ):
            g.setColorAt(i / 2, QColor(c))
        p.setBrush(g)
        p.setPen(Qt.NoPen)
        p.drawRoundedRect(r, 25, 25)
        for x, y, rad, color in (
            (0.18, 0.23, 0.5, "#276aff" if self.cloud_view else "#6527ef"),
            (0.67, 0.26, 0.53, "#008dcc" if self.cloud_view else "#97089e"),
            (0.28, 0.98, 0.46, "#212692"),
        ):
            glow = QRadialGradient(
                self.width() * x, self.height() * y, self.width() * rad
            )
            c = QColor(color)
            c.setAlpha(155)
            glow.setColorAt(0, c)
            c.setAlpha(0)
            glow.setColorAt(1, c)
            p.setBrush(glow)
            p.drawRoundedRect(r, 25, 25)
        p.setPen(QPen(QColor(240, 232, 255, 80), 1))
        p.setBrush(Qt.NoBrush)
        p.drawRoundedRect(r, 25, 25)
