"""Visible local voice session for the resident Pilot. No background recorder."""

import json
import os
import queue
import re
import subprocess
import sys
import threading
import time
import unicodedata
from collections import deque
from pathlib import Path

import desktop_locale as locale_ui
from commands import normalize, parse
from panel_art import Sky, line
from PySide6.QtCore import (
    QObject,
    QProcess,
    QRectF,
    QSettings,
    QStandardPaths,
    Qt,
    QTimer,
    QUrl,
)
from PySide6.QtGui import (
    QColor,
    QCursor,
    QDesktopServices,
    QKeySequence,
    QLinearGradient,
    QPainter,
    QShortcut,
)
from PySide6.QtWidgets import (
    QApplication,
    QCheckBox,
    QFileDialog,
    QHBoxLayout,
    QInputDialog,
    QLabel,
    QLineEdit,
    QMessageBox,
    QPushButton,
    QVBoxLayout,
    QWidget,
)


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
            (b.timer_label.text() or "آماده‌سازی") if listening else "خاموش"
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


# Local-only commands shared by the compact Windows and macOS voice indicator.
# No remote input or user-supplied interpreter text enters this path.
AUDIO_SUFFIXES = {".mp3", ".wav", ".flac", ".m4a", ".ogg", ".aac", ".opus"}
WINDOWS_AUDIO = r"""$ErrorActionPreference='Stop'
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
[ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")] class MMDeviceEnumerator {}
[ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IMMDeviceEnumerator {
 [PreserveSig] int EnumAudioEndpoints(int flow, int mask, out IntPtr devices);
 [PreserveSig] int GetDefaultAudioEndpoint(int flow, int role, out IMMDevice device);
}
[ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IMMDevice {
 [PreserveSig] int Activate(ref Guid iid,int ctx,IntPtr parameters,[MarshalAs(UnmanagedType.IUnknown)]out object result);
}
[ComImport, Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)] interface IAudioEndpointVolume {
 [PreserveSig] int RegisterControlChangeNotify(IntPtr callback); [PreserveSig] int UnregisterControlChangeNotify(IntPtr callback);
 [PreserveSig] int GetChannelCount(out uint channels); [PreserveSig] int SetMasterVolumeLevel(float db,ref Guid context);
 [PreserveSig] int SetMasterVolumeLevelScalar(float scalar,ref Guid context);
 [PreserveSig] int GetMasterVolumeLevel(out float db); [PreserveSig] int GetMasterVolumeLevelScalar(out float scalar);
 [PreserveSig] int SetChannelVolumeLevel(uint channel,float db,ref Guid context); [PreserveSig] int SetChannelVolumeLevelScalar(uint channel,float scalar,ref Guid context);
 [PreserveSig] int GetChannelVolumeLevel(uint channel,out float db); [PreserveSig] int GetChannelVolumeLevelScalar(uint channel,out float scalar);
 [PreserveSig] int SetMute([MarshalAs(UnmanagedType.Bool)] bool mute,ref Guid context); [PreserveSig] int GetMute([MarshalAs(UnmanagedType.Bool)] out bool mute);
}
public static class NabuAudio {
 public static string Apply(string action,int percent,bool mute){
 var en=(IMMDeviceEnumerator)new MMDeviceEnumerator(); IMMDevice d;
 Marshal.ThrowExceptionForHR(en.GetDefaultAudioEndpoint(0,1,out d));
 Guid iid=typeof(IAudioEndpointVolume).GUID;object o;
 Marshal.ThrowExceptionForHR(d.Activate(ref iid,23,IntPtr.Zero,out o));
 var a=(IAudioEndpointVolume)o;Guid ctx=Guid.Empty;
 if(action=="volume_up" || action=="volume_down"){
  float old;Marshal.ThrowExceptionForHR(a.GetMasterVolumeLevelScalar(out old));
  percent=Math.Max(0,Math.Min(100,(int)Math.Round(old*100)+(action=="volume_up"?10:-10)));action="set_volume";
 }
 if(action=="set_volume")Marshal.ThrowExceptionForHR(a.SetMasterVolumeLevelScalar(percent/100f,ref ctx));
 if(action=="set_mute")Marshal.ThrowExceptionForHR(a.SetMute(mute,ref ctx));
 float v;bool m;Marshal.ThrowExceptionForHR(a.GetMasterVolumeLevelScalar(out v));Marshal.ThrowExceptionForHR(a.GetMute(out m));
 return "Volume: "+Math.Round(v*100)+"%; muted: "+m;
 }
}
'@
$p=[Console]::In.ReadToEnd()|ConvertFrom-Json
[NabuAudio]::Apply([string]$p.action.action,[int]$p.volume,[bool]$p.muted)"""


