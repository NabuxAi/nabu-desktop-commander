"""Original, editable vector illustrations. Geometry stays local to the Ink overlay."""

from dataclasses import dataclass, replace
from functools import lru_cache
import math
import random
from PySide6.QtCore import Qt, QPointF, QRectF
from PySide6.QtGui import (
    QPainterPath,
    QTransform,
    QPen,
    QBrush,
    QColor,
    QLinearGradient,
)


def path(*points, closed=True):
    p = QPainterPath(QPointF(*points[0]))
    for v in points[1:]:
        if len(v) == 2:
            p.lineTo(*v)
        elif len(v) == 4:
            p.quadTo(*v)
        else:
            p.cubicTo(*v)
    if closed:
        p.closeSubpath()
    return p


def oval(x, y, w, h=None):
    p = QPainterPath()
    p.addEllipse(QPointF(x, y), w, h if h is not None else w)
    return p


def box(x, y, w, h, r=0):
    p = QPainterPath()
    p.addRoundedRect(QRectF(x, y, w, h), r, r)
    return p


def star(x, y, r):
    return path(
        *[
            (
                x + math.sin(i * math.pi / 4) * r * (1 if i % 2 == 0 else 0.27),
                y - math.cos(i * math.pi / 4) * r * (1 if i % 2 == 0 else 0.27),
            )
            for i in range(8)
        ]
    )


def tint(hexcolor, override):
    base = QColor(hexcolor)
    if not override:
        return base
    c = QColor(override)
    # Preserve the shading within each object when the palette changes.
    v = c.lightnessF() + (base.lightnessF() - 0.5) * 0.67
    return QColor.fromHslF(
        max(0, c.hslHueF()), c.hslSaturationF(), max(0.08, min(0.96, v))
    )


def brush(rect, palette, override=None):
    if isinstance(palette, str):
        return QBrush(tint(palette, override))
    g = QLinearGradient(rect.topLeft(), rect.bottomLeft())
    for i, val in enumerate(palette):
        g.setColorAt(i / (len(palette) - 1), tint(val, override))
    return QBrush(g)


class Illustration:
    def __init__(self, w, h, main):
        self.w, self.h, self.main = w, h, main
        self.layers = []
        self.areas = {}
        self.clip = box(0, 0, w, h, 32)

    def add(self, part, p, ink, width=0, alpha=1, *, base=True):
        self.layers.append((part, p, ink, width, alpha))
        if part and base and not width:
            area = self.areas.setdefault(part, QPainterPath())
            area.setFillRule(Qt.WindingFill)
            area.addPath(p)

    def paint(self, p, overrides):
        p.save()
        p.setClipPath(self.clip, Qt.IntersectClip)
        for part, shape, ink, width, alpha in self.layers:
            color, opacity = overrides.get(part, (None, 100))
            p.setOpacity(alpha * opacity / 100)
            b = brush(shape.boundingRect(), ink, color)
            if width:
                p.strokePath(
                    shape, QPen(b, width, Qt.SolidLine, Qt.RoundCap, Qt.RoundJoin)
                )
            else:
                p.fillPath(shape, b)
        p.restore()


@dataclass(frozen=True)
class Artwork:
    figure: Illustration
    transform: QTransform
    changes: tuple = ()
    active: str = ""

    def area(self, part=""):
        f = self.figure
        region = f.areas.get(part) if part else f.clip
        if region is None:
            return QPainterPath()
        return self.transform.map(
            region.intersected(f.clip)
            if part and not f.clip.boundingRect().contains(region.boundingRect())
            else region
        )

    def pick(self, point):
        local = self.transform.inverted()[0].map(point)
        if self.figure.clip.contains(local):
            for part, shape, _, width, _ in reversed(self.figure.layers):
                if part and not width and shape.contains(local):
                    return part
        return ""

    def edit(self, part, action, color, opacity):
        part = part or self.active or self.figure.main
        mods = dict(self.changes)
        if action == "erase":
            mods.pop(part, None)
        else:
            mods[part] = (color.name(), opacity)
        return replace(self, changes=tuple(mods.items()), active=part)

    def draw(self, p):
        p.save()
        p.setTransform(self.transform, True)
        self.figure.paint(p, dict(self.changes))
        p.restore()


