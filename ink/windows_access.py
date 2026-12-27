"""Foreground Windows Access in the Pilot panel. Only an explicit local click starts it."""

import json
import os
import queue
import re
import subprocess
import threading
import time
from pathlib import Path

from PySide6.QtCore import Qt, QTimer, Signal
from PySide6.QtWidgets import (
    QCheckBox,
    QFrame,
    QScrollArea,
    QHBoxLayout,
    QLabel,
    QMessageBox,
    QPushButton,
    QVBoxLayout,
    QWidget,
)

import desktop_locale as loc
import models
from assistant_engine import binary
from pilot_modes import interactive
from session_access import SessionSelection
from voice_hud import media_text as t


def title():
    return t("Windows access", "دسترسی ویندوز", "وصول Windows")


def grant_path():
    folder = Path(os.environ.get("LOCALAPPDATA", ""))
    if not folder.is_absolute():
        raise OSError("No Windows profile")
    return folder / "NabuCommander" / "Access" / "approval.json"


def paired():
    try:
        return grant_path().is_file()
    except OSError:
        return False


def forget():
    p = grant_path()
    if p.is_symlink() or any(
        k.is_symlink() or getattr(k, "is_junction", lambda: False)()
        for k in (p.parent, p.parent.parent)
    ):
        raise OSError("Unexpected grant location")
    p.unlink(missing_ok=True)


def launch(scopes):
    tool = binary()
    if not tool.is_file() or tool.is_symlink():
        raise OSError("Missing Pilot component")
    proc = subprocess.Popen(
        [str(tool), "access-panel"],
        cwd=tool.parent,
        creationflags=models.NO_WINDOW,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        bufsize=0,
    )
    try:
        proc.stdin.write((json.dumps(scopes) + "\n").encode("ascii"))
        return proc
    except OSError:
        proc.kill()
        proc.wait()
        raise


def pump(proc, events):
    try:
        with proc.stdout:
            for line in proc.stdout:
                if len(line) > 240:
                    continue
                try:
                    event = json.loads(line)
                    if isinstance(event, dict) and all(
                        isinstance(event.get(k), str) for k in ("event", "detail")
                    ):
                        events.put((event["event"], event["detail"]))
                except (ValueError, UnicodeError):
                    continue
    finally:
        events.put(("exit", ""))


