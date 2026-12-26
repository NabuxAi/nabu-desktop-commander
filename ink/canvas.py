"""One logical-coordinate, transparent drawing surface per desktop screen."""

import math
from PySide6.QtCore import Qt, QPointF, Signal, QTimer, QRectF
from PySide6.QtGui import QColor, QPainterPath, QPainter, QPen, QTransform
from PySide6.QtWidgets import QWidget
from commands import COLORS, SIZES


def shape_path(name):
    # Coordinates in [-50,50]. Arrow tip is anchored to the requested position.
    path = QPainterPath()

    def line(*points):
        path.moveTo(*points[0])
        for point in points[1:]:
            path.lineTo(*point)

    def radial(angle, r):
        theta = math.radians(angle)
        return r * math.cos(theta), r * math.sin(theta)

    if name == "circle":
        path.addEllipse(QPointF(), 47, 47)
    elif name == "box":
        path.addRoundedRect(QRectF(-46, -40, 92, 80), 6, 6)
    elif name == "arrow":
        line((-75, 62), (0, 0), (-31, 3))
        line((0, 0), (-8, 30))
    elif name == "line":
        line((-48, 0), (48, 0))
    elif name == "heart":
        path.moveTo(0, 43)
        path.cubicTo(-10, 33, -47, 9, -47, -16)
        path.cubicTo(-47, -43, -15, -52, 0, -25)
        path.cubicTo(15, -52, 47, -43, 47, -16)
        path.cubicTo(47, 9, 10, 33, 0, 43)
    elif name == "star":
        line(*(radial(i * 36 - 90, 49 if i % 2 == 0 else 21) for i in range(10)))
        path.closeSubpath()
    elif name == "house":
        line((-48, -3), (0, -45), (48, -3))
        line((-38, -11), (-38, 42), (38, 42), (38, -11))
        line((-10, 42), (-10, 10), (10, 10), (10, 42))
        path.addRect(QRectF(16, -6, 12, 12))
        path.addRect(QRectF(-28, -6, 12, 12))
        line((19, -29), (19, -41), (30, -41), (30, -19))
    elif name == "sun":
        path.addEllipse(QPointF(), 28, 28)
        for a in range(0, 360, 30):
            line(radial(a, 37), radial(a, 48))
    elif name == "alien":
        path.moveTo(0, -33)
        path.cubicTo(58,-33,40,10,13,35)
        path.quadTo(0,48,-13,35)
        path.cubicTo(-40,10,-58,-33,0,-33)
        for side in (-1,1):
            line((side*18,-30),(side*26,-42))
            path.addEllipse(QPointF(side*28,-45),3,3)
            path.moveTo(side*7,13)
            path.quadTo(side*7,-4,side*27,-7)
            path.quadTo(side*25,11,side*7,13)
        path.moveTo(-6,25)
        path.quadTo(0,29,6,25)
    elif name == "smile":
        path.addEllipse(QPointF(), 47, 47)
        for x in (-16, 16):
            line((x, -17), (x, -9))
        path.moveTo(-22, 11)
        path.cubicTo(-13, 30, 13, 30, 22, 11)
    elif name == "flower":
        path.addEllipse(QPointF(0, -15), 10, 10)
        for i in range(6):
            x, y = radial(i * 60, 21)
            path.addEllipse(QPointF(x, y - 15), 10, 10)
        line((0, 13), (0, 47))
        for side in (-1, 1):
            path.moveTo(0, 38)
            path.quadTo(6 * side, 19, 23 * side, 20)
            path.quadTo(17 * side, 37, 0, 38)
    elif name == "tree":
        line(
            (0, -48),
            (26, -15),
            (15, -15),
            (34, 8),
            (21, 8),
            (42, 31),
            (8, 31),
            (8, 47),
            (-8, 47),
            (-8, 31),
            (-42, 31),
            (-21, 8),
            (-34, 8),
            (-15, -15),
            (-26, -15),
        )
        path.closeSubpath()
    else:
        raise ValueError(name)
    return path


def positioned(cmd, w, h, point=None):
    extent = min(w, h) * SIZES[cmd.size]
    x, y = (point.x(), point.y()) if point is not None else (cmd.x * w, cmd.y * h)
    transform = QTransform()
    if cmd.kind == "arrow":
        transform.translate(x, y)
        transform.scale(-1 if x < extent else 1, -1 if y > h - extent else 1)
    else:
        margin = extent / 2 + 3
        transform.translate(min(max(x, margin), w - margin), min(max(y, margin), h - margin))
    transform.scale(extent / 100, extent / 100)
    return transform.map(shape_path(cmd.kind))


