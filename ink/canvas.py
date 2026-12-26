"""One logical-coordinate, transparent drawing surface per desktop screen."""

import math
from itertools import count
from typing import NamedTuple
from PySide6.QtCore import Qt, QPointF, Signal, QTimer, QRectF
from PySide6.QtGui import (
    QColor,
    QPainterPath,
    QPainterPathStroker,
    QPainter,
    QPen,
    QTransform,
    QLinearGradient,
    QImage,
)
from PySide6.QtWidgets import QWidget
from commands import COLORS, SIZES


def shape_path(name, interior=False):
    # Coordinates in [-50,50]. Arrow tip is anchored to the requested position.
    path = QPainterPath()

    def line(*points):
        path.moveTo(*points[0])
        for point in points[1:]:
            path.lineTo(*point)

    def radial(angle, r):
        theta = math.radians(angle)
        return r * math.cos(theta), r * math.sin(theta)

    if interior and name in ("line", "arrow"):
        return path
    if interior and name == "house":
        line((-48, -3), (0, -45), (48, -3), (38, -11), (38, 42), (-38, 42), (-38, -11))
        path.closeSubpath()
        line((19, -29), (19, -41), (30, -41), (30, -19))
        path.closeSubpath()
        path.setFillRule(Qt.WindingFill)
        return path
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
        if interior:
            return path
        for a in range(0, 360, 30):
            line(radial(a, 37), radial(a, 48))
    elif name == "alien":
        path.moveTo(0, -33)
        path.cubicTo(58, -33, 40, 10, 13, 35)
        path.quadTo(0, 48, -13, 35)
        path.cubicTo(-40, 10, -58, -33, 0, -33)
        if interior:
            return path
        for side in (-1, 1):
            line((side * 18, -30), (side * 26, -42))
            path.addEllipse(QPointF(side * 28, -45), 3, 3)
            path.moveTo(side * 7, 13)
            path.quadTo(side * 7, -4, side * 27, -7)
            path.quadTo(side * 25, 11, side * 7, 13)
        path.moveTo(-6, 25)
        path.quadTo(0, 29, 6, 25)
    elif name == "smile":
        path.addEllipse(QPointF(), 47, 47)
        if interior:
            return path
        for x in (-16, 16):
            line((x, -17), (x, -9))
        path.moveTo(-22, 11)
        path.cubicTo(-13, 30, 13, 30, 22, 11)
    elif name == "flower":
        path.addEllipse(QPointF(0, -15), 10, 10)
        for i in range(6):
            x, y = radial(i * 60, 21)
            path.addEllipse(QPointF(x, y - 15), 10, 10)
        if not interior:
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


def positioned(cmd, w, h, point=None, interior=False):
    extent = min(w, h) * SIZES[cmd.size]
    x, y = (point.x(), point.y()) if point is not None else (cmd.x * w, cmd.y * h)
    transform = QTransform()
    if cmd.kind == "arrow":
        transform.translate(x, y)
        transform.scale(-1 if x < extent else 1, -1 if y > h - extent else 1)
    else:
        margin = extent / 2 + 3
        transform.translate(
            min(max(x, margin), w - margin), min(max(y, margin), h - margin)
        )
    transform.scale(extent / 100, extent / 100)
    return transform.map(shape_path(cmd.kind, interior))


# Shapes and strokes are immutable once committed. Repainting changes one record
# and keeps the original path, object identity, and stacking order.
sequence = count(1)


