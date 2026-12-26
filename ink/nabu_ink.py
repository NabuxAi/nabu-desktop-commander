"""Nabu Desktop Commander · local pen, Persian speech and opt-in cloud marks."""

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
    QLineEdit,
    QVBoxLayout,
    QHBoxLayout,
    QLabel,
    QFrame,
)
from canvas import Canvas
from commands import COLORS, parse
from voice import Voice
from bridge import Bridge
from pilot_ui import Session

ICONS = {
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
        self.setWindowTitle("Nabu Ink 0.7.0-beta.8 · Nabu Pilot")
        self.setAttribute(Qt.WA_TranslucentBackground)
        self.setStyleSheet(STYLE)
        self.boards, self.swatches = {}, {}
        self.color = "red"
        self.weight = 5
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
        brand.setToolTip(tr('برای حرکت نوار بکش'))
        top.addWidget(brand)
        self.timer_label = QLabel("", objectName="clock")
        top.addWidget(self.timer_label)
        import models
        if models.language_picker():
            from tiny_languages import select_language
            self.asr_button=QPushButton("ASR")
            self.asr_button.setToolTip("TinyASR · Speech language / زبان گفتار")
            self.asr_button.setFixedWidth(47)
            self.asr_button.clicked.connect(lambda:select_language(self))
            top.addWidget(self.asr_button)
        self.note = QLabel()
        self.note.setAlignment(Qt.AlignRight | Qt.AlignVCenter)
        self.note.setMinimumWidth(0)
        self.note.setTextFormat(Qt.PlainText)
        top.addWidget(self.note, 1)
        self.resident = None
        self.panel_button = self.button(
            top, "cursor", tr('پنل نابو'), lambda: self.resident.present(), tr('پنل'), 58
        )
        self.panel_button.hide()
        self.button(top, "close", tr('بستن نوار و قطع صدا'), self.close)
        self.pen = self.button(
            tools, "pen", tr('نقاشی با ماوس'), self.toggle_pen, tr('قلم'), 66, True
        )
        for name, hexcode in COLORS.items():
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
        self.width_button = self.button(
            tools, "width", tr('ضخامت قلم'), self.cycle_width, "5", 46
        )
        tools.addStretch()
        self.back = self.button(tools, "undo", tr('برگرد'), self.undo)
        self.forward = self.button(tools, "redo", tr('دوباره'), lambda: self.undo(True))
        self.button(tools, "clear", tr('پاک کردن همهٔ علامت\u200cها'), self.clear_all)
        self.cloud = self.button(
            tools,
            "cloud",
            tr('پذیرش موقت شکل از عامل نابو'),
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
            tr('بگو'),
            82,
            True,
        )
        self.mic.setObjectName("mic")
        self.entry = QLineEdit()
        self.entry.setAlignment(Qt.AlignRight)
        self.entry.setMaxLength(500)
        self.entry.setPlaceholderText(tr('مثلاً «بالا سمت راست ستاره بکش»  ↵'))
        self.entry.setFixedHeight(37)
        self.entry.returnPressed.connect(self.submit)
        bottom.addWidget(self.entry, 1)
        self.setFixedWidth(486)
        self.voice = Voice(self)
        self.voice.status.connect(self.tell)
        self.voice.error.connect(self.voice_error)
        self.voice.active.connect(self.listening)
        self.voice.phrase.connect(self.spoken)
        self.voice.finished.connect(self.stopped)
        self.countdown = QTimer(self, interval=1000)
        self.last_transcript=""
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
        self.tell(tr('برای نقاشی قلم یا برای فرمان صوتی «بگو» را بزن'))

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
        board.exitPen.connect(self.escape)
        board.historyChanged.connect(lambda: self.history(board))
        board.color, board.width_px = self.color, self.weight
        board.set_pen(self.pen.isChecked())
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
        for key, b in self.swatches.items():
            b.setChecked(key == name)
        for board in self.boards.values():
            board.color = name

    def cycle_width(self):
        self.weight = {5: 9, 9: 3, 3: 5}[self.weight]
        self.width_button.setText(str(self.weight))
        for board in self.boards.values():
            board.width_px = self.weight

    def toggle_pen(self):
        enabled = self.pen.isChecked()
        for board in self.boards.values():
            board.set_pen(enabled)
        self.raise_()
        self.activateWindow()
        self.tell(tr('با راست\u200cکلیک یا Esc به ماوس برگرد') if enabled else tr('ماوس آزاد است'))

    def escape(self):
        self.session.stop()
        self.tell(tr('کار متوقف شد'))
        if self.mic.isChecked():
            self.mic.click()
        if self.pen.isChecked():
            self.pen.click()

    def history(self, board=None):
        if board:
            self.last = board
        self.back.setEnabled(any(c.items for c in self.boards.values()))
        self.forward.setEnabled(any(c.future for c in self.boards.values()))

    def undo(self, redo=False):
        boards = list(self.boards.values())
        if self.last in boards:
            boards.insert(0, self.last)
        for board in boards:
            if board.future if redo else board.items:
                board.undo(redo)
                break

    def clear_all(self):
        for board in self.boards.values():
            board.clear()
        self.tell(tr('علامت\u200cها پاک شدند'))

    def steer(self, unused):
        if self.session.busy or self.session.pending or self.session.watch.isActive():
            self.session.stop(tr('با فرمان جدید ادامه بده'))

    def submit(self):
        if self.command(self.entry.text()):
            self.entry.clear()

    def command(self, text):
        if self.session.mode.currentIndex():
            return self.session.request(text.strip())
        cmd = parse(text)
        if not cmd:
            self.tell(tr('متوجه نشدم. مثلاً بگو «فلش آبی»'))
            return False
        if cmd.kind == "stop":
            if self.mic.isChecked():
                self.mic.click()
        elif cmd.kind == "clear":
            self.clear_all()
        elif cmd.kind in ("undo", "redo"):
            self.undo(cmd.kind == "redo")
        elif cmd.kind in ("pen", "pointer"):
            self.pen.setChecked(cmd.kind == "pen")
            self.toggle_pen()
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
                self.voice.engine=loc.engine(self.session.settings.get("speech","vosk"))
            if self.session.mode.currentIndex() and self.voice.engine == "vosk":
                self.mic.setChecked(False)
                self.tell(tr('در «تنظیم مدل» موتور گفتار را نصب کن'))
                return
            self.voice.fallback = self.session.settings.get("fallback", "")
            self.failed = False
            self.mic.setText(tr('قطع'))
            self.mic.setIcon(icon("stop"))
            self.tell(tr('آماده\u200cسازی…'))
            self.voice.start_session()
        else:
            self.mic.setEnabled(False)
            self.voice.stop()

    def listening(self):
        self.countdown.stop()
        if self.mic.isChecked():
            self.timer_label.setText("● 24/7" if self.voice.continuous.is_set() else "● ∞")
            self.tell(tr("گوش می‌دم    •    ") + self.voice.engine)

    def spoken(self, text):
        if self.mic.isChecked():
            if self.resident and self.resident.hud.isVisible():
                hud=self.resident.hud
                if self.voice.continuous.is_set():
                    from pilot_modes import wake_command
                    text=wake_command(text)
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
                    raw=text.strip()
                    if not self.entry.isModified() and self.entry.text() in ("",self.last_transcript):
                        self.entry.setText(raw)
                        self.last_transcript=raw
                    text = adapt(text,loc.speech_language())
                    if text:
                        chrome=voice_command(text)
                        if chrome and self.resident:
                            self.resident.hud.chrome_command(chrome)
                            return
                        if self.session.mode.currentIndex() and text in ("stop","توقف","گوش نده"):
                            self.escape()
                            return
                if text: self.command(text)

    def voice_error(self, message):
        self.failed = True
        self.tell(message)

    def stopped(self):
        self.countdown.stop()
        self.timer_label.clear()
        self.mic.setText(tr('بگو'))
        self.mic.setIcon(icon("mic"))
        self.mic.setEnabled(True)
        self.mic.setChecked(False)
        if not self.failed:
            self.tell(tr('میکروفون خاموش است'))

    def cloud_changed(self):
        if self.cloud.isChecked():
            try:
                self.bridge.enable()
                self.tell(tr('علامت\u200cگذاری از راه دور فعال شد'))
                return
            except OSError:
                self.cloud.setChecked(False)
                self.tell(tr('پوشهٔ خصوصی نابو در دسترس نیست'))
                return
        self.bridge.disable()
        self.disconnected()

    def disconnected(self):
        self.cloud.setChecked(False)
        for board in self.boards.values():
            board.clear(cloud=True)
        self.tell(tr('علامت\u200cگذاری از راه دور خاموش است'))

    def receive(self, cmd):
        board = self.boards.get(QApplication.primaryScreen())
        if not self.cloud.isChecked() or not board:
            return False
        if cmd.kind == "clear":
            for b in self.boards.values():
                b.clear(cloud=True)
        else:
            board.draw(cmd, cloud=True)
        self.tell(tr('یک فرمان رسم از نابو رسید'))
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