def media_text(en, fa, ar):
    return {"fa": fa, "ar": ar}.get(locale_ui.LANG, en)


def phrase(value):
    value = (
        unicodedata.normalize("NFKC", value)
        .casefold()
        .translate(
            str.maketrans("يكى۰۱۲۳۴۵۶۷۸۹٠١٢٣٤٥٦٧٨٩٪", "یکی01234567890123456789%")
        )
    )
    return " ".join(value.replace("\u200c", " ").strip(" ,،؟.!?").split())


def media_request(raw):
    t = phrase(raw)
    if not t or len(t) > 250:
        return None
    shortcuts = {
        "قطع صدا": "mute",
        "وصل صدا": "unmute",
        "کاهش صدا": "volume_down",
        "افزایش صدا": "volume_up",
    }
    if t in shortcuts:
        return shortcuts[t], None
    if t in (
        "فهرست آهنگ ها",
        "فهرست اهنگ ها",
        "list music",
        "list songs",
        "قائمة الموسیقی",
    ):
        return "find", None
    for action, commands in (
        (
            "mute",
            (
                "mute",
                "mute sound",
                "mute audio",
                "mute volume",
                "میوت",
                "میوت کن",
                "میوت کردن",
                "میوتش کن",
                "صدا رو ببند",
                "صدا قطع",
                "بی صدا کن",
                "صدا رو قطع کن",
                "صدا را قطع کن",
                "صدا رو میوت کن",
                "کتم الصوت",
                "اكتم الصوت",
            ),
        ),
        (
            "unmute",
            (
                "unmute",
                "unmute sound",
                "از میوت در بیار",
                "میوت رو بردار",
                "صدا رو وصل کن",
                "صدا را وصل کن",
                "رفع کتم الصوت",
                "شغل الصوت",
            ),
        ),
        (
            "volume_down",
            (
                "lower volume",
                "turn down the volume",
                "volume down",
                "صدا رو کم کن",
                "صدا را کم کن",
                "صدا کم کن",
                "ولوم کمتر",
                "خفض الصوت",
            ),
        ),
        (
            "volume_up",
            (
                "raise volume",
                "turn up the volume",
                "volume up",
                "صدا رو زیاد کن",
                "صدا را زیاد کن",
                "صدا بیشتر",
                "ولوم بیشتر",
                "ارفع الصوت",
            ),
        ),
        (
            "dim",
            (
                "dim",
                "dim screen",
                "dim the screen",
                "brightness down",
                "lower brightness",
                "نور کم کن",
                "کم کردن نور",
                "نور صفحه کم کن",
                "نور رو کمتر کن",
                "نور مانیتور کم کن",
                "نور رو کم کن",
                "نور را کم کن",
                "نور صفحه رو کم کن",
                "نور صفحه را کم کن",
                "نور مانیتور رو کم کن",
                "نور کمتر",
                "خفف السطوع",
                "قلل السطوع",
            ),
        ),
        (
            "bright",
            (
                "brightness up",
                "increase brightness",
                "brighter",
                "نور بیشتر",
                "نور رو زیاد کن",
                "نور را زیاد کن",
                "نور صفحه رو زیاد کن",
                "ارفع السطوع",
            ),
        ),
        (
            "reset",
            (
                "reset brightness",
                "restore brightness",
                "نور عادی",
                "نور رو برگردون",
                "نور کامل",
                "نور را برگردان",
                "استعادة السطوع",
            ),
        ),
        (
            "pause",
            (
                "pause music",
                "pause song",
                "مکث موزیک",
                "موزیک رو نگه دار",
                "آهنگ رو نگه دار",
                "توقف موقت موسیقی",
                "أوقف الموسیقی مؤقتا",
            ),
        ),
        (
            "resume",
            (
                "resume music",
                "resume song",
                "ادامه موزیک",
                "آهنگ رو ادامه بده",
                "موزیک رو ادامه بده",
                "تابع الموسیقی",
            ),
        ),
        (
            "stop_music",
            (
                "stop music",
                "stop song",
                "قطع موزیک",
                "موزیک رو قطع کن",
                "آهنگ رو قطع کن",
                "موسیقی رو قطع کن",
                "أوقف الموسیقی",
            ),
        ),
    ):
        if t in commands:
            return action, None
    m = re.fullmatch(
        r"(?:(?:set|adjust) (?:the )?)?(brightness|volume|نور(?: صفحه| مانیتور)?|صدا|ولوم|السطوع|الصوت)(?: رو| را| to| روی| به| رو بذار روی| را بگذار روی)? ([0-9]{1,3})(?: ?%| درصد| percent)?(?: کن| بذار| باشه)?",
        t,
    )
    if m:
        return (
            "volume" if m[1] in ("volume", "صدا", "ولوم", "الصوت") else "brightness",
            int(m[2]),
        )
    for action, pattern in (
        (
            "find",
            r"(?:find (?:song |music |track )?|search music for |ابحث عن اغنیة )(.+)",
        ),
        ("find", r"(?:آهنگ|اهنگ|موسیقی|موزیک) (.+?)(?: رو| را)? پیدا کن"),
        ("play", r"(?:play (?:song |music |track )?|شغل (?:اغنیة |أغنیة )?)(.+)"),
        ("play", r"(?:آهنگ|اهنگ|موسیقی|موزیک) (.+?)(?: رو| را)?(?: پیدا کن و)? پخش کن"),
        ("play", r"پخش (?:آهنگ|اهنگ|موسیقی|موزیک) (.+)"),
    ):
        m = re.fullmatch(pattern, t)
        if m and m[1].strip() and not any(c in m[1] for c in ("/", "\\", ":", "\x00")):
            return action, m[1].strip()
    return None


