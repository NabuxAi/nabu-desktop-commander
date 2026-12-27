"""Visible keyboard-accessible settings for local voice and separate cloud controls."""

import sys
from PySide6.QtCore import Qt, QTimer
from PySide6.QtWidgets import (
    QDialog,
    QVBoxLayout,
    QHBoxLayout,
    QLabel,
    QPushButton,
    QCheckBox,
    QComboBox,
    QApplication,
    QMessageBox,
    QScrollArea,
    QWidget,
)
import desktop_locale as loc
from voice_hud import media_text as tr
import pilot_modes as modes
from tiny_languages import CHOICE, present


def title():
    return tr("Permissions", "مجوزها", "الأذونات")


def enabled():
    return loc.prefs().value("handsFreeLocal", False, type=bool)


def begin(hud):
    if not enabled() or not hud.isVisible() or not modes.interactive():
        return False
    hud.standby = True
    hud.media.until = float("inf")
    return True


def cancel(hud):
    # Voice stop cancels future automatic starts as well as this session.
    loc.prefs().setValue("voiceOnOpen", False)
    hud.stop()
    hud.media.cancel_selection()
    hud.bar.session.reset_screen_consent()
    hud.bar.session.disarm()
    hud.ctl.stop_windows()
    if hud.ctl.panel.cloud.media_bridge.nonce:
        hud.ctl.panel.cloud.stop()


def shortcut(hud, text):
    from voice_hud import phrase

    t = phrase(text)
    if t in (
        "stop",
        "stop listening",
        "microphone off",
        "توقف",
        "بس کن",
        "گوش نده",
        "میکروفون خاموش",
        "توقف عن الاستماع",
        "اوقف الاستماع",
    ):
        cancel(hud)
        return True
    if t in (
        "permissions",
        "open permissions",
        "مجوزها",
        "مجوز ها",
        "مجوزها رو باز کن",
        "الأذونات",
    ):
        hud.ctl.permissions()
        return True
    if (
        t
        in (
            "windows access",
            "open windows access",
            "دسترسی ویندوز",
            "مجوز ویندوز",
            "وصول ویندوز",
        )
        and hud.ctl.panel.win_access
    ):
        hud.ctl.windows_page()
        return True
    if t in ("disconnect windows", "قطع دسترسی ویندوز", "قطع اتصال ویندوز"):
        hud.ctl.stop_windows()
        return True
    if t in ("disconnect cloud", "قطع اتصال نابو", "قطع اتصال ابر", "افصل السحابة"):
        hud.ctl.stop_windows()
        hud.ctl.panel.cloud.stop()
        return True
    if t in ("cancel selection", "لغو انتخاب", "بی خیال", "إلغاء الاختیار"):
        hud.media.cancel_selection()
        return True
    return hud.media.choose_spoken(t)