class Mark(NamedTuple):
    path: QPainterPath
    color: str
    width: int
    kind: str
    interior: QPainterPath
    order: int
    fill: str = ""
    opacity: int = 100

    touched: int = 0
    points_at: int = 0
    part: str = ""
    gradient: bool = False
    art: object = None

    def area(self, part=""):
        if self.art:
            return self.art.area(part)
        if not self.interior.isEmpty():
            return self.interior
        stroke = QPainterPathStroker()
        stroke.setWidth(self.width + 4)
        return stroke.createStroke(self.path)

    def region(self, cmd, point=None):
        if not self.art:
            return ""
        if cmd.part:
            return cmd.part
        if cmd.target in self.art.figure.areas:
            return cmd.target
        if point is not None:
            return self.art.pick(point)
        return self.part if cmd.relative else ""

    def hit(self, point):
        if self.interior.contains(point):
            return True
        stroke = QPainterPathStroker()
        stroke.setWidth(self.width + 6)
        return stroke.createStroke(self.path).contains(point)

    def painted(self, cmd, color, opacity, point=None):
        part = self.region(cmd, point)
        mark = self._replace(touched=next(sequence), part=part)
        if self.art:
            part = part or self.art.figure.main
            return mark._replace(
                art=self.art.edit(part, cmd.paint, ink_color(color), opacity), part=part
            )
        if cmd.paint == "erase":
            return mark._replace(fill="", gradient=False)
        if cmd.paint == "stroke" or self.interior.isEmpty():
            return mark._replace(color=color)
        return mark._replace(fill=color, opacity=opacity, gradient=cmd.gradient)


def edge(area, unit):
    """Find the first actual contour along a ray approaching from outside."""
    bounds = area.boundingRect()
    mid = bounds.center()
    extent = math.hypot(bounds.width(), bounds.height()) / 2 + 1
    for i in range(math.ceil(extent) + 1):
        pos = mid + unit * (extent - i)
        if area.contains(pos):
            return pos
    return None


def connector(target, part, source, board):
    shape = target.area(part)
    mid = shape.boundingRect().center()
    if source:
        delta = source.area().boundingRect().center() - mid
        if delta.manhattanLength() < 1:
            return None
        angles = [math.atan2(delta.y(), delta.x())]
    else:
        angles = [
            math.radians(a)
            for a in (143, 37, 217, 323, 180, 0, 90, 270, 112, 68, 248, 292)
        ]
    best = None
    frame = QRectF(board.rect()).adjusted(13, 13, -13, -13)
    length = min(240, max(66, min(board.width(), board.height()) * 0.18))
    for angle in angles:
        unit = QPointF(math.cos(angle), math.sin(angle))
        border = edge(shape, unit)
        if border is None:
            continue
        tip = border + unit * (5 + (target.width + board.width_px) / 2)
        if not frame.contains(tip):
            continue
        if source:
            start = edge(source.area(), -unit)
            if start is None:
                continue
            tail = start - unit * (5 + (source.width + board.width_px) / 2)
            if QPointF.dotProduct(tail - tip, unit) < 24:
                continue
        else:
            available = length
            while available >= 30 and not frame.contains(tip + unit * available):
                available -= 6
            if available < 30:
                continue
            tail = tip + unit * available
        # Prefer a clear approach avoiding other drawings and the top toolbar.
        route = QPainterPath(tail)
        route.lineTo(tip)
        score = min(length, math.hypot((tail - tip).x(), (tail - tip).y()))
        for mark in board.items:
            if (
                mark is not target
                and mark is not source
                and mark.path.intersects(route)
            ):
                score -= length
        if tail.y() < 85 and abs(tail.x() - board.width() / 2) < 230:
            score -= length
        if best is None or score > best[0]:
            best = (score, tail, tip, unit)
    if best is None:
        return None
    _, tail, tip, unit = best
    head = min(
        26,
        math.hypot((tail - tip).x(), (tail - tip).y()) * 0.3,
        13 + board.width_px * 1.7,
    )
    n = QPointF(-unit.y(), unit.x()) * (head * 0.55)
    path = QPainterPath(tail)
    path.lineTo(tip)
    path.lineTo(tip + unit * head + n)
    path.moveTo(tip)
    path.lineTo(tip + unit * head - n)
    return path


def ink_color(value):
    return QColor(COLORS.get(value, value))