def music_key(s):
    return " ".join(re.findall(r"[^\W_]+", phrase(s).replace("آ", "ا"), re.UNICODE))


def local_tracks(root, query):
    key = music_key(query or "")
    if (not key and query is not None) or not root.is_dir():
        return []
    root = root.resolve()
    scores = []
    seen = 0
    for base, dirs, files in os.walk(root, followlinks=False):
        path = Path(base)
        dirs[:] = sorted(
            d
            for d in dirs
            if not d.startswith(".")
            and not (path / d).is_symlink()
            and (path / d).resolve().is_relative_to(root)
            and len(path.relative_to(root).parts) < 8
        )
        for name in files:
            f = path / name
            if (
                name.startswith(".")
                or f.suffix.lower() not in AUDIO_SUFFIXES
                or f.is_symlink()
                or not f.is_file()
            ):
                continue
            seen += 1
            title = music_key(f.stem)
            if query is None or key == title:
                rank = 0
            elif key in title:
                rank = 1
            elif all(
                word in music_key(str(f.relative_to(root).with_suffix("")))
                for word in key.split()
            ):
                rank = 2
            else:
                continue
            scores.append((rank, f))
        if seen >= 15000:
            break
    scores.sort(key=lambda p: (p[0], str(p[1]).casefold()))
    return [p for rank, p in scores[:30] if rank == scores[0][0]]


