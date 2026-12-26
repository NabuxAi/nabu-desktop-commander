"""Visible local voice session for the resident Pilot. No background recorder."""

from collections import deque
from pathlib import Path
import os
import sys

from PySide6.QtCore import Qt, QTimer, QRectF, QUrl, QProcess, QSettings
from PySide6.QtGui import (
    QCursor,
    QPainter,
    QColor,
    QLinearGradient,
    QShortcut,
    QKeySequence,
    QDesktopServices,
)
from PySide6.QtWidgets import (
    QApplication,
    QWidget,
    QLabel,
    QPushButton,
    QLineEdit,
    QHBoxLayout,
    QVBoxLayout,
    QCheckBox,
)
from commands import normalize, parse
from panel_art import Sky, line


def open_target(text, apps):
    """Only full positive matches. Never pass speech as a path or argument."""
    t = normalize(text)
    if not t or "[unk]" in text or any(c in text for c in "/:\\|;&$()"):
        return None
    targets = {
        "ماشین حساب": "calculator",
        "ماشین حساب ویندوز": "calculator",
        "calculator": "calculator",
        "نابو": "nabu",
        "سایت نابو": "nabu",
    }
    aliases = {
        "Google Chrome": ["کروم", "گوگل کروم"],
        "chrome": ["کروم", "گوگل کروم"],
        "firefox": ["فایرفاکس"],
        "Telegram": ["تلگرام"],
        "Safari": ["سافاری"],
        "Notepad": ["نوت پد", "دفترچه یادداشت"],
    }
    for name, path in apps.items():
        for key in [name] + next(
            (a for n, a in aliases.items() if n.casefold() == name.casefold()), []
        ):
            label = normalize(key)
            if label and label not in targets:
                targets[label] = path
    for name, dest in targets.items():
        if t in (
            name + " باز کن",
            name + " رو باز کن",
            name + " را باز کن",
            name + " اجرا کن",
            "open " + name,
        ):
            return dest
    return None


def launch_approved(item):
    if item == "nabu":
        return QDesktopServices.openUrl(QUrl("https://link.nabuxai.com/connect"))
    if item == "calculator":
        if sys.platform == "win32":
            item = str(Path(os.environ["SystemRoot"]) / "System32/calc.exe")
        elif sys.platform == "darwin":
            item = "/System/Applications/Calculator.app"
        else:
            item = next(
                (
                    p
                    for p in [
                        "/usr/bin/gnome-calculator",
                        "/usr/bin/kcalc",
                        "/usr/bin/xcalc",
                    ]
                    if Path(p).is_file()
                ),
                "",
            )
    p = Path(item)
    if not p.is_absolute() or p.is_symlink():
        return False
    if sys.platform == "darwin":
        return (
            p.is_dir()
            and p.suffix == ".app"
            and QDesktopServices.openUrl(QUrl.fromLocalFile(str(p)))
        )
    if (
        not p.is_file()
        or (sys.platform == "win32" and p.suffix.lower() != ".exe")
        or (sys.platform == "linux" and not os.access(p, os.X_OK))
    ):
        return False
    return QProcess.startDetached(str(p), [])[0]


class Levels(QWidget):
    def __init__(self):
        super().__init__()
        self.setFixedHeight(52)
        self.setAccessibleName("شدت صدای میکروفون")
        self.samples = deque([0.0] * 47, maxlen=47)

    def push(self, level):
        self.samples.append(max(0.0, min(1.0, level)))
        self.update()

    def reset(self):
        self.samples = deque([0.0] * 47, maxlen=47)
        self.update()

    def paintEvent(self, event):
        p = QPainter(self)
        p.setRenderHint(QPainter.Antialiasing)
        g = QLinearGradient(0, 0, self.width(), 0)
        for i, c in enumerate(["#69f3ff", "#beb1ff", "#ffa5ee", "#8ef7ff"]):
            g.setColorAt(i / 3, QColor(c))
        p.setBrush(g)
        p.setPen(Qt.NoPen)
        step = self.width() / len(self.samples)
        for i, s in enumerate(self.samples):
            h = 4 + 44 * s**0.65
            p.drawRoundedRect(
                QRectF((i + 0.5) * step - 2.3, 26 - h / 2, 4.6, h), 2.3, 2.3
            )