class Access(QDialog):
    def __init__(self, ctl):
        super().__init__()
        self.ctl = ctl
        self.setWindowTitle("Nabu Pilot · " + title())
        self.setLayoutDirection(Qt.RightToLeft if loc.rtl() else Qt.LeftToRight)
        self.setWindowFlag(Qt.WindowStaysOnTopHint)
        self.setStyleSheet("""
            QWidget{background:#151729;color:#f6f6ff;font-size:15px}
            QFrame{border:0}
            QLabel#head{font-size:23px;font-weight:700}
            QLabel#info{color:#c2cae6;font-size:14px}
            QComboBox,QPushButton{background:#292d4b;padding:7px;border:2px solid transparent;border-radius:8px}
            QPushButton#save{background:#6044c7;font-weight:700}
            QPushButton:hover{background:#484574}
            QPushButton:focus,QComboBox:focus,QCheckBox:focus{border:2px solid #69e1da}
            QCheckBox{padding:4px;border:2px solid transparent}
            QCheckBox::indicator{width:19px;height:19px;border-radius:6px;border:2px solid #abb8da;background:#212540}
            QCheckBox::indicator:checked{background:#52e5cb;border:3px solid #386878}
        """)
        self.resize(
            545,
            min(662, QApplication.primaryScreen().availableGeometry().height() - 60),
        )
        base = QVBoxLayout(self)
        scroll = QScrollArea()
        scroll.setWidgetResizable(True)
        body = QWidget()
        scroll.setWidget(body)
        base.addWidget(scroll)
        main = QVBoxLayout(body)
        main.setSpacing(9)

        def note(text, style="info"):
            w = QLabel(text, objectName=style)
            w.setTextFormat(Qt.PlainText)
            w.setWordWrap(True)
            main.addWidget(w)
            return w

        def button(group, text, fn):
            b = QPushButton(text)
            b.setAutoDefault(False)
            b.clicked.connect(lambda _: fn())
            group.addWidget(b)
            return b

        def check(text, on):
            w = QCheckBox(text)
            w.setChecked(on)
            main.addWidget(w)
            return w

        note(tr("Offline voice", "فرمان صوتی آفلاین", "الصوت دون إنترنت"), "head")
        note(
            tr(
                "Begin with “Nabu”. Say “Stop listening” or press Esc to stop. Other voices nearby can also give commands.",
                "اول بگو «نابو». برای قطع شنیدن بگو «نابو توقف» یا Esc بزن. صدای افراد اطراف هم می‌تواند فرمان بدهد.",
                "ابدأ بقول «نابو». قل «توقف عن الاستماع» أو اضغط Esc. يمكن للمحيطين بك إصدار الأوامر أيضاً.",
            )
        )
        self.language = QComboBox()
        self.language.setAccessibleName("TinyASR")
        self.language.addItem(
            tr("Current speech engine", "موتور گفتار فعلی", "محرك الصوت الحالي"), ""
        )
        for c, name in [
            ("fa", "فارسی"),
            ("en", "English"),
            ("ar", "العربية"),
            ("ar-Gulf", "العربية الخليجية"),
        ]:
            if c in CHOICE and present(CHOICE[c], check=False):
                self.language.addItem("TinyASR  ·  " + name, c)
        self.language.setCurrentIndex(max(0, self.language.findData(loc.tiny_code())))
        main.addWidget(self.language)
        self.hands = check(
            tr(
                "YOLO+  ·  Hands-free until Stop",
                "YOLO+\u200e  ·  بدون دست تا فرمان توقف",
                "YOLO+\u200e  ·  تحكم صوتي حتى الإيقاف",
            ),
            enabled(),
        )
        note(
            tr(
                "Screen dimmer, output audio and local music only. No terminal. Try “Nabu, volume 40” or “Nabu, dim screen”.",
                "برای نور نرم‌افزاری، صدای خروجی و آهنگ‌های محلی. بگو «نابو نور کمتر» یا «نابو قطع صدا». دسترسی ترمینال نمی‌دهد.",
                "لتعتيم الشاشة والصوت والموسيقى المحلية فقط. جرّب «نابو كتم الصوت».",
            )
        )
        self.auto = check(
            tr(
                "Listen whenever Pilot opens",
                "با باز شدن پایلوت گوش بده",
                "الاستماع عند فتح التطبيق",
            ),
            ctl.hud.auto_start(),
        )
        self.source = note(str(ctl.hud.media.folder()))
        self.source.setLayoutDirection(Qt.LeftToRight)
        row = QHBoxLayout()
        main.addLayout(row)
        button(row, tr("Music folder", "پوشهٔ موسیقی", "مجلد الموسيقى"), self.choose)
        button(row, tr("Chrome bridge", "اتصال کروم", "ربط Chrome"), self.chrome)
        button(
            main,
            tr(
                "Open Chrome extension folder",
                "باز کردن پوشهٔ افزونهٔ کروم",
                "فتح مجلد إضافة Chrome",
            ),
            self.show_extension,
        )
        if sys.platform == "win32":
            from windows_access import title as windows_title

            button(main, windows_title(), lambda: self.follow(ctl.windows_page))
            current = ctl.bar.session.settings.get("allow_desktop_control", False)
            button(
                main,
                tr("Local desktop control", "کنترل محلی دسکتاپ", "التحكم المحلي")
                + ("  ●" if current else "  ○"),
                lambda: self.desktop(not current),
            )
        else:
            button(
                main,
                tr("Local desktop settings", "تنظیمات کنترل محلی", "إعدادات الجهاز"),
                lambda: self.follow(ctl.configure),
            )
        note("Nabu Commander Cloud", "head")
        self.connected = note(
            tr(
                "Choose online actions separately. This panel grants no remote shell. Disconnect ends media access.",
                "مجوز فرمان‌های آنلاین جداست. این پنل دسترسی شِل نمی‌دهد. با قطع اتصال پنل، مجوز رسانه لغو می‌شود.",
                "اختر الإجراءات المتصلة بشكل منفصل. لا يتيح هذا الطرفية. افصل الاتصال لإلغاء التحكم.",
            )
        )
        button(
            main,
            tr(
                "Manage cloud permissions",
                "مدیریت مجوزهای آنلاین",
                "إدارة الأذونات السحابية",
            ),
            lambda: self.follow(ctl.connection),
        )
        main.addStretch()
        bar = QHBoxLayout()
        base.addLayout(bar)
        button(bar, tr("Cancel", "انصراف", "إلغاء"), self.reject)
        button(bar, tr("Stop", "توقف", "إيقاف"), self.stop)
        self.apply_btn = button(
            bar, tr("Save & listen", "ذخیره و شنیدن", "حفظ واستماع"), self.save
        )
        self.apply_btn.setObjectName("save")
        self.language.setFocus()
        self.next_action = None

    def follow(self, action):
        self.next_action = action
        self.accept()

    def choose(self):
        self.ctl.hud.media.choose_folder()
        self.source.setText(str(self.ctl.hud.media.folder()))

    def show_extension(self):
        from PySide6.QtCore import QUrl
        from PySide6.QtGui import QDesktopServices
        from install_panel import ROOT

        folder = ROOT / "Chrome"
        if not (folder / "manifest.json").is_file() or not QDesktopServices.openUrl(
            QUrl.fromLocalFile(str(folder))
        ):
            QMessageBox.information(
                self,
                title(),
                tr(
                    "Extract the browser ZIP and choose its manifest folder.",
                    "فایل فشردهٔ افزونه را استخراج کن و پوشهٔ حاوی manifest.json را انتخاب کن.",
                    "فك ضغط الإضافة واختر المجلد الذي يحتوي على manifest.json.",
                ),
            )
        else:
            QMessageBox.information(
                self,
                "Chrome",
                tr(
                    "chrome://extensions → Developer mode → Load unpacked. Select the folder that opened.",
                    "در chrome://extensions حالت Developer mode و سپس Load unpacked را بزن و همین پوشه را انتخاب کن.",
                    "من chrome://extensions اختر وضع المطور ثم Load unpacked واختر هذا المجلد.",
                ),
            )

    def chrome(self):
        from launch_settings import chrome_setup

        chrome_setup()

    def desktop(self, on):
        if self.ctl.hud.local_policy(on):
            self.accept()

    def stop(self):
        loc.prefs().setValue("handsFreeLocal", False)
        cancel(self.ctl.hud)
        self.accept()

    def save(self):
        code = self.language.currentData()
        if code:
            if not present(CHOICE[code]):
                QMessageBox.warning(
                    self,
                    title(),
                    tr(
                        "Reinstall the language pack.",
                        "بستهٔ زبان را دوباره نصب کن.",
                        "أعد تثبيت حزمة اللغة.",
                    ),
                )
                return
            loc.set_tiny(code)
        p = loc.prefs()
        p.setValue("handsFreeLocal", self.hands.isChecked())
        p.setValue("voiceOnOpen", self.auto.isChecked())
        p.sync()
        self.follow(self.listen)

    def listen(self):
        self.ctl.open_voice(True)


def show(ctl):
    if QApplication.activeModalWidget() or ctl.blocked() or ctl.hud.in_pilot:
        return
    ctl.hud.stop()
    dialog = Access(ctl)
    if dialog.exec() and dialog.next_action:
        # Starting a new recognizer while the previous one is closing loses the mic.
        action = dialog.next_action

        def resume(attempt=0):
            if ctl.quitting:
                return
            if action == dialog.listen and (
                ctl.bar.voice.isRunning() or not ctl.bar.mic.isEnabled()
            ):
                if attempt < 60:
                    QTimer.singleShot(75, ctl.panel, lambda: resume(attempt + 1))
                else:
                    ctl.hud.problem(loc.label("voice"))
                return
            action()

        resume()
    dialog.deleteLater()