def adjust_audio(action, value):
    if action not in {"mute", "unmute", "volume", "volume_down", "volume_up"}:
        raise ValueError("Unknown audio action")
    if action == "volume" and (type(value) is not int or not 0 <= value <= 100):
        raise ValueError("Invalid volume")
    if sys.platform == "win32":
        binary = (
            Path(os.environ["SystemRoot"])
            / "System32/WindowsPowerShell/v1.0/powershell.exe"
        )
        data = {
            "action": {"action": action},
            "volume": value,
            "muted": action == "mute",
        }
        if action in ("mute", "unmute"):
            data["action"]["action"] = "set_mute"
        elif action == "volume":
            data["action"]["action"] = "set_volume"
        proc = subprocess.run(
            [str(binary), "-NoProfile", "-NonInteractive", "-Command", WINDOWS_AUDIO],
            input=json.dumps(data).encode("ascii"),
            capture_output=True,
            timeout=12,
            check=True,
            creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0),
        )
        result = proc.stdout.decode("ascii", "ignore").strip()
        m = re.search(r"Volume: (\d+)%; muted: (True|False)", result)
    elif sys.platform == "darwin":
        if action in ("mute", "unmute"):
            change = "set volume output muted " + (
                "true" if action == "mute" else "false"
            )
        elif action == "volume":
            change = "set volume output volume " + str(value)
        else:
            delta = " + 10" if action == "volume_up" else " - 10"
            change = (
                "set n to (output volume of (get volume settings))"
                + delta
                + "\nif n > 100 then set n to 100\nif n < 0 then set n to 0\nset volume output volume n"
            )
        proc = subprocess.run(
            [
                "/usr/bin/osascript",
                "-e",
                change,
                "-e",
                "set v to get volume settings",
                "-e",
                'return (output volume of v as text) & "," & (output muted of v as text)',
            ],
            capture_output=True,
            timeout=6,
            check=True,
        )
        m = re.fullmatch(
            r"(\d+),(true|false)", proc.stdout.decode("ascii", "ignore").strip()
        )
    else:
        raise OSError("Audio controls require Windows or macOS")
    if not m or (
        action in ("mute", "unmute") and (m[2].lower() == "true") != (action == "mute")
    ):
        raise OSError("Audio state not verified")
    return int(m[1]), m[2].lower() == "true"


def stream_track(path, stop, paused, started):
    import av
    import sounddevice

    # Limit the decoder to the selected local file. No playlists or network protocols.
    with (
        path.open("rb") as source,
        av.open(
            source,
            mode="r",
            options={
                "protocol_whitelist": "file",
                "format_whitelist": "mp3,wav,flac,mov,ogg,aac",
            },
        ) as audio,
    ):
        resampler = av.AudioResampler(format="s16", layout="stereo", rate=48000)
        announced = False
        with sounddevice.RawOutputStream(
            samplerate=48000, channels=2, dtype="int16"
        ) as output:

            def write(frame):
                nonlocal announced
                while paused.is_set() and not stop.wait(0.05):
                    pass
                if stop.is_set():
                    return False
                output.write(bytes(frame.planes[0])[: frame.samples * 4])
                if not announced:
                    announced = True
                    started()
                return True

            for decoded in audio.decode(audio=0):
                for frame in resampler.resample(decoded):
                    if not write(frame):
                        return
            for frame in resampler.resample(None):
                if not write(frame):
                    return
            if not announced and not stop.is_set():
                raise ValueError("No audio frames")


