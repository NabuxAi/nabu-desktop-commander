"""Nabu Desktop Commander · local pen, Persian speech and opt-in cloud marks."""

import pilot_updates

if __name__ == "__main__":
    pilot_updates.bootstrap()

import desktop_locale as loc
from desktop_locale import tr
import sys
from PySide6.QtCore import Qt, QSize, QTimer
from PySide6.QtGui import QCursor, QIcon, QPainter, QPixmap, QShortcut, QKeySequence
from PySide6.QtSvg import QSvgRenderer
from PySide6.QtWidgets import (
    QApplication,
    QWidget,
    QPushButton,
    QMenu,
    QColorDialog,
    QFileDialog,
    QLineEdit,
    QVBoxLayout,
    QHBoxLayout,
    QLabel,
    QFrame,
)
from canvas import Canvas, ink_color
from commands import COLORS, QUICK_COLORS, COLOR_WORDS, Command, parse
from voice import Voice
from bridge import Bridge
from pilot_ui import Session

ICONS = {
    "fill": '<path d="m5 3 9 9M10 5l8 8-8 8-8-8 8-8ZM3 13h14"/><path d="M20 15c-1 2-2 3-2 4a2 2 0 0 0 4 0c0-1-1-2-2-4Z" fill="currentColor"/>',
    "pen": '<path d="M4 16 16 4q2-2 4 0t0 4L8 20l-5 1zM14 6l4 4"/>',
    "cursor": '<path d="M4 3l16 9-7 1-4 7z"/>',
    "undo": '<path d="M8 5 3 10l5 5m-5-5h11a6 6 0 0 1 0 12"/>',
    "redo": '<path d="m16 5 5 5-5 5m5-5H10a6 6 0 0 0 0 12"/>',
    "mic": '<rect x="9" y="2" width="6" height="13" rx="3"/><path d="M5 10a7 7 0 0 0 14 0m-7 7v5m-4 0h8"/>',
    "stop": '<rect x="6" y="6" width="12" height="12" rx="2" fill="white"/>',
    "clear": '<path d="M4 6h16M9 6V3h6v3M6 6l1 15h10l1-15m-8 4v7m4-7v7"/>',
    "cloud": '<path d="M6 19a5 5 0 1 1 .6-10A6.5 6.5 0 0 1 19 11a4 4 0 0 1 0 8zM9 14l2 2 4-4"/>',
    "close": '<path d="m6 6 12 12M6 18 18 6"/>',
    "width": '<path d="M4 17 18 3q4-1 3 3L7 20q-6 3-3-3Z" fill="currentColor"/>',
}
STYLE = """
QFrame#bar {background:#201341;border:1px solid #794b9c;border-radius:20px;}
QLabel {color:#aabfd5;font-size:13px;background:transparent;}
QLabel#brand {font-size:16px;font-weight:700;color:#ceb6ff;}
QLabel#clock {color:#ff9f9f;font-weight:700;}
QPushButton {border:0;border-radius:10px;color:#dae5f6;background:transparent;
              font-size:13px;font-weight:600;padding:0;}
QPushButton:hover {background:#2a3c51;}
QPushButton:checked {background:#28564f;color:#91ffdd;}
QPushButton#mic {background:#6e37b5;color:white;}
QPushButton#mic:checked {background:#b92d4b;}
QLineEdit {background:#332057;border:1px solid #573982;border-radius:10px;
           color:#f4faff;selection-background-color:#29745e;padding:3px 10px;font-size:14px;}
QLineEdit:focus {border:1px solid #78ddc0;}
QToolTip {background:#162236;color:white;padding:6px;border:1px solid #66928e;}
"""


def icon(key):
    svg = (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" '
        'stroke="#e6f4ff" color="#e6f4ff" stroke-width="1.85" stroke-linecap="round" '
        'stroke-linejoin="round" fill="none">' + ICONS[key] + "</svg>"
    )
    image = QPixmap(48, 48)
    image.fill(Qt.transparent)
    p = QPainter(image)
    QSvgRenderer(svg.encode()).render(p)
    p.end()
    return QIcon(image)