def landscape():
    a = Illustration(1000, 680, "sky")
    add = a.add
    rand = random.Random(41)
    add(
        "sky",
        a.clip,
        (
            "#272458",
            "#83548d",
            "#ef836c",
            "#ffbd79",
            "#ffe4a6",
            "#617095",
            "#343877",
            "#121f45",
        ),
    )
    for i in range(70):
        x = rand.uniform(0, 1000)
        y = rand.uniform(5, 147)
        add(
            "",
            oval(x, y, rand.uniform(0.45, 1.5)),
            "#ffe1bd",
            alpha=rand.uniform(0.25, 0.9),
        )
    for x, y, r in [(128, 95, 6), (263, 47, 4), (723, 102, 5), (849, 38, 3)]:
        add("", star(x, y, r), "#ffede0")
    for x, y, w in [
        (55, 144, 252),
        (194, 175, 182),
        (665, 166, 287),
        (808, 129, 173),
        (405, 199, 210),
    ]:
        add(
            "sky",
            path(
                (x, y),
                (x + 0.09 * w, y - 7, x + 0.25 * w, y - 4),
                (x + 0.33 * w, y - 22, x + 0.52 * w, y - 14),
                (x + 0.55 * w, y - 17, x + 0.78 * w, y - 4),
                (x + w, y),
                (x + 0.42 * w, y + 3),
            ),
            "#ffb394",
            alpha=0.45,
            base=False,
        )
    for r in range(163, 88, -7):
        add("", oval(508, 256, r), "#ffbc65", alpha=0.04)
    add("sun", oval(508, 256, 87), ("#fff8cd", "#ffce6c"))
    for i in range(5):
        add("", box(419, 274 + i * 10, 179, 1 + i * 0.6, 1), "#ffb36d", alpha=0.8)
    add(
        "mountain",
        path(
            (0, 255),
            (186, 136),
            (364, 260),
            (418, 220),
            (505, 291),
            (634, 200),
            (672, 223),
            (755, 155),
            (989, 284),
            (1000, 443),
            (0, 430),
        ),
        ("#965686", "#ffad79"),
    )
    add(
        "mountain",
        path(
            (0, 110),
            (116, 221),
            (231, 130),
            (302, 205),
            (352, 211),
            (512, 349),
            (710, 251),
            (816, 114),
            (880, 187),
            (1000, 90),
            (1000, 397),
            (0, 422),
        ),
        ("#493b73", "#ba6177"),
    )
    for points in [
        [
            (116, 221),
            (231, 130),
            (302, 205),
            (352, 211),
            (429, 280),
            (283, 233),
            (248, 190),
            (197, 222),
            (191, 193),
        ],
        [
            (693, 284),
            (816, 114),
            (880, 187),
            (835, 162),
            (847, 199),
            (812, 161),
            (775, 226),
            (764, 214),
        ],
        [(880, 187), (1000, 90), (1000, 115), (947, 148), (914, 176)],
    ]:
        add("mountain", path(*points), ("#ffdfb1", "#eb7b72"), base=False)
    add(
        "mountain",
        path((0, 210), (184, 270, 247, 258, 373, 328), (517, 400), (0, 405)),
        ("#45336c", "#805178"),
    )
    add(
        "mountain",
        path((1000, 184), (900, 246, 820, 255, 708, 298), (506, 392), (1000, 400)),
        ("#4b3265", "#9e5a78"),
    )
    add(
        "water",
        box(0, 367, 1000, 324),
        ("#f7a279", "#bc6b83", "#6f527e", "#383862", "#1c2b50"),
    )
    for i in range(118):
        y = rand.uniform(371, 655)
        x = rand.uniform(30, 959)
        add(
            "",
            box(x, y, rand.uniform(4, 60), rand.uniform(0.6, 2.4), 1),
            "#ffc18d",
            alpha=rand.uniform(0.07, 0.48),
        )
    for i in range(63):
        y = 371 + i * 3.9
        x = rand.gauss(508, 20 + i * 0.65)
        length = rand.uniform(10, 106 - i * 0.8)
        add(
            "",
            box(x - length / 2, y, length, rand.uniform(0.8, 3.6), 1.4),
            "#ffdd8d",
            alpha=0.91 - i * 0.011,
        )

    def pine(x, y, h):
        q = QPainterPath()
        q.setFillRule(Qt.WindingFill)
        q.addRect(QRectF(x - h * 0.023, y - h * 0.62, h * 0.046, h * 0.64))
        for i in range(5):
            w = h * (0.069 + i * 0.025)
            top = y - h * (1 - i * 0.14)
            q.addPath(
                path(
                    (x, top),
                    (x + w, top + h * 0.32),
                    (x + w * 0.36, top + h * 0.29),
                    (x, top + h * 0.36),
                    (x - w, top + h * 0.32),
                )
            )
        return q

    for side in (-1, 1):
        edge = 0 if side < 0 else 1000
        for k, ink in enumerate(("#523961", "#322949", "#191e3e")):
            extent = (466 - k * 82) if side < 0 else (414 - k * 62)
            pts = []
            trees = QPainterPath()
            trees.setFillRule(Qt.WindingFill)
            for i in range(91):
                t = i / 90
                x = edge - side * extent * t
                y = (
                    372
                    + 32 * k
                    - (1 - t) ** 1.18 * (95 + 10 * k)
                    + 9 * math.sin(i * 0.10 + k)
                )
                pts.append((x, y))
                trees.addPath(pine(x, y + 2, rand.uniform(9, 43) * (1.2 - t * 0.82)))
            add("forest", path(*pts, (edge, pts[-1][1] + 6)), ink)
            add("forest", trees, ink, base=False)
    add(
        "forest",
        path((0, 447), (128, 455), (228, 511), (374, 540), (425, 553), (0, 592)),
        ("#313052", "#1f2441"),
    )
    for x, y, h in [
        (22, 532, 262),
        (80, 527, 181),
        (133, 527, 204),
        (183, 530, 117),
        (213, 530, 144),
        (335, 548, 69),
    ]:
        add("forest", pine(x, y, h), "#18203b")
    # Cedar cabin lit by the last light on the shore.
    add(
        "house",
        path((210, 524), (210, 467), (245, 430), (284, 467), (284, 526)),
        ("#d17b48", "#532840"),
    )
    add("house", box(280, 466, 64, 59), ("#873641", "#40213a"))
    add("roof", box(314, 423, 12, 42), "#2a1c37")
    add(
        "roof",
        path(
            (194, 472),
            (244, 419),
            (313, 419),
            (355, 472),
            (279, 472),
            (244, 439),
            (211, 472),
        ),
        ("#31203c", "#141730"),
    )
    add("", path((197, 470), (244, 420), (311, 420), closed=False), "#ffc078", 3)
    for x, y in [(222, 480), (258, 480), (298, 480), (322, 480), (240, 456)]:
        add("window", box(x, y, 12, 17, 1), "#ffe39b")
        add("", box(x + 5, y, 1.7, 17), "#6e3f47")
    add("house", box(239, 493, 14, 31), "#231732")
    for i in range(3):
        add(
            "",
            path(
                (319 + i * 4, 416 - i * 16),
                (
                    317 + i * 5,
                    410 - i * 16,
                    340 + i * 10,
                    407 - i * 16,
                    342 + i * 13,
                    401 - i * 16,
                ),
                closed=False,
            ),
            "#ffbd97",
            3,
            0.37,
        )
    add(
        "forest",
        path((0, 518), (224, 517), (365, 550), (443, 568), (315, 570), (0, 559)),
        "#15182f",
    )
    add(
        "forest",
        path((0, 641), (76, 632), (197, 650), (295, 642), (452, 681), (0, 685)),
        "#111730",
    )
    add(
        "forest",
        path(
            (1000, 453),
            (756, 558),
            (694, 587),
            (598, 608),
            (657, 636),
            (488, 681),
            (1000, 681),
        ),
        "#181b37",
    )
    for x, y, h in [
        (980, 574, 421),
        (910, 542, 265),
        (865, 560, 178),
        (821, 552, 87),
        (804, 570, 133),
        (761, 581, 90),
        (697, 608, 61),
        (12, 682, 332),
        (110, 683, 125),
        (158, 672, 81),
    ]:
        add("forest", pine(x, y, h), "#10152e")
    for x, y, s in [
        (358, 122, 13),
        (386, 109, 8),
        (412, 128, 12),
        (643, 169, 8),
        (665, 161, 6),
    ]:
        add(
            "",
            path(
                (x - s, y - 3),
                (x - 4, y - 4, x, y + 3),
                (x + 4, y - 3, x + s, y - 6),
                closed=False,
            ),
            "#472a52",
            2.6,
        )
    return a