class WindowsAccess(QWidget):
    state_changed = Signal()

    def __init__(self, parent=None):
        super().__init__(parent)
        self.proc = None
        self.prompt = None
        self.events = queue.SimpleQueue()
        self.last = 0
        self.phase = "idle"
        self.recent = ""
        self.timer = QTimer(self, interval=200)
        self.timer.timeout.connect(self.tick)
        self.setStyleSheet("""
        QFrame#accessCard{background:rgba(11,24,67,95);border:1px solid rgba(226,238,255,46);border-radius:13px}
        QLabel#accessTitle{font-size:24px;font-weight:bold;}
        QLabel#accessStatus{color:#a7f7e2;font-size:14px;font-weight:650}
        QLabel#accessDetail{color:#d9e7ff;font-size:13px}
        QCheckBox{font-size:15px;font-weight:600;spacing:10px;padding:2px}
        QCheckBox:focus,QPushButton:focus{border:2px solid #75f5df;border-radius:8px}
        QPushButton#danger{background:#802e50}
        QPushButton#action{background:#5844bc;font-weight:bold}
        QPushButton#action:hover{background:#6d5bd1}
        QPushButton:disabled{color:#c0cadf;background:rgba(0,0,0,30)}
        """)
        layout = QVBoxLayout(self)
        layout.setContentsMargins(6, 4, 6, 6)
        layout.setSpacing(9)

        def label(name):
            box = QLabel(objectName=name)
            box.setTextFormat(Qt.PlainText)
            box.setWordWrap(True)
            return box

        self.head = label("accessTitle")
        self.status = label("accessStatus")
        self.status.setAccessibleName("Windows Access")
        layout.addWidget(self.head)
        layout.addWidget(self.status)
        self.selection = SessionSelection()
        scroll = QScrollArea()
        scroll.setWidgetResizable(True)
        scroll.setStyleSheet("QScrollArea {border:0; background:transparent}")
        body = QWidget()
        cards = QVBoxLayout(body)
        cards.setContentsMargins(0, 0, 0, 0)
        scroll.setWidget(body)
        scroll.viewport().setAutoFillBackground(False)
        body.setAutoFillBackground(False)
        layout.addWidget(scroll, 1)
        self.cards = {}
        for key in ("files", "screen", "input", "apps", "display_off"):
            row = QFrame(objectName="accessCard")
            lines = QVBoxLayout(row)
            lines.setContentsMargins(13, 7, 13, 7)
            lines.setSpacing(3)
            box = QCheckBox()
            desc = label("accessDetail")
            if key != "display_off":
                box.setChecked(loc.prefs().value("windowsAccess/" + key, False, type=bool))
            box.toggled.connect(self.refresh)
            lines.addWidget(box)
            lines.addWidget(desc)
            self.cards[key] = (box, desc)
            cards.addWidget(row)
        cards.addStretch()
        self.tip = label("accessDetail")
        layout.addWidget(self.tip)
        bar = QHBoxLayout()
        layout.addLayout(bar)
        self.primary = QPushButton()
        self.primary.clicked.connect(self.toggle)
        self.select = QPushButton()
        self.select.clicked.connect(self.select_all)
        self.revoke = QPushButton()
        self.revoke.clicked.connect(self.remove)
        for w in (self.primary, self.select, self.revoke):
            bar.addWidget(w)
        self.refresh()

    def scopes(self):
        return {k: box.isChecked() for k, (box, _) in self.cards.items()}

    def refresh(self, *_):
        self.head.setText(title())
        rows = {
            "files": (
                t("Files and Downloads", "فایل‌ها و دانلودها", "الملفات والتنزيلات"),
                t(
                    "Browse fixed drives, edit text files and sync Downloads names to this account.",
                    "مرور درایوهای داخلی، ویرایش متن و ارسال نام دانلودها به همین حساب.",
                    "تصفح الأقراص وتحرير النصوص ومزامنة أسماء التنزيلات.",
                ),
            ),
            "screen": (
                t("Main screen", "تصویر صفحه", "الشاشة الرئيسية"),
                t(
                    "Share an image of the main display when requested.",
                    "با هر درخواست، تصویر نمایشگر اصلی برای همین حساب ارسال می‌شود.",
                    "مشاركة صورة من الشاشة الرئيسية عند الطلب.",
                ),
            ),
            "input": (
                t("Mouse and keyboard", "ماوس و صفحه‌کلید", "الفأرة ولوحة المفاتيح"),
                t(
                    "Clicks and typing can affect any foreground app.",
                    "کلیک و تایپ روی برنامهٔ فعال می‌تواند به اجرای فرمان منجر شود.",
                    "النقر والكتابة في التطبيق النشط قد يؤديان إلى تنفيذ أوامر.",
                ),
            ),
            "display_off": (
                t("Both monitors", "هر دو مانیتور", "الشاشتان"),
                t("Allow display standby for this session. Your PC stays on.",
                  "اجازهٔ خاموش کردن هر دو مانیتور در این نشست. کامپیوتر روشن می‌ماند.",
                  "السماح بإطفاء الشاشتين لهذه الجلسة. يبقى الحاسوب قيد التشغيل."),
            ),
            "apps": (
                t("Apps and sound", "برنامه‌ها و صدا", "التطبيقات والصوت"),
                t(
                    "Open approved apps and sites, adjust audio and read system diagnostics.",
                    "بازکردن برنامه‌های مجاز و سایت‌ها، کنترل صدا و بررسی وضعیت سیستم.",
                    "فتح التطبيقات والمواقع وتعديل الصوت وقراءة حالة النظام.",
                ),
            ),
        }
        running = self.proc is not None
        for k, (box, desc) in self.cards.items():
            box.setEnabled(not running)
            box.setText(rows[k][0])
            desc.setText(rows[k][1])
            box.setAccessibleDescription(rows[k][1])
        messages = {
            "idle": t("Disconnected", "اتصال قطع است", "غير متصل"),
            "opening": t(
                "Waiting for browser sign-in…",
                "در انتظار ورود از مرورگر…",
                "بانتظار تسجيل الدخول…",
            ),
            "pair": t("Confirm your account", "تأیید حساب", "تأكيد الحساب"),
            "waiting": t(
                "Approved locally · Waiting for the connection page",
                "تأیید محلی انجام شد · در انتظار صفحهٔ اتصال",
                "تمت الموافقة محلياً",
            ),
            "live": t(
                "Connected to the browser",
                "اتصال به مرورگر برقرار است",
                "متصل بالمتصفح",
            ),
            "busy": t(
                "Close the previous Access window and retry.",
                "پنجرهٔ نسخهٔ قبلی Access را ببند و دوباره وصل شو.",
                "أغلق نافذة الاتصال السابقة وحاول مجدداً.",
            ),
            "denied": t(
                "Access denied. Check the account or revoke the saved pairing.",
                "مجوز تأیید نشد. حساب را بررسی کن یا مجوز قبلی را لغو کن.",
                "تحقق من الحساب أو ألغِ الإذن السابق.",
            ),
            "timeout": t(
                "Browser not responding · Session stopped",
                "مرورگر پاسخ نداد · اتصال قطع شد",
                "توقفت الجلسة لعدم استجابة المتصفح",
            ),
            "locked": t(
                "Stopped on lock",
                "با قفل ویندوز اتصال قطع شد",
                "انتهت الجلسة عند القفل",
            ),
            "unconfigured": t(
                "This build has no private Windows Access site. Use a configured build.",
                "نشانی سایت خصوصی دسترسی ویندوز در این بسته تنظیم نشده است.",
                "لم يتم ضبط موقع وصول Windows الخاص في هذه النسخة.",
            ),
            "failed": t(
                "Connection failed. Check Pilot and the default browser.",
                "اتصال برقرار نشد. نصب پایلوت و مرورگر را بررسی کن.",
                "تحقق من تثبيت التطبيق والمتصفح.",
            ),
            "forgot": t(
                "Local permission removed",
                "مجوز ذخیره‌شده روی ویندوز حذف شد",
                "أُلغي الإذن المحلي",
            ),
            "remove_error": t(
                "Could not remove local permission",
                "حذف مجوز محلی انجام نشد",
                "تعذر إلغاء الإذن",
            ),
        }
        self.status.setText(
            messages[self.phase]
            + ("   ·   " + self.recent if self.recent and running else "")
        )
        self.tip.setText(
            t(
                "Keep the private connection tab open. Esc or Disconnect stops access. Closing Pilot ends the session.",
                "تب خصوصی اتصال باید باز بماند. با Esc، قطع اتصال یا خروج کامل از پایلوت، دسترسی متوقف می‌شود.",
                "اترك تبويب الاتصال مفتوحاً. اضغط Esc أو افصل الاتصال لإيقاف الجلسة.",
            )
        )
        self.primary.setText(
            t("Disconnect", "قطع اتصال", "قطع الاتصال")
            if running
            else t("Connect", "اتصال", "اتصال")
        )
        self.primary.setEnabled(running or any(self.scopes().values()))
        self.primary.setObjectName("danger" if running else "action")
        self.primary.style().unpolish(self.primary)
        self.primary.style().polish(self.primary)
        self.select.setEnabled(not running)
        self.select.setText(
            t("Restore selection", "انتخاب قبلی", "استعادة الاختيار")
            if self.selection.active
            else "Super Full Access"
        )
        self.revoke.setText(t("Revoke", "لغو مجوز", "إلغاء الإذن"))
        self.revoke.setEnabled(paired())
        self.state_changed.emit()

    def select_all(self):
        if self.proc:
            return
        if self.selection.active:
            self.selection.restore()
        else:
            self.selection.select(self.cards[key][0] for key in (
                "files", "screen", "input", "apps", "display_off"))
        self.refresh()

    def toggle(self):
        if self.proc:
            self.stop()
            return
        current = self.scopes()
        if not any(current.values()) or not interactive():
            return
        self.events = queue.SimpleQueue()
        self.recent = ""
        try:
            self.proc = launch(current)
        except OSError:
            self.stop("failed")
            return
        for k, v in current.items():
            if k != "display_off" and not self.selection.active:
                loc.prefs().setValue("windowsAccess/" + k, v)
        self.phase = "opening"
        self.last = time.monotonic()
        threading.Thread(
            target=pump, args=(self.proc, self.events), daemon=True
        ).start()
        self.timer.start()
        self.refresh()

    def confirm(self, code):
        if not re.fullmatch(r"[0-9a-f]{10}", code) or self.prompt is not None:
            self.stop("denied")
            return
        proc = self.proc
        self.phase = "pair"
        self.refresh()
        box = QMessageBox(self.window())
        self.prompt = box
        box.setWindowTitle("Nabu Pilot · " + title())
        box.setTextFormat(Qt.PlainText)
        box.setText(
            t(
                "Does this code match your private connection page?",
                "این کد با کد صفحهٔ خصوصی اتصالت یکسان است؟",
                "هل يطابق الرمز صفحة الاتصال الخاصة؟",
            )
            + "\n\n"
            + code
            + "\n\n"
            + t(
                "Allow the selected controls for this session and remember this account on this computer?",
                "دسترسی‌های انتخابی برای این نشست مجاز شوند و این حساب روی ویندوز به خاطر سپرده شود؟",
                "هل تسمح بالأذونات المحددة لهذه الجلسة مع تذكّر الحساب على الجهاز؟",
            )
        )
        box.setStandardButtons(QMessageBox.Yes | QMessageBox.No)
        box.setDefaultButton(QMessageBox.No)
        box.button(QMessageBox.Yes).setText(t("Allow", "اجازه می‌دهم", "سماح"))
        box.button(QMessageBox.No).setText(t("Cancel", "انصراف", "إلغاء"))

        def respond(_):
            if self.prompt is not box or self.proc is not proc:
                return
            self.prompt = None
            if (
                not box.clickedButton()
                or box.standardButton(box.clickedButton()) != QMessageBox.Yes
                or not interactive()
            ):
                self.stop("denied")
            else:
                try:
                    proc.stdin.write(("allow " + code + "\n").encode("ascii"))
                except OSError:
                    self.stop("failed")
            box.deleteLater()

        box.finished.connect(respond)
        box.open()

    def tick(self):
        if self.proc is None:
            return
        if not interactive():
            self.stop("locked")
            return
        now = time.monotonic()
        while not self.events.empty() and self.proc:
            key, info = self.events.get_nowait()
            if key == "approval":
                self.confirm(info)
            elif key == "paired":
                self.phase = "waiting"
                self.last = now
                self.refresh()
            elif key == "heartbeat":
                self.last = now
                if self.phase != "live":
                    self.phase = "live"
                    self.refresh()
            elif key == "activity":
                self.last = now
                self.recent = info if re.fullmatch("[a-z]{2,14}", info) else ""
                self.refresh()
            elif key == "ended":
                self.stop("forgot" if info == "revoke" else "idle")
            elif key in ("busy", "denied"):
                self.stop(key)
            elif key == "expired":
                self.stop("timeout")
            elif key == "unconfigured":
                self.stop("unconfigured")
            elif key in ("browser", "exit"):
                self.stop("failed")
        if self.proc and now - self.last > (
            100 if self.phase in ("opening", "pair") else 95
        ):
            self.stop("timeout")

    def stop(self, phase="idle"):
        self.timer.stop()
        p, self.proc = self.proc, None
        box, self.prompt = self.prompt, None
        if box:
            box.close()
            box.deleteLater()
        if p:
            try:
                p.stdin.write(b"stop\n")
            except OSError:
                pass
            try:
                p.stdin.close()
            except OSError:
                pass
            try:
                p.wait(timeout=0.5)
            except subprocess.TimeoutExpired:
                p.kill()
                p.wait(timeout=2)
        self.selection.restore()
        self.cards["display_off"][0].setChecked(False)
        self.phase = phase
        self.recent = ""
        self.refresh()

    def remove(self):
        if (
            QMessageBox.question(
                self,
                title(),
                t(
                    "Disconnect and forget the paired account on this computer?",
                    "اتصال را قطع کنم و مجوز ذخیره‌شدهٔ حساب را از این دستگاه حذف کنم؟",
                    "هل تريد قطع الاتصال وإلغاء إذن الحساب؟",
                ),
                QMessageBox.Yes | QMessageBox.No,
                QMessageBox.No,
            )
            != QMessageBox.Yes
        ):
            return
        self.stop()
        try:
            forget()
            self.phase = "forgot"
        except OSError:
            self.phase = "remove_error"
        self.refresh()