class Canvas(QWidget):
    exitPen = Signal()
    historyChanged = Signal()

    def __init__(self, screen):
        super().__init__(
            None,
            Qt.Tool
            | Qt.FramelessWindowHint
            | Qt.WindowStaysOnTopHint
            | Qt.WindowTransparentForInput
            | Qt.NoDropShadowWindowHint,
        )
        self.setAttribute(Qt.WA_TranslucentBackground)
        self.setAttribute(Qt.WA_ShowWithoutActivating)
        self.setScreen(screen)
        self.setGeometry(screen.geometry())
        screen.geometryChanged.connect(self.setGeometry)
        self.hint = None
        self.pen = False
        self.color = "red"
        self.width_px = 5
        self.items, self.future, self.live = [], [], None
        self.remote_items = []
        self.setCursor(Qt.CrossCursor)
        self.show()

    def set_pen(self, enabled):
        if self.pen == enabled:
            return
        self.finish()
        self.pen = enabled
        self.setWindowFlag(Qt.WindowTransparentForInput, not enabled)
        self.show()
        if enabled:
            self.activateWindow()
        self.update()

    def add(self, item):
        self.items.append(item)
        self.items = self.items[-200:]
        self.future.clear()
        self.historyChanged.emit()
        self.update()

    def draw(self, cmd, point=None, cloud=False):
        path = positioned(cmd, self.width(), self.height(), point)
        item = (path, cmd.color or self.color, self.width_px)
        if cloud:
            self.remote_items = (self.remote_items + [item])[-16:]
            QTimer.singleShot(60000, self, lambda: self.expire(item))
            self.update()
        else:
            self.add(item)

    def mark(self, cmd):
        self.hint = (positioned(cmd, self.width(), self.height()), cmd.color, 6)
        self.update()

    def expire(self, item):
        self.remote_items = [obj for obj in self.remote_items if obj is not item]
        self.update()

    def undo(self, redo=False):
        source, target = (self.future, self.items) if redo else (self.items, self.future)
        if source:
            target.append(source.pop())
            self.historyChanged.emit()
            self.update()

    def clear(self, cloud=False):
        if not cloud:
            self.live = None
            self.items.clear()
            self.future.clear()
        self.remote_items.clear()
        self.historyChanged.emit()
        self.update()

    def mousePressEvent(self, event):
        if event.button() == Qt.RightButton:
            self.exitPen.emit()
        elif self.pen and event.button() == Qt.LeftButton:
            path = QPainterPath(event.position())
            path.lineTo(event.position() + QPointF(0.05, 0.05))
            self.live = path, self.color, self.width_px
            self.update()

    def mouseMoveEvent(self, event):
        if self.live and event.buttons() & Qt.LeftButton:
            p = self.live[0]
            if (
                p.elementCount() < 8192
                and (p.currentPosition() - event.position()).manhattanLength() > 1
            ):
                p.lineTo(event.position())
                self.update()

    def mouseReleaseEvent(self, event):
        if self.live and event.button() == Qt.LeftButton:
            self.live[0].lineTo(event.position())
            self.finish()

    def finish(self):
        if self.live:
            item, self.live = self.live, None
            self.add(item)

    def keyPressEvent(self, event):
        if event.key() == Qt.Key_Escape:
            self.exitPen.emit()
        elif event.key() == Qt.Key_Z and event.modifiers() & Qt.ControlModifier:
            self.undo(bool(event.modifiers() & Qt.ShiftModifier))
        else:
            super().keyPressEvent(event)

    def paintEvent(self, event):
        p = QPainter(self)
        p.setRenderHint(QPainter.Antialiasing)
        # A zero-alpha window has no hit-test area on Windows.
        if self.pen:
            p.fillRect(self.rect(), QColor(0, 0, 0, 1))
        for path, color, width in (
            self.items
            + self.remote_items
            + ([self.hint] if self.hint else [])
            + ([self.live] if self.live else [])
        ):
            for ink, weight in [(QColor(15, 21, 35, 110), width + 2.8), (QColor(COLORS[color]), width)]:
                p.setPen(QPen(ink, weight, Qt.SolidLine, Qt.RoundCap, Qt.RoundJoin))
                p.drawPath(path)
        p.end()