def saucer():
    a = Illustration(900, 700, "body")
    add = a.add
    rand = random.Random(77)
    add("sky", a.clip, ("#080d32", "#392763", "#95528b", "#eba278"))
    for _ in range(148):
        add(
            "",
            oval(rand.uniform(0, 900), rand.uniform(0, 370), rand.uniform(0.5, 1.9)),
            "#fcf2db",
            alpha=rand.uniform(0.26, 0.9),
        )
    for x, y, r in [
        (112, 194, 9),
        (580, 68, 12),
        (776, 262, 9),
        (230, 86, 6),
        (124, 343, 6),
        (54, 68, 8),
    ]:
        add("", star(x, y, r), "#ffdeac")
    tr = QTransform().translate(734, 121).rotate(-24)
    add("planet", tr.map(oval(0, 0, 118, 21)), "#f3b895", 4)
    add("planet", oval(734, 121, 63), ("#ffcf94", "#fc8373", "#902f6a"))
    add(
        "planet",
        tr.map(path((-118, 0), (-118, 30, 118, 30, 118, 0), closed=False)),
        "#ffdfba",
        5,
    )
    for j, col in enumerate(("#8a4777", "#502f63", "#211e48")):
        pts = [(x, 519 + j * 52 + rand.randint(-43, 42)) for x in range(0, 901, 60)]
        add("mountain", path(*pts, (900, 700), (0, 700)), col)
    add(
        "beam",
        path((365, 407), (535, 407), (664, 677), (236, 677)),
        ("#6ffffb", "#97fae6"),
        alpha=0.37,
    )
    for rad in (75, 50, 28):
        add(
            "",
            path(
                (450 - rad, 418),
                (450 + rad, 418),
                (450 + rad * 1.87, 677),
                (450 - rad * 1.87, 677),
            ),
            ("#a5fff1", "#abfce6"),
            alpha=0.14,
        )
    for y in range(485, 659, 50):
        add("", oval(450, y, (y - 390) * 0.5, 13), "#c2ffff", 2, 0.57)
    add("beam", oval(450, 669, 210, 28), "#8cfef4", alpha=0.46)
    add("", oval(450, 668, 153, 15), "#c2ffff", alpha=0.65)
    for _ in range(20):
        add(
            "",
            star(rand.randint(360, 539), rand.randint(470, 652), rand.randint(2, 6)),
            "#e6ffff",
            alpha=0.88,
        )
    add("body", oval(450, 377, 252, 83), ("#624494", "#282257", "#171838"))
    add("body", oval(450, 423, 133, 36), ("#170e38", "#5c4187"))
    add("beam", oval(450, 434, 102, 17), ("#21c8f3", "#c3fff2"))
    add("body", oval(450, 351, 310, 70), ("#9266ab", "#30235f"))
    add("body", oval(450, 340, 310, 59), ("#ffad69", "#e14c68", "#a82367"))
    add("", oval(450, 340, 303, 58), "#ffd59a", 4)
    add("body", oval(450, 318, 267, 58), ("#ffcb82", "#ed5657"))
    add("body", oval(450, 316, 202, 44), ("#461e5b", "#481a55"))
    add(
        "dome",
        path((270, 312), (263, 33, 637, 33, 630, 312), (575, 368, 325, 368, 270, 312)),
        ("#a1fff3", "#49b4dc", "#31528d"),
    )
    add(
        "dome",
        path((281, 290), (284, 65, 616, 65, 619, 290), closed=False),
        "#c9fffb",
        5,
        alpha=0.68,
    )
    add(
        "",
        path((305, 246), (314, 208, 338, 186, 360, 173), closed=False),
        "#f3fffb",
        15,
        0.66,
    )
    for side in (-1, 1):
        add(
            "alien",
            path((450 + side * 32, 209), (450 + side * 46, 177), closed=False),
            "#6aca8c",
            6,
        )
        add("alien", oval(450 + side * 47, 174, 10), ("#e9ff93", "#6dd798"))
    add(
        "alien",
        path(
            (378, 336), (391, 249, 509, 249, 522, 336), (492, 353, 408, 353, 378, 336)
        ),
        ("#9eeb84", "#299da0"),
    )
    add(
        "alien",
        path(
            (450, 187), (577, 187, 537, 303, 450, 311), (363, 303, 323, 187, 450, 187)
        ),
        ("#e4ff8a", "#5cdb9a"),
    )
    for side in (-1, 1):
        tr = QTransform().translate(450 + side * 40, 251).rotate(side * 36)
        add("", tr.map(oval(0, 0, 14, 26)), ("#131b42", "#333978"))
        add("", tr.map(oval(-2, -10, 4)), "#faffff")
        add("", oval(450 + side * 58, 271, 10, 4), "#fdac92", alpha=0.74)
    add("", path((440, 280), (450, 290, 460, 280), closed=False), "#1a4f65", 4)
    for x, y, r in [
        (204, 353, 11),
        (279, 373, 13),
        (371, 386, 14),
        (476, 390, 14),
        (578, 381, 14),
        (664, 364, 12),
        (719, 342, 9),
    ]:
        add("", oval(x, y, r + 4), "#7e295b")
        add("window", oval(x, y, r), ("#fffbd0", "#ffbd59"))
    return a