class Grip(QLabel):
    def mousePressEvent(self, event):
        if event.button() == Qt.LeftButton:
            self.window().windowHandle().startSystemMove()


class Toolbar(QWidget):
    def __init__(self):
        super().__init__(None, Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint)
        self.setWindowTitle(f"Nabu Ink {pilot_updates.version()} · Nabu Pilot")
        self.setAttribute(Qt.WA_TranslucentBackground)
        self.setStyleSheet(STYLE)
        self.boards, self.swatches = {}, {}
        self.color = "red"
        self.weight = 5
        self.fill_opacity = 100
        self.bucket_action = "fill"
        self.last = None
        self.failed = False
        self.remaining = 0  # Compatibility with previous toolbar layouts.
        root = QVBoxLayout(self)
        root.setContentsMargins(0, 0, 0, 0)
        panel = QFrame(objectName="bar")
        root.addWidget(panel)
        rows = QVBoxLayout(panel)
        rows.setContentsMargins(12, 8, 12, 10)
        rows.setSpacing(6)
        top, tools, bottom = QHBoxLayout(), QHBoxLayout(), QHBoxLayout()
        for row in (top, tools, bottom):
            row.setSpacing(4)
            rows.addLayout(row)
        brand = Grip("⠿  Nabu Ink", objectName="brand")
        brand.setCursor(Qt.SizeAllCursor)
        brand.setToolTip(tr("برای حرکت نوار بکش"))
        top.addWidget(brand)
        self.timer_label = QLabel("", objectName="clock")
        top.addWidget(self.timer_label)
        import models

        if models.language_picker():
            from tiny_languages import select_language

            self.asr_button = QPushButton("ASR")
            self.asr_button.setToolTip("TinyASR · Speech language / زبان گفتار")
            self.asr_button.setFixedWidth(47)
            self.asr_button.clicked.connect(lambda: select_language(self))
            top.addWidget(self.asr_button)
        self.art_button = QPushButton(tr("طرح") + " ▾")
        self.art_button.setFixedWidth(60)
        self.art_button.setToolTip(tr("طرح‌های رنگی و خروجی"))
        self.art_button.clicked.connect(self.art_menu)
        top.addWidget(self.art_button)
        self.note = QLabel()
        self.note.setAlignment(Qt.AlignRight | Qt.AlignVCenter)
        self.note.setMinimumWidth(0)
        self.note.setTextFormat(Qt.PlainText)
        top.addWidget(self.note, 1)
        self.resident = None
        self.panel_button = self.button(
            top,
            "cursor",
            tr("پنل نابو"),
            lambda: self.resident.present(),
            tr("پنل"),
            58,
        )
        self.panel_button.hide()
        self.button(top, "close", tr("بستن نوار و قطع صدا"), self.close)
        self.pen = self.button(
            tools, "pen", tr("نقاشی با ماوس"), self.toggle_pen, tr("قلم"), 66, True
        )
        pair = QHBoxLayout()
        pair.setSpacing(1)
        tools.addLayout(pair)
        self.bucket = self.button(
            pair, "fill", tr("رنگ کردن شکل با کلیک"), self.toggle_bucket, "", 32, True
        )
        self.bucket.setStyleSheet(
            "QPushButton{background:#372655;border-radius:8px} QPushButton:hover{background:#59417c} QPushButton:checked{background:#057568}"
        )
        self.bucket_menu = self.paint_menu(self.bucket)
        self.bucket_menu.aboutToShow.connect(self.fill_menu)
        self.bucket_options = QPushButton("▾")
        self.bucket_options.setFixedSize(17, 32)
        self.bucket_options.setAccessibleName(tr("رنگ داخل"))
        self.bucket_options.setToolTip(tr("پوشش رنگ"))
        self.bucket_options.setCursor(Qt.PointingHandCursor)
        self.bucket_options.setStyleSheet(
            "QPushButton{font-size:14px;background:#473564;color:white;border-radius:5px} QPushButton:hover{background:#64499a}"
        )
        self.bucket_options.clicked.connect(
            lambda: self.bucket_menu.popup(
                self.bucket.mapToGlobal(self.bucket.rect().bottomLeft())
            )
        )
        pair.addWidget(self.bucket_options)
        for name in QUICK_COLORS:
            hexcode = COLORS[name]
            b = QPushButton()
            b.setFixedSize(26, 26)
            b.setAccessibleName(name)
            b.setCursor(Qt.PointingHandCursor)
            b.setStyleSheet(
                "QPushButton{background:" + hexcode + ";border:4px solid #201341;"
                "border-radius:13px;} QPushButton:checked{border:3px solid #65839e;}"
                "QPushButton:hover{border:2px solid #dae4f0;}"
            )
            b.setCheckable(True)
            b.clicked.connect(lambda _, n=name: self.select(n))
            self.swatches[name] = b
            tools.addWidget(b)
        self.more = QPushButton("+")
        self.more.setFixedSize(26, 26)
        self.more.setCursor(Qt.PointingHandCursor)
        self.more.setAccessibleName(tr("رنگ‌های بیشتر"))
        self.more.setToolTip(tr("رنگ‌های بیشتر"))
        self.more.clicked.connect(self.more_colors)
        tools.addWidget(self.more)
        self.width_button = self.button(
            tools, "width", tr("ضخامت قلم"), self.cycle_width, "5", 46
        )
        tools.addStretch()
        self.back = self.button(tools, "undo", tr("برگرد"), self.undo)
        self.forward = self.button(tools, "redo", tr("دوباره"), lambda: self.undo(True))
        self.button(tools, "clear", tr("پاک کردن همهٔ علامت\u200cها"), self.clear_all)
        self.cloud = self.button(
            tools,
            "cloud",
            tr("پذیرش موقت شکل از عامل نابو"),
            self.cloud_changed,
            "",
            34,
            True,
        )
        self.mic = self.button(
            bottom,
            "mic",
            tr("گوش دادن تا توقف دستی · برای قطع دوباره کلیک کن"),
            self.toggle_voice,
            tr("بگو"),
            82,
            True,
        )
        self.mic.setObjectName("mic")
        self.entry = QLineEdit()
        self.entry.setAlignment(Qt.AlignRight)
        self.entry.setMaxLength(500)
        self.entry.setPlaceholderText(tr("مثلاً «بالا سمت راست ستاره بکش»  ↵"))
        self.entry.setFixedHeight(37)
        self.entry.returnPressed.connect(self.submit)
        bottom.addWidget(self.entry, 1)
        self.setFixedWidth(564)
        self.voice = Voice(self)
        self.voice.status.connect(self.tell)
        self.voice.error.connect(self.voice_error)
        self.voice.active.connect(self.listening)
        self.voice.phrase.connect(self.spoken)
        self.voice.finished.connect(self.stopped)
        self.countdown = QTimer(self, interval=1000)
        self.last_transcript = ""
        self.bridge = Bridge(self, self.receive)
        self.bridge.lost.connect(self.disconnected)
        self.select("red")
        app = QApplication.instance()
        for screen in app.screens():
            self.add_screen(screen)
        app.screenAdded.connect(self.add_screen)
        app.screenRemoved.connect(self.remove_screen)
        for combo, action in [
            ("Esc", self.escape),
            ("Ctrl+Z", self.undo),
            ("Ctrl+Shift+Z", lambda: self.undo(True)),
        ]:
            QShortcut(QKeySequence(combo), self, activated=action)
        self.setAttribute(Qt.WA_ShowWithoutActivating)
        self.session = Session(self, rows)
        self.session.mode.setMinimumWidth(130)
        self.entry.textEdited.connect(self.steer)
        self.history()
        self.adjustSize()
        self.home()
        self.tell(tr("برای نقاشی قلم یا برای فرمان صوتی «بگو» را بزن"))

    def home(self):
        area = QApplication.primaryScreen().availableGeometry()
        self.move(area.center().x() - self.width() // 2, area.top() + 16)

    def button(self, row, key, tip, callback, label="", width=34, check=False):
        b = QPushButton(icon(key), label)
        b.setAccessibleName(tip)
        b.setToolTip(tip)
        b.setIconSize(QSize(19, 19))
        b.setFixedSize(width, 36 if key == "mic" else 32)
        b.setCursor(Qt.PointingHandCursor)
        b.setCheckable(check)
        b.clicked.connect(lambda _: callback())
        row.addWidget(b)
        return b

    def add_screen(self, screen):
        board = Canvas(screen)
        board.exitPen.connect(self.leave_tool)
        board.picked.connect(self.paint_at)
        board.fill_opacity = self.fill_opacity
        board.historyChanged.connect(lambda: self.history(board))
        board.color, board.width_px = self.color, self.weight
        board.set_pen(self.pen.isChecked(), self.bucket.isChecked())
        self.boards[screen] = board
        if self.isVisible():
            self.raise_()

    def remove_screen(self, screen):
        board = self.boards.pop(screen, None)
        if board:
            board.close()
            board.deleteLater()
        self.last = None
        self.history()
        if self.boards:
            self.home()

    def tell(self, message):
        self.note.setText(
            self.note.fontMetrics().elidedText(message, Qt.ElideLeft, 270)
        )
        self.note.setToolTip(message)

    def select(self, name):
        self.color = name
        custom = name not in self.swatches
        bg = ink_color(name).name() if custom else "#392c59"
        fg = "#171324" if custom and ink_color(name).lightnessF() > 0.6 else "#ffffff"
        self.more.setStyleSheet(
            "QPushButton{background:"
            + bg
            + ";color:"
            + fg
            + ";font-size:18px;border-radius:12px;border:2px solid "
            + ("#fff" if custom else "#79619b")
            + ";}"
        )
        for key, b in self.swatches.items():
            b.setChecked(key == name)
        for board in self.boards.values():
            board.color = name

    def paint_menu(self, parent):
        menu = QMenu(parent)
        menu.setStyleSheet(
            "QMenu{background:#1c1531;color:#f6f0ff;padding:5px;border-radius:9px;border:1px solid #6c5390;font-size:14px} QMenu::item{padding:7px 22px;border-radius:6px} QMenu::item:selected{background:#544087} QMenu::separator{background:#514064;height:1px;margin:4px 6px}"
        )
        return menu

    def more_colors(self):
        menu = self.paint_menu(self.more)
        for name in COLORS:
            if name in QUICK_COLORS:
                continue
            swatch = QPixmap(18, 18)
            swatch.fill(ink_color(name))
            label = COLOR_WORDS[name].split()[0] if loc.LANG == "fa" else name.title()
            if loc.LANG == "fa" and name in ("brown", "teal"):
                label += "‌ای"
            menu.addAction(
                QIcon(swatch), label, lambda checked=False, n=name: self.select(n)
            )
        menu.addSeparator()
        menu.addAction(tr("انتخاب رنگ دلخواه"), self.custom_color)
        menu.exec(self.more.mapToGlobal(self.more.rect().bottomLeft()))
        menu.deleteLater()

    def custom_color(self):
        color = QColorDialog.getColor(
            ink_color(self.color), self, tr("انتخاب رنگ دلخواه")
        )
        if color.isValid():
            self.select(color.name())

    def art_menu(self):
        menu = self.paint_menu(self.art_button)
        for label, command in [
            ("غروب کوهستان", "draw a landscape"),
            ("پروانه و گل‌ها", "draw a butterfly"),
            ("سفینهٔ فضایی", "draw a spaceship"),
        ]:
            menu.addAction(
                tr(label), lambda checked=False, c=command: self.insert_art(c)
            )
        menu.addSeparator()
        menu.addAction(tr("ذخیرهٔ نقاشی به صورت PNG…"), self.export_art)
        menu.exec(self.art_button.mapToGlobal(self.art_button.rect().bottomLeft()))
        menu.deleteLater()

    def insert_art(self, text):
        board = self.boards.get(
            QApplication.screenAt(QCursor.pos())
        ) or self.boards.get(QApplication.primaryScreen())
        if board:
            board.draw(parse(text))

    def export_art(self):
        board = self.last
        if not board or not board.items:
            board = next((b for b in self.boards.values() if b.items), None)
        if not board:
            self.tell(tr("شکل مطابق دستور پیدا نشد"))
            return
        filename, _ = QFileDialog.getSaveFileName(
            self, tr("ذخیرهٔ نقاشی به صورت PNG…"), "Nabu-Ink.png", "PNG (*.png)"
        )
        if filename:
            if not filename.lower().endswith(".png"):
                filename += ".png"
            self.tell(
                tr("نقاشی ذخیره شد")
                if board.export_png(filename)
                else tr("ذخیره انجام نشد")
            )

    def fill_menu(self):
        menu = self.bucket_menu
        menu.clear()
        menu.addAction(
            tr("رنگ کردن آخرین شکل"),
            lambda: self.paint_command(Command("paint", paint="fill")),
        )
        menu.addAction(
            tr("حذف رنگ داخل آخرین شکل"),
            lambda: self.paint_command(Command("paint", paint="erase")),
        )
        menu.addSeparator()
        for value in (100, 65, 35):
            item = menu.addAction(tr("پوشش رنگ") + "  " + str(value) + "%")
            item.setCheckable(True)
            item.setChecked(value == self.fill_opacity)
            item.triggered.connect(lambda checked=False, n=value: self.set_opacity(n))
        menu.addSeparator()
        for key, title in [
            ("fill", "رنگ داخل"),
            ("gradient", "رنگ طیفی"),
            ("stroke", "رنگ خط دور"),
            ("erase", "حذف رنگ داخل"),
        ]:
            item = menu.addAction(tr(title))
            item.setCheckable(True)
            item.setChecked(key == self.bucket_action)
            item.triggered.connect(lambda checked=False, n=key: self.use_bucket(n))

    def set_opacity(self, n):
        self.fill_opacity = n
        for board in self.boards.values():
            board.fill_opacity = n
        self.use_bucket("fill")

    def use_bucket(self, action):
        self.bucket_action = action
        self.bucket.setChecked(True)
        self.toggle_bucket()

    def toggle_bucket(self):
        if self.bucket.isChecked():
            self.pen.setChecked(False)
        self.apply_tools()
        self.tell(
            tr(
                {
                    "fill": "روی شکل کلیک کن",
                    "gradient": "روی شکل کلیک کن",
                    "stroke": "روی شکل کلیک کن تا خط دورش رنگ شود",
                    "erase": "روی شکل کلیک کن تا رنگ داخلش پاک شود",
                }[self.bucket_action]
            )
            if self.bucket.isChecked()
            else tr("ماوس آزاد است")
        )

    def leave_tool(self):
        if self.bucket.isChecked():
            self.bucket.click()
        else:
            self.escape()

    def apply_tools(self):
        for board in self.boards.values():
            board.set_pen(self.pen.isChecked(), self.bucket.isChecked())
        self.raise_()
        self.activateWindow()

    def paint_at(self, board, point):
        self.paint_command(
            Command(
                "paint",
                cursor=True,
                paint=self.bucket_action,
                gradient=self.bucket_action == "gradient",
            ),
            board,
            point,
        )

    def paint_command(self, cmd, board=None, point=None):
        if cmd.cursor and board is None:
            pos = QCursor.pos()
            board = self.boards.get(QApplication.screenAt(pos))
            if board:
                point = board.mapFromGlobal(pos)
        boards = [board] if board else list(self.boards.values())
        # A named shape can be targeted through another shape, independent of z-order.
        # Clicks instead use the foremost path containing the pointer.
        targets = [(b, m) for b in boards for m in b.candidates(cmd, point)]
        targets.sort(key=lambda pair: pair[1].order)
        if not targets or cmd.ordinal > len(targets):
            self.tell(tr("شکل مطابق دستور پیدا نشد"))
            return False
        if cmd.ordinal:
            board, selected = targets[cmd.ordinal - 1]
        elif cmd.relative:
            board, selected = max(
                targets, key=lambda pair: pair[1].touched or pair[1].order
            )
        else:
            board, selected = targets[-1]
        if cmd.kind in ("point", "focus"):
            if not board.refer(selected, cmd):
                self.tell(tr("مسیر فلش پیدا نشد"))
                return False
            self.tell(
                "✓  " + tr("فلش رسم شد" if cmd.kind == "point" else "شکل انتخاب شد")
            )
            return True
        marks = [m for b, m in targets if b is board] if cmd.many else [selected]
        board.repaint_marks(marks, cmd, point)
        if cmd.paint == "erase":
            msg = tr("رنگ داخل حذف شد")
        elif cmd.paint == "stroke" or selected.interior.isEmpty():
            msg = tr("خط رنگ شد")
        else:
            msg = tr("داخل شکل رنگ شد")
        self.tell("✓  " + msg + ("  ×" + str(len(marks)) if len(marks) > 1 else ""))
        return True

    def cycle_width(self):
        self.weight = {5: 9, 9: 3, 3: 5}[self.weight]
        self.width_button.setText(str(self.weight))
        for board in self.boards.values():
            board.width_px = self.weight

    def toggle_pen(self):
        enabled = self.pen.isChecked()
        if enabled:
            self.bucket.setChecked(False)
        self.apply_tools()
        self.tell(
            tr("با راست\u200cکلیک یا Esc به ماوس برگرد")
            if enabled
            else tr("ماوس آزاد است")
        )

    def escape(self):
        self.session.stop()
        if self.bucket.isChecked():
            self.bucket.click()
        self.tell(tr("کار متوقف شد"))
        if self.mic.isChecked():
            self.mic.click()
        if self.pen.isChecked():
            self.pen.click()

    def history(self, board=None):
        if board:
            self.last = board
        self.back.setEnabled(any(c.past for c in self.boards.values()))
        self.forward.setEnabled(any(c.future for c in self.boards.values()))

    def undo(self, redo=False):
        pool = [(b.future if redo else b.past, b) for b in self.boards.values()]
        choices = [(history[-1][0], b) for history, b in pool if history]
        if choices:
            _, board = (min if redo else max)(choices, key=lambda p: p[0])
            board.undo(redo)

    def clear_all(self):
        for board in self.boards.values():
            board.clear()
        self.tell(tr("علامت\u200cها پاک شدند"))

    def steer(self, unused):
        if self.session.busy or self.session.pending or self.session.watch.isActive():
            self.session.stop(tr("با فرمان جدید ادامه بده"))

    def submit(self):
        if self.command(self.entry.text()):
            self.entry.clear()

    def command(self, text, spoken=False):
        if self.resident and hasattr(self.resident.hud, "media"):
            from voice_hud import media_request
            request = media_request(text)
            if request:
                self.resident.hud.media.run(request, spoken=spoken)
                return True
        if self.session.mode.currentIndex():
            return self.session.request(text.strip())
        cmd = parse(text)
        if not cmd:
            self.tell(tr("متوجه نشدم. مثلاً بگو «فلش آبی»"))
            return False
        if cmd.kind == "stop":
            if self.mic.isChecked():
                self.mic.click()
        elif cmd.kind == "clear":
            self.clear_all()
        elif cmd.kind in ("undo", "redo"):
            self.undo(cmd.kind == "redo")
        elif cmd.kind in ("pen", "pointer"):
            self.bucket.setChecked(False)
            self.pen.setChecked(cmd.kind == "pen")
            self.toggle_pen()
        elif cmd.kind in ("paint", "point", "focus"):
            return self.paint_command(cmd)
        elif cmd.kind == "color":
            self.select(cmd.color)
        else:
            pos = QCursor.pos()
            screen = QApplication.screenAt(pos) or QApplication.primaryScreen()
            board = self.boards.get(screen)
            if not board:
                return False
            board.draw(cmd, board.mapFromGlobal(pos) if cmd.cursor else None)
            self.tell("✓  " + text)
        return True

    def toggle_voice(self):
        if self.mic.isChecked():
            if loc.DESKTOP:
                self.voice.engine = loc.engine(
                    self.session.settings.get("speech", "vosk")
                )
            if self.session.mode.currentIndex() and self.voice.engine == "vosk":
                self.mic.setChecked(False)
                self.tell(tr("در «تنظیم مدل» موتور گفتار را نصب کن"))
                return
            self.voice.fallback = self.session.settings.get("fallback", "")
            self.failed = False
            self.mic.setText(tr("قطع"))
            self.mic.setIcon(icon("stop"))
            self.tell(tr("آماده\u200cسازی…"))
            self.voice.start_session()
        else:
            self.mic.setEnabled(False)
            self.voice.stop()

    def listening(self):
        self.countdown.stop()
        if self.mic.isChecked():
            self.timer_label.setText(
                "● 24/7" if self.voice.continuous.is_set() else "● ∞"
            )
            self.tell(tr("گوش می‌دم    •    ") + self.voice.engine)

    def spoken(self, text):
        if self.mic.isChecked():
            if self.resident and self.resident.hud.isVisible():
                hud = self.resident.hud
                if self.voice.continuous.is_set():
                    from pilot_modes import wake_command

                    text = wake_command(text)
                    if not text:
                        return
                if loc.DESKTOP:
                    hud.dispatch(text, spoken=True)
                else:
                    hud.dispatch(text)
            else:
                if loc.DESKTOP:
                    from localized_commands import adapt
                    from chrome_link import voice_command

                    raw = text.strip()
                    from voice_hud import media_request
                    if self.resident and hasattr(self.resident.hud, "media") and media_request(raw):
                        self.command(raw, spoken=True)
                        return
                    if not self.entry.isModified() and self.entry.text() in (
                        "",
                        self.last_transcript,
                    ):
                        self.entry.setText(raw)
                        self.last_transcript = raw
                    text = adapt(text, loc.speech_language())
                    if text:
                        chrome = voice_command(text)
                        if chrome and self.resident:
                            self.resident.hud.chrome_command(chrome)
                            return
                        if self.session.mode.currentIndex() and text in (
                            "stop",
                            "توقف",
                            "گوش نده",
                        ):
                            self.escape()
                            return
                if text:
                    self.command(text)

    def voice_error(self, message):
        self.failed = True
        self.tell(message)

    def stopped(self):
        self.countdown.stop()
        self.timer_label.clear()
        self.mic.setText(tr("بگو"))
        self.mic.setIcon(icon("mic"))
        self.mic.setEnabled(True)
        self.mic.setChecked(False)
        if not self.failed:
            self.tell(tr("میکروفون خاموش است"))

    def cloud_changed(self):
        if self.cloud.isChecked():
            try:
                self.bridge.enable()
                self.tell(tr("علامت\u200cگذاری از راه دور فعال شد"))
                return
            except OSError:
                self.cloud.setChecked(False)
                self.tell(tr("پوشهٔ خصوصی نابو در دسترس نیست"))
                return
        self.bridge.disable()
        self.disconnected()

    def disconnected(self):
        self.cloud.setChecked(False)
        for board in self.boards.values():
            board.clear(cloud=True)
        self.tell(tr("علامت\u200cگذاری از راه دور خاموش است"))

    def receive(self, cmd):
        board = self.boards.get(QApplication.primaryScreen())
        if not self.cloud.isChecked() or not board:
            return False
        if cmd.kind == "clear":
            for b in self.boards.values():
                b.clear(cloud=True)
        else:
            board.draw(cmd, cloud=True)
        self.tell(tr("یک فرمان رسم از نابو رسید"))
        return True

    def closeEvent(self, event):
        if self.resident and not self.resident.quitting:
            event.ignore()
            self.resident.park()
            return
        self.session.stop()
        self.bridge.disable()
        self.voice.stop()
        if self.session.threads or not self.voice.wait(350):
            event.ignore()
            self.setEnabled(False)
            QTimer.singleShot(250, self.close)
            return
        for board in self.boards.values():
            board.close()
        event.accept()


if __name__ == "__main__":
    if sys.platform == "win32":
        import ctypes

        ctypes.windll.shell32.SetCurrentProcessExplicitAppUserModelID(
            "NabuxAi.Pilot.Desktop"
        )
    app = QApplication(sys.argv)
    from resident import launch

    app.setApplicationName("Nabu Desktop Commander")
    loc.setup(app)
    sys.exit(launch(app, Toolbar))