class VoiceHUD(Sky):
    def __init__(self, ctl):
        super().__init__(
            None, Qt.Window | Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint
        )
        self.ctl = ctl
        self.bar = ctl.bar
        self.cloud_view = True
        self.pref = QSettings("NabuxAi", "NabuPilot")
        self.intent = 0
        self.transfer = None
        self.setWindowTitle("Nabu Pilot · Voice")
        self.setAttribute(Qt.WA_TranslucentBackground)
        self.setWindowIcon(ctl.icon)
        self.setStyleSheet("""
        QWidget {color:#fff;background:transparent;font-size:14px}
        QLabel#brand {font-weight:700;font-size:16px}
        QLabel#phrase {font-weight:600;font-size:21px}
        QLabel#sub,QCheckBox{font-size:13px;color:#d7e3ff}
        QPushButton{border:1px solid rgba(207,224,255,65);background:rgba(220,230,255,18);border-radius:13px;padding:8px 12px;font-weight:600}
        QPushButton:hover{background:rgba(210,230,255,55)}
        QPushButton#go {background:#6b42dc;border-color:#b597ff}
        QPushButton#go:checked {background:#8c285c;border-color:#ffafcd}
        QPushButton:disabled{color:#b8b6cf}
        QLineEdit{border:1px solid rgba(220,230,255,65);background:rgba(6,8,40,105);border-radius:12px;padding:9px;selection-background-color:#715ac4}
        QCheckBox::indicator{width:15px;height:15px;background:#1b2252;border:1px solid #96bbde;border-radius:5px}
        QCheckBox::indicator:checked{background:#5febc4;border:3px solid #214387;width:11px;height:11px}
        """)
        root = QVBoxLayout(self)
        root.setContentsMargins(24, 19, 24, 18)
        root.setSpacing(10)
        top = QHBoxLayout()
        logo = QLabel()
        logo.setPixmap(ctl.icon.pixmap(38, 38))
        top.addWidget(logo)
        top.addWidget(QLabel("Nabu Pilot", objectName="brand"))
        top.addStretch()
        self.timer = QLabel("خاموش", objectName="sub")
        top.addWidget(self.timer)
        for title, fn in [("پنل", ctl.present), ("×", ctl.park)]:
            b = QPushButton(title)
            b.clicked.connect(fn)
            b.setAccessibleName(title if title != "×" else "توقف و بستن")
            top.addWidget(b)
        root.addLayout(top)
        self.levels = Levels()
        root.addWidget(self.levels)
        self.phrase = QLabel(objectName="phrase")
        self.detail = QLabel(objectName="sub")
        for widget in (self.phrase, self.detail):
            widget.setAlignment(Qt.AlignCenter)
            widget.setTextFormat(Qt.PlainText)
            widget.setMinimumWidth(0)
            widget.setFixedHeight(34 if widget == self.phrase else 23)
            root.addWidget(widget)
        row = QHBoxLayout()
        self.toggle = QPushButton(line("voice"), "شروع شنیدن", objectName="go")
        self.toggle.setCheckable(True)
        self.toggle.clicked.connect(self.switch)
        row.addWidget(self.toggle)
        self.entry = QLineEdit()
        self.entry.setMaxLength(500)
        self.entry.setAlignment(Qt.AlignRight)
        self.entry.setPlaceholderText("یا اینجا بنویس و Enter بزن")
        self.entry.returnPressed.connect(self.typed)
        row.addWidget(self.entry, 1)
        root.addLayout(row)
        bottom = QHBoxLayout()
        self.auto = QCheckBox("با باز کردن برنامه گوش بده")
        self.auto.setChecked(self.pref.value("voiceOnOpen", False, type=bool))
        self.auto.toggled.connect(lambda on: self.pref.setValue("voiceOnOpen", on))
        bottom.addWidget(QLabel("Esc  ·  توقف", objectName="sub"))
        bottom.addStretch()
        bottom.addWidget(self.auto)
        root.addLayout(bottom)
        self.setFixedSize(506, 310)
        self.pulse = QTimer(self, interval=200)
        self.pulse.timeout.connect(self.sync)
        voice = self.bar.voice
        voice.level.connect(self.levels.push)
        voice.partial.connect(self.partial)
        voice.active.connect(self.ready)
        voice.error.connect(self.problem)
        voice.finished.connect(self.finished)
        voice.status.connect(self.loading)
        QShortcut(QKeySequence("Esc"), self, activated=ctl.park)

    def say(self, text, detail=""):
        for widget, value in ((self.phrase, text), (self.detail, detail)):
            widget.setText(widget.fontMetrics().elidedText(value, Qt.ElideRight, 448))
            widget.setToolTip(value)

    def show_center(self, listen, mode):
        self.intent = mode
        self.transfer = None
        self.entry.clear()
        screen = QApplication.screenAt(QCursor.pos()) or QApplication.primaryScreen()
        self.setScreen(screen)
        area = screen.availableGeometry()
        self.move(area.center() - self.rect().center())
        self.showNormal()
        self.raise_()
        self.activateWindow()
        self.pulse.start()
        self.say("چی کار کنم؟", "مثلاً بگو «دایره قرمز بکش» یا «ماشین حساب رو باز کن»")
        self.sync()
        if listen:
            self.start()
        else:
            self.entry.setFocus()

    def start(self):
        b = self.bar
        if not self.isVisible() or b.voice.isRunning() or not b.mic.isEnabled():
            self.sync()
            return
        b.voice.engine = b.session.settings.get("speech", "vosk")
        b.voice.app_names = list(self.ctl.panel.cloud.apps)
        self.say("در حال آماده‌سازی…", "تشخیص صدا روی همین دستگاه")
        b.mic.click()
        self.sync()

    def sync(self):
        b = self.bar
        listening = b.mic.isChecked()
        self.toggle.setChecked(listening)
        self.toggle.setEnabled(b.mic.isEnabled())
        self.toggle.setText("قطع صدا" if listening else "شروع شنیدن")
        self.timer.setText(
            ("●  " + str(b.remaining) + " s" if b.countdown.isActive() else "آماده‌سازی")
            if listening
            else "خاموش"
        )

    def switch(self):
        if self.bar.mic.isChecked():
            self.stop()
        else:
            self.start()

    def stop(self):
        if self.bar.mic.isChecked():
            self.bar.mic.click()
        self.levels.reset()
        self.sync()

    def ready(self):
        if self.isVisible() and self.bar.mic.isChecked():
            self.say("گوش می‌دم…", "مثلاً بگو «ستاره بنفش بکش» یا «ماشین حساب رو باز کن»")
            self.sync()

    def loading(self, t):
        if self.isVisible() and self.bar.mic.isChecked():
            self.say(t, "پردازش محلی")

    def partial(self, t):
        if self.isVisible() and self.bar.mic.isChecked() and t and "[unk]" not in t:
            self.say(t, "در حال شنیدن…")

    def problem(self, t):
        if self.isVisible():
            self.say("صدا در دسترس نیست", t)

    def finished(self):
        self.levels.reset()
        if not self.isVisible():
            return
        self.sync()
        if self.transfer:
            mode, text = self.transfer
            self.transfer = None
            self.handoff(mode, text)
        elif not self.bar.failed:
            self.say("شنیدن متوقف شد", "برای فرمان بعدی «شروع شنیدن» رو بزن")

    def typed(self):
        text = self.entry.text().strip()
        if text:
            self.entry.clear()
            self.dispatch(text)

    def dispatch(self, text):
        if not self.isVisible() or self.transfer:
            return
        t = normalize(text)
        cmd = parse(text)
        b = self.bar
        if cmd and cmd.kind == "stop":
            self.stop()
            return
        if "[unk]" in text or not t:
            self.say(
                "جمله رو دوباره بگو", "برای فرمان آزاد، Whisper یا TinyASR رو انتخاب کن"
            )
            return
        target = open_target(text, self.ctl.panel.cloud.apps)
        if target:
            ok = launch_approved(target)
            self.say(
                text,
                "درخواست باز کردن ارسال شد" if ok else "برنامه پیدا نشد یا اجرا نشد",
            )
            return
        if t in ("پنل نابو", "پنل رو باز کن", "پنل را باز کن"):
            self.ctl.present()
            return
        if any(
            word in t.split()
            for word in (
                "نکن",
                "نکش",
                "نذار",
                "نه",
                "نمیخوام",
                "نمیخواهم",
                "نزن",
                "نویس",
                "نزنید",
            )
        ):
            self.say("درخواستی اجرا نشد", "برای توقف کامل بگو «گوش نده»")
            return
        if cmd and cmd.kind not in ("pen", "pointer"):
            self.bar.command(text)
            self.say(text, "روی نمایشگر اعمال شد")
            if self.isVisible():
                rect = self.screen().availableGeometry()
                self.move(
                    self.x(),
                    rect.top() + 12
                    if cmd.y >= 0.5
                    else rect.bottom() - self.height() - 12,
                )
                self.raise_()
            return
        if cmd and cmd.kind in ("pen", "pointer"):
            self.handoff(0, text)
            return
        if "باز کن" in t or t.startswith("open "):
            self.say(
                "برنامه توی فهرست مجاز نیست",
                "از پنل «اتصال به نابو» برنامه رو انتخاب کن",
            )
            return
        from pilot_ui import simple_task

        mode = self.intent
        if not mode:
            if simple_task(text, [0, 0]) or t.startswith(("اجرا کن ", "کنترل کن ")):
                mode = 2
            elif b.session.settings.get("vision") or t.startswith(
                ("راهنما", "نشون بده", "پیدا کن")
            ):
                mode = 1
            else:
                self.say(text, "برای فرمان‌های روی صفحه، از پنل مدل بینایی رو تنظیم کن")
                return
        if mode == 2 and not b.session.settings.get("allow_desktop_control"):
            self.say(
                "کنترل خاموشه", "از تنظیم مدل، کنترل محلی با تأیید هر گام رو فعال کن"
            )
            return
        self.handoff(mode, text)

    def handoff(self, mode, text):
        if self.bar.voice.isRunning():
            self.transfer = (mode, text)
            self.stop()
            return
        self.ctl.open_mode(mode)
        if self.bar.isVisible() and self.bar.session.mode.currentIndex() == mode:
            self.bar.command(text)

    def mousePressEvent(self, e):
        if e.button() == Qt.LeftButton and self.windowHandle():
            self.windowHandle().startSystemMove()

    def closeEvent(self, e):
        e.ignore()
        self.ctl.park()

    def changeEvent(self, e):
        from PySide6.QtCore import QEvent

        if e.type() == QEvent.WindowStateChange and self.isMinimized():
            self.transfer = None
            self.stop()
        super().changeEvent(e)

    def hideEvent(self, e):
        self.transfer = None
        self.pulse.stop()
        self.stop()
        super().hideEvent(e)