def garden():
    a = Illustration(850, 700, "wing")
    add = a.add
    rand = random.Random(22)
    add("sky", a.clip, ("#072f36", "#114e50", "#0e3337"))
    for _ in range(88):
        x, y = rand.uniform(0, 850), rand.uniform(0, 700)
        add(
            "",
            oval(x, y, rand.uniform(0.7, 3)),
            "#ffd88b",
            alpha=rand.uniform(0.25, 0.85),
        )
    for x, y, w in [
        (155, 87, 12),
        (425, 66, 8),
        (691, 349, 9),
        (283, 420, 12),
        (766, 95, 9),
        (69, 260, 6),
    ]:
        add("", star(x, y, w), "#ffe8a5")
    for x, y, angle in [
        (27, 632, 8),
        (257, 745, -15),
        (570, 750, 16),
        (792, 638, -7),
        (334, 772, 25),
        (628, 748, -16),
    ]:
        stem = QTransform().translate(x, y).rotate(angle)
        add(
            "leaf",
            stem.map(path((0, 0), (23, -63, -15, -183, 41, -296), closed=False)),
            "#64b387",
            5,
        )
        for i in range(6):
            tr = (
                QTransform(stem)
                .translate(8 + i * i * 0.7, -24 - i * 45)
                .rotate((1 if i % 2 == 0 else -1) * (53 - 2 * i))
            )
            add(
                "leaf",
                tr.map(
                    path(
                        (0, 0), (-45, -24, -22, -81, 0, -115), (11, -84, 46, -31, 0, 0)
                    )
                ),
                ("#80c886", "#186655"),
            )
            add(
                "",
                tr.map(path((0, 0), (-4, -26, 0, -92), closed=False)),
                "#c1df92",
                1.4,
                0.68,
            )
    for x, y, rad in [
        (105, 426, 86),
        (738, 531, 111),
        (383, 643, 94),
        (138, 699, 131),
        (860, 281, 90),
        (540, 738, 72),
        (265, 554, 48),
    ]:
        for layer, count, size in [(0, 10, rad), (1, 8, rad * 0.69)]:
            for i in range(count):
                tr = (
                    QTransform()
                    .translate(x, y)
                    .rotate(i * 360 / count + layer * 18)
                    .scale(size / 100, size / 100)
                )
                add(
                    "petal",
                    tr.map(
                        path(
                            (0, 0),
                            (-69, -93, -4, -121, 0, -93),
                            (13, -120, 67, -81, 0, 0),
                        )
                    ),
                    ("#ffbd84", "#e14962", "#ab2649")
                    if not layer
                    else ("#ffe9b8", "#ff9665", "#e03657"),
                )
                add(
                    "",
                    tr.map(path((0, 0), (8, -32, 0, -78), closed=False)),
                    "#ffd0a0",
                    1,
                    0.6,
                )
        add("flower", oval(x, y, rad * 0.225), ("#ffe295", "#e78532"))
        for i in range(10):
            theta = i * math.pi * 0.2
            add(
                "",
                oval(
                    x + rad * 0.16 * math.cos(theta),
                    y + rad * 0.16 * math.sin(theta),
                    rad * 0.018,
                ),
                "#922449",
            )
    frame = QTransform().translate(419, 295).rotate(-13)
    for side in (-1, 1):
        tr = QTransform(frame).scale(side, 1)

        def wing(geom, color, weight=0, alpha=1, part="wing"):
            add(part, tr.map(geom), color, weight, alpha)

        wing(
            path(
                (0, 0),
                (71, -53, 208, -19, 181, 81),
                (173, 115, 148, 129, 142, 171),
                (111, 135, 93, 174, 51, 122),
                (17, 85, 20, 53, 0, 0),
            ),
            "#151d32",
        )
        wing(
            path((13, 12), (76, -26, 180, -5, 144, 79), (94, 166, 34, 99, 13, 12)),
            ("#61d2c9", "#2e80a6", "#573773"),
        )
        for i in range(3):
            wing(
                path(
                    (8, 7),
                    (55 + i * 22, 50 - i * 7, 61 + i * 35, 127 - 17 * i),
                    closed=False,
                ),
                "#101d36",
                4,
                part="",
            )
        wing(oval(117, 78, 22), "#ffbc58", part="")
        wing(oval(117, 78, 14), "#121d32", part="")
        wing(oval(122, 73, 4), "#fff9d8", part="")
        wing(
            path(
                (0, 18),
                (33, -97, 165, -209, 250, -172),
                (269, -136, 227, -81, 220, -40),
                (200, 66, 55, 31, 0, 18),
            ),
            "#101d31",
        )
        wing(
            path((10, 4), (80, -106, 157, -153, 212, -150), (183, -69, 189, 19, 10, 4)),
            ("#ffe490", "#ff953c", "#df4560"),
        )
        for ex, ey in [(210, -154), (184, -90), (167, -55), (146, -30), (97, 3)]:
            wing(
                path((9, 8), (66, -38, ex - 35, ey - 1, ex, ey), closed=False),
                "#131c36",
                4,
                part="",
            )
        for x, y, r in [
            (226, -158, 7),
            (232, -139, 5),
            (218, -118, 5),
            (207, -94, 7),
            (201, -72, 5),
            (193, -44, 4),
            (182, -17, 6),
            (160, 2, 4),
            (133, 13, 5),
            (159, 86, 4),
            (144, 109, 5),
            (75, 119, 5),
        ]:
            wing(oval(x, y, r), "#fff5c7", part="")
        wing(
            path((4, -38), (4, -82, 37, -102, 48, -89), closed=False),
            "#f8bd6b",
            3,
            part="",
        )
        wing(oval(48, -89, 4), "#ffe09c", part="")
    add("body", frame.map(oval(0, 18, 14, 77)), ("#101929", "#2f3e4a", "#0f1729"))
    add("body", frame.map(oval(0, -45, 15)), "#131932")
    return a


@lru_cache(maxsize=3)
def illustration(name):
    return {"garden": garden, "saucer": saucer, "alpine": landscape}[name]()


def place(name, width, height, cmd):
    f = illustration(name)
    ratio = {"small": 0.36, "medium": 0.62, "large": 0.87}[cmd.size]
    scale = min(width * ratio / f.w, height * ratio / f.h)
    w, h = f.w * scale, f.h * scale
    x = max(10, min(width - w - 10, width * cmd.x - w / 2))
    y = max(10, min(height - h - 10, height * cmd.y - h / 2))
    return Artwork(f, QTransform().translate(x, y).scale(scale, scale))