def freehand(path, color, width):
    fill = QPainterPath()
    bounds = path.boundingRect()
    start = path.pointAtPercent(0)
    gap = (start - path.currentPosition()).manhattanLength()
    if (
        path.elementCount() >= 5
        and min(bounds.width(), bounds.height()) > width * 2
        and gap <= max(14, width * 3)
    ):
        fill = QPainterPath(path)
        fill.closeSubpath()
    return Mark(path, color, width, "freehand", fill, next(sequence))


class Canvas(QWidget):
    exitPen = Signal()
    historyChanged = Signal()
    picked = Signal(object, object)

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
        self.bucket = False
        self.past = []
        self.fill_opacity = 100
        self.color = "red"
        self.width_px = 5
        self.items, self.future, self.live = [], [], None
        self.remote_items = []
        self.setCursor(Qt.CrossCursor)
        self.show()

    def set_pen(self, enabled, bucket=False):
        if self.pen == enabled and self.bucket == bucket:
            return
        self.finish()
        self.pen = enabled
        self.bucket = bucket
        enabled = enabled or bucket
        self.setCursor(Qt.PointingHandCursor if bucket else Qt.CrossCursor)
        self.setWindowFlag(Qt.WindowTransparentForInput, not enabled)
        self.show()
        if enabled:
            self.activateWindow()
        self.update()

    def commit(self, items):
        self.past.append((next(sequence), self.items))
        self.past = self.past[-200:]
        self.items = items[-200:]
        self.future.clear()
        self.historyChanged.emit()
        self.update()

    def add(self, item):
        if not isinstance(item, Mark):
            item = freehand(*item)
        self.commit(self.items + [item])

    def draw(self, cmd, point=None, cloud=False):
        if cmd.kind == "art" and not cloud:
            from artwork import place

            art = place(cmd.target, self.width(), self.height(), cmd)
            if cmd.color:
                art = art.edit(art.figure.main, "fill", ink_color(cmd.color), 100)
            region = art.area()
            self.add(
                Mark(region, self.color, 0, cmd.target, region, next(sequence), art=art)
            )
            return
        path = positioned(cmd, self.width(), self.height(), point)
        interior = positioned(cmd, self.width(), self.height(), point, True)
        color = cmd.color or self.color
        fill = cmd.fill_color or (color if cmd.paint == "fill" else "")
        item = Mark(
            path,
            color,
            self.width_px,
            cmd.kind,
            interior,
            next(sequence),
            fill,
            cmd.opacity or (100 if cloud else self.fill_opacity),
            gradient=cmd.gradient,
        )
        if cloud:
            self.remote_items = (self.remote_items + [item])[-16:]
            QTimer.singleShot(60000, self, lambda: self.expire(item))
            self.update()
        else:
            self.add(item)

    def candidates(self, cmd, point=None):
        for mark in reversed(self.items):
            if mark.points_at and cmd.relative:
                continue
            parts = mark.art.figure.areas if mark.art else {}
            if cmd.part and cmd.part not in parts:
                continue
            if cmd.target and mark.kind != cmd.target and cmd.target not in parts:
                continue
            if cmd.cursor and (point is None or not mark.hit(point)):
                continue
            mid = mark.path.boundingRect().center()
            if cmd.x < 0.5 and mid.x() >= self.width() * 0.4:
                continue
            if cmd.x > 0.5 and mid.x() <= self.width() * 0.6:
                continue
            if cmd.y < 0.5 and mid.y() >= self.height() * 0.4:
                continue
            if cmd.y > 0.5 and mid.y() <= self.height() * 0.6:
                continue
            yield mark

    def repaint_marks(self, selected, cmd, point=None):
        ids = {m.order for m in selected}
        edited = [
            m.painted(
                cmd, cmd.color or self.color, cmd.opacity or self.fill_opacity, point
            )
            if m.order in ids
            else m
            for m in self.items
        ]
        if edited != self.items:
            self.commit(edited)

    def refer(self, target, cmd):
        part = target.region(cmd)
        edited = [
            m._replace(touched=next(sequence), part=part) if m is target else m
            for m in self.items
        ]
        if cmd.kind == "point":
            source = None
            if cmd.origin:
                source = next(
                    (
                        m
                        for m in reversed(self.items)
                        if m is not target and m.kind == cmd.origin
                    ),
                    None,
                )
                if source is None:
                    return False
            path = connector(target, part, source, self)
            if path is None:
                return False
            edited.append(
                Mark(
                    path,
                    cmd.color or self.color,
                    self.width_px,
                    "arrow",
                    QPainterPath(),
                    next(sequence),
                    points_at=target.order,
                )
            )
            self.commit(edited)
        else:
            self.items = edited
            hint = (target.area(part), "teal", 3)
            self.hint = hint
            self.update()

            def end():
                if self.hint is hint:
                    self.hint = None
                    self.update()

            QTimer.singleShot(650, self, end)
        return True

    def mark(self, cmd):
        self.hint = (positioned(cmd, self.width(), self.height()), cmd.color, 6)
        self.update()

    def expire(self, item):
        self.remote_items = [obj for obj in self.remote_items if obj is not item]
        self.update()

    def undo(self, redo=False):
        source, target = (self.future, self.past) if redo else (self.past, self.future)
        if source:
            order, items = source.pop()
            target.append((order, self.items))
            self.items = items
            self.historyChanged.emit()
            self.update()

    def clear(self, cloud=False):
        if not cloud:
            self.live = None
            self.hint = None
            self.items = []
            self.past.clear()
            self.future.clear()
        self.remote_items.clear()
        self.historyChanged.emit()
        self.update()

    def mousePressEvent(self, event):
        if event.button() == Qt.RightButton:
            self.exitPen.emit()
        elif self.bucket and event.button() == Qt.LeftButton:
            self.picked.emit(self, event.position())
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
        if self.pen or self.bucket:
            p.fillRect(self.rect(), QColor(0, 0, 0, 1))
        self.render_marks(
            p,
            self.items
            + self.remote_items
            + ([self.hint] if self.hint else [])
            + ([self.live] if self.live else []),
        )
        p.end()

    def export_png(self, filename):
        # Only the local strokes are saved. Never capture screen content or cloud marks.
        scale = min(
            2,
            8192 / max(self.width(), self.height()),
            math.sqrt(26000000 / (self.width() * self.height())),
        )
        image = QImage(
            round(self.width() * scale),
            round(self.height() * scale),
            QImage.Format_ARGB32_Premultiplied,
        )
        if image.isNull():
            return False
        image.fill(Qt.transparent)
        p = QPainter(image)
        try:
            p.scale(scale, scale)
            p.setRenderHint(QPainter.Antialiasing)
            self.render_marks(p, self.items)
        finally:
            p.end()
        return image.save(filename, "PNG")

    @staticmethod
    def render_marks(p, items):
        for item in items:
            if isinstance(item, Mark) and item.art:
                item.art.draw(p)
                continue
            path, color, width = item[:3]
            if isinstance(item, Mark) and item.fill and not item.interior.isEmpty():
                tint = ink_color(item.fill)
                tint.setAlphaF(item.opacity / 100)
                if item.gradient:
                    rect = item.interior.boundingRect()
                    g = QLinearGradient(rect.topLeft(), rect.bottomRight())
                    g.setColorAt(0, tint.lighter(164))
                    g.setColorAt(0.44, tint.lighter(108))
                    g.setColorAt(1, tint.darker(168))
                    p.fillPath(item.interior, g)
                else:
                    p.fillPath(item.interior, tint)
            for ink, weight in [
                (QColor(15, 21, 35, 110), width + 2.8),
                (ink_color(color), width),
            ]:
                p.setPen(QPen(ink, weight, Qt.SolidLine, Qt.RoundCap, Qt.RoundJoin))
                p.drawPath(path)