class QuickMedia(QObject):
    def __init__(self, hud):
        super().__init__(hud)
        self.hud = hud
        self.level = 100
        self.shades = []
        self.until = 0
        self.playing = None
        self.pause_flag = threading.Event()
        self.stop_flag = threading.Event()
        self.events = queue.SimpleQueue()
        self.generation = 0
        self.searching = False
        self.selection = None
        self.choices = None
        self.remote_search = False
        self.audio_busy = False
        self.timer = QTimer(self, interval=150)
        self.timer.timeout.connect(self.poll)
        self.timer.start()
        app = QApplication.instance()
        app.screenAdded.connect(self.rebuild)
        app.screenRemoved.connect(self.rebuild)
        app.aboutToQuit.connect(self.close)

    def active(self):
        return time.monotonic() < self.until and self.hud.isVisible()

    def enable(self, on):
        if on:
            text = media_text(
                "For 10 minutes, voice commands can dim displays, change output audio and play music from your local folder. Other people nearby can give commands. Stop or hide Pilot to end this mode.",
                "تا ۱۰ دقیقه فرمان صوتی برای نور صفحه، صدای سیستم و موسیقی محلی بدون پرسش دوباره اجرا می‌شود. صدای اطرافیان هم ممکن است فرمان بدهد. با توقف یا پنهان کردن پایلوت، حالت خاموش می‌شود.",
                "لمدة عشر دقائق يمكن للأوامر الصوتية تغيير سطوع الشاشة والصوت وتشغيل الموسيقى المحلية. قد يصدر الآخرون أوامر. أوقف الاستماع أو أخفِ التطبيق للإلغاء.",
            )
            if (
                QMessageBox.question(
                    self.hud,
                    "Nabu Pilot · YOLO+",
                    text,
                    QMessageBox.Yes | QMessageBox.No,
                    QMessageBox.No,
                )
                != QMessageBox.Yes
            ):
                return
        self.until = time.monotonic() + 600 if on else 0
        self.hud.update()

    def tell(self, msg, ok=True):
        self.hud.notice = str(msg).replace("&", "&&")[:90]
        self.hud.setToolTip(str(msg)[:150])
        self.hud.show_state("done" if ok else "error", 2)

    def close(self):
        self.cancel_selection()
        self.until = 0
        self.generation += 1
        self.searching = False
        self.stop_flag.set()
        self.playing = None
        self.level = 100
        self.rebuild()

    def rebuild(self, *args):
        for w in self.shades:
            w.hide()
            w.deleteLater()
        self.shades.clear()
        if self.level == 100:
            return
        for screen in QApplication.screens():
            shade = QWidget(
                None,
                Qt.Tool
                | Qt.FramelessWindowHint
                | Qt.WindowTransparentForInput
                | Qt.WindowDoesNotAcceptFocus
                | Qt.WindowStaysOnTopHint
                | Qt.NoDropShadowWindowHint,
            )
            shade.setAttribute(Qt.WA_TransparentForMouseEvents)
            shade.setAttribute(Qt.WA_ShowWithoutActivating)
            shade.setStyleSheet("background:black")
            shade.setGeometry(screen.geometry())
            shade.setWindowOpacity((100 - self.level) / 100)
            screen.geometryChanged.connect(shade.setGeometry)
            shade.show()
            self.shades.append(shade)
        self.hud.raise_()

    def folder(self):
        default = QStandardPaths.writableLocation(QStandardPaths.MusicLocation) or str(
            Path.home() / "Music"
        )
        return Path(locale_ui.prefs().value("musicFolder", default))

    def choose_folder(self):
        label = media_text(
            "Select a music folder", "انتخاب پوشهٔ موسیقی", "اختيار مجلد الموسيقى"
        )
        picked = QFileDialog.getExistingDirectory(self.hud, label, str(self.folder()))
        if picked and Path(picked).resolve().parent != Path(picked).resolve():
            locale_ui.prefs().setValue("musicFolder", str(Path(picked).resolve()))
            self.generation += 1
            self.searching = False
            self.stop_flag.set()
            self.playing = None
            self.tell(Path(picked).name)

    def cancel_selection(self):
        if self.choices:
            self.choices.close()
            self.choices = None
        self.selection = None
        if self.searching:
            self.generation += 1
            self.searching = False
            self.remote_search = False

    def online(self, request):
        kind, value = request
        if self.searching or self.audio_busy or QApplication.activeModalWidget():
            return False
        if kind in ("resume", "pause") and not self.playing:
            return False
        self.run(request, remote=True)
        return True

    def show_choices(self, root, tracks):
        from PySide6.QtWidgets import QLabel

        self.cancel_selection()
        self.selection = (root, tracks[:5], time.monotonic() + 60)
        tip = media_text(
            "Say “Nabu, option two”", "بگو «نابو گزینه دو»", "قل «نابو الخيار الثاني»"
        )
        self.choices = QLabel(
            self.hud,
            Qt.ToolTip | Qt.WindowStaysOnTopHint | Qt.WindowTransparentForInput,
        )
        self.choices.setAttribute(Qt.WA_ShowWithoutActivating)
        self.choices.setTextFormat(Qt.PlainText)
        self.choices.setStyleSheet(
            "padding:14px;background:#19192e;color:white;font-size:17px;border:1px solid #8070c5;border-radius:12px"
        )
        self.choices.setText(
            tip
            + "\n"
            + "\n".join(f"{i + 1}  ·  {p.stem[:42]}" for i, p in enumerate(tracks[:5]))
        )
        self.choices.adjustSize()
        self.choices.move(
            self.hud.geometry().center().x() - self.choices.width() // 2,
            self.hud.geometry().bottom() + 5,
        )
        self.choices.show()
        self.tell(tip)

    def choose_spoken(self, text):
        if not self.selection or not self.active():
            return False
        root, tracks, expires = self.selection
        if time.monotonic() > expires:
            self.cancel_selection()
            return False
        for i, (fa, en, ar) in enumerate(
            zip(
                "یک دو سه چهار پنج".split(),
                "one two three four five".split(),
                "الأول الثانی الثالث الرابع الخامس".split(),
            )
        ):
            if text in (
                "گزینه " + fa,
                "گزینه " + str(i + 1),
                "option " + en,
                "option " + str(i + 1),
                "الخیار " + ar,
            ):
                if i < len(tracks):
                    self.cancel_selection()
                    self.select(root, "play", [tracks[i]])
                return True
        return False

    def query(self):
        name, ok = QInputDialog.getText(
            self.hud,
            "Nabu Pilot",
            media_text(
                "Track title or artist", "نام آهنگ یا خواننده", "اسم الأغنية أو الفنان"
            ),
        )
        if ok and name.strip():
            self.run(("play", name.strip()[:150]))

    def run(self, request, spoken=False, remote=False):
        kind, value = request
        if spoken and QApplication.activeModalWidget():
            return
        tr = media_text
        if kind in ("volume", "brightness") and not 0 <= value <= 100:
            self.tell(tr("Use 0–100", "عددی بین ۰ و ۱۰۰ بگو", "اختر بين ٠ و١٠٠"), False)
            return
        if (
            spoken
            and kind not in ("stop_music", "pause", "find")
            and (not self.active() or (kind == "volume" and value > 80))
        ):
            if QApplication.activeModalWidget():
                return
            label = {
                "mute": tr("Mute", "قطع صدا", "كتم الصوت"),
                "unmute": tr("Unmute", "وصل صدا", "إلغاء الكتم"),
                "dim": tr("Dim screen", "نور کمتر", "تعتيم الشاشة"),
                "bright": tr("Brighter", "نور بیشتر", "رفع السطوع"),
                "reset": tr("Reset brightness", "بازنشانی نور", "استعادة السطوع"),
                "brightness": tr("Brightness", "نور", "السطوع"),
                "volume": tr("Volume", "صدا", "الصوت"),
                "volume_up": tr("Louder", "صدای بیشتر", "رفع الصوت"),
                "volume_down": tr("Quieter", "صدای کمتر", "خفض الصوت"),
                "play": tr("Play", "پخش", "تشغيل"),
                "resume": tr("Resume", "ادامه", "متابعة"),
            }.get(kind, kind)
            if (
                QMessageBox.question(
                    self.hud,
                    "Nabu Pilot",
                    label + " " + (str(value) if value is not None else "") + "?",
                    QMessageBox.Yes | QMessageBox.No,
                    QMessageBox.No,
                )
                != QMessageBox.Yes
            ):
                return
        if kind in ("dim", "bright", "brightness", "reset"):
            level = {
                "dim": self.level - 15,
                "bright": self.level + 15,
                "reset": 100,
            }.get(kind, value)
            self.level = max(20, min(100, level))
            self.rebuild()
            self.tell(
                tr("Screen dimmer", "نور نرم‌افزاری", "سطوع الشاشة")
                + f" · {self.level}%"
            )
        elif kind in ("mute", "unmute", "volume_up", "volume_down", "volume"):
            if self.audio_busy:
                return
            self.audio_busy = True
            self.job("audio", lambda: adjust_audio(kind, value))
        elif kind in ("find", "play"):
            if self.searching:
                return
            self.cancel_selection()
            self.remote_search = remote
            self.searching = True
            root = self.folder()
            self.job(
                "search",
                lambda: (root, kind, local_tracks(root, value)),
                self.generation,
            )
        elif kind == "stop_music":
            self.cancel_selection()
            self.generation += 1
            self.searching = False
            self.stop_flag.set()
            self.playing = None
            self.tell(tr("Stopped", "پخش متوقف شد", "توقف"))
        elif kind in ("pause", "resume") and self.playing:
            if kind == "pause":
                self.pause_flag.set()
            else:
                self.pause_flag.clear()
            self.tell(("Ⅱ " if kind == "pause" else "▶ ") + self.playing.name)
        else:
            self.tell(
                tr(
                    "No local track playing",
                    "آهنگی در حال پخش نیست",
                    "لا توجد أغنية قيد التشغيل",
                ),
                False,
            )

    def job(self, kind, work, serial=None):
        events = self.events

        def worker():
            try:
                events.put((kind, serial, work()))
            except Exception:
                events.put((kind, serial, None))

        threading.Thread(target=worker, daemon=True, name="Pilot " + kind).start()

    def select(self, root, kind, tracks):
        tr = media_text
        if not tracks:
            self.tell(
                tr(
                    "No match. Choose a music folder.",
                    "پیدا نشد. پوشهٔ موسیقی را انتخاب کن.",
                    "لم أجدها. اختر مجلد الموسيقى.",
                ),
                False,
            )
            return
        path = tracks[0]
        if len(tracks) > 1 or kind == "find":
            if self.active() and self.hud.standby:
                self.show_choices(root, tracks)
                return
            labels = [str(p.relative_to(root.resolve())) for p in tracks]
            selected, ok = QInputDialog.getItem(
                self.hud,
                "Nabu Pilot",
                tr(
                    "Choose a track to play",
                    "آهنگ را برای پخش انتخاب کن",
                    "اختر أغنية للتشغيل",
                ),
                labels,
                0,
                False,
            )
            if not ok:
                return
            path = tracks[labels.index(selected)]
        if (
            path.is_symlink()
            or not path.is_file()
            or not path.resolve().is_relative_to(root.resolve())
            or path.suffix.lower() not in AUDIO_SUFFIXES
        ):
            self.tell(
                tr("File unavailable", "فایل در دسترس نیست", "الملف غير متاح"), False
            )
            return
        self.stop_flag.set()
        self.generation += 1
        serial = self.generation
        self.playing = path
        stop = self.stop_flag = threading.Event()
        paused = self.pause_flag = threading.Event()
        events = self.events

        def play():
            stream_track(
                path, stop, paused, lambda: events.put(("started", serial, path))
            )
            return True

        self.job("player", play, serial)

    def poll(self):
        if self.selection and (
            not self.active() or time.monotonic() > self.selection[2]
        ):
            self.cancel_selection()
        if self.until and time.monotonic() >= self.until:
            self.until = 0
            self.hud.update()
        while not self.events.empty():
            kind, serial, result = self.events.get_nowait()
            if serial is not None and serial != self.generation:
                continue
            if kind == "audio":
                self.audio_busy = False
            if kind == "search":
                self.searching = False
            if kind == "player":
                self.playing = None
            if result is None:
                self.tell(
                    media_text(
                        "Control unavailable", "اجرای فرمان ممکن نبود", "تعذر التنفيذ"
                    ),
                    False,
                )
            elif kind == "audio":
                vol, muted = result
                self.tell(("🔇" if muted else "🔊") + f" {vol}%")
            elif kind == "search":
                if self.remote_search and (
                    not self.hud.ctl.panel.cloud.media_bridge.nonce
                    or len(result[2]) != 1
                ):
                    self.tell(
                        media_text(
                            "No unique match",
                            "نتیجهٔ یکتا پیدا نشد",
                            "لا توجد نتيجة فريدة",
                        ),
                        False,
                    )
                else:
                    self.select(*result)
                self.remote_search = False
            elif kind == "started":
                self.tell("▶ " + result.name)
            elif kind == "player":
                self.tell(media_text("Finished", "پایان پخش", "انتهى التشغيل"))

    def menu(self, parent, allow_mode=True):
        tr = media_text
        if allow_mode:
            a = parent.addAction(
                tr(
                    "YOLO+  ·  Quick controls",
                    "YOLO+\u200e  ·  کنترل سریع",
                    "YOLO+\u200e  ·  تحكم سريع",
                )
            )
            a.setCheckable(True)
            a.setChecked(self.active())
            a.toggled.connect(self.enable)
        m = parent.addMenu(
            tr(
                "Brightness, audio & music",
                "نور، صدا و موسیقی",
                "السطوع والصوت والموسيقى",
            )
        )

        def option(en, fa, ar, action):
            m.addAction(tr(en, fa, ar), lambda checked=False: self.run((action, None)))

        level_action = m.addAction("")
        level_action.setEnabled(False)
        option("Dim screen", "نور کمتر", "خفض السطوع", "dim")
        option("Brighter", "نور بیشتر", "رفع السطوع", "bright")
        option("Reset dimmer", "بازنشانی نور", "استعادة السطوع", "reset")
        m.addSeparator()
        option("Mute", "قطع صدا", "كتم الصوت", "mute")
        option("Unmute", "وصل صدا", "إلغاء الكتم", "unmute")
        option("Volume −10", "کاهش صدا", "خفض الصوت", "volume_down")
        option("Volume +10", "افزایش صدا", "رفع الصوت", "volume_up")
        m.addSeparator()
        now_playing = m.addAction("")
        now_playing.setEnabled(False)

        def show_current():
            now_playing.setVisible(bool(self.playing))
            if self.playing:
                now_playing.setText(self.playing.name.replace("&", "&&")[:70])
            level_action.setText(
                tr("Screen dimmer", "نور نرم‌افزاری", "سطوع الشاشة")
                + f"   {self.level}%"
            )

        m.aboutToShow.connect(show_current)
        show_current()
        m.addAction(
            tr("Choose music folder…", "انتخاب پوشهٔ موسیقی…", "اختر مجلد الموسيقى…"),
            self.choose_folder,
        )
        m.addAction(tr("Find and play…", "پیدا کن و پخش کن…", "ابحث وشغّل…"), self.query)
        option("Pause music", "مکث", "إيقاف مؤقت", "pause")
        option("Resume music", "ادامهٔ پخش", "متابعة", "resume")
        option("Stop music", "توقف پخش", "إيقاف", "stop_music")
