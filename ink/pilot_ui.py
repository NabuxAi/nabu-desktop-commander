"""Session controller. Guide never clicks. Automatic actions require a visible locally armed session."""

from desktop_locale import tr
import ctypes
import re
import os
import sys
import models
import pilot_modes as modes
import time
import numpy as np
from PySide6.QtCore import Qt, QObject, QTimer, QBuffer, QIODevice
from PySide6.QtGui import QCursor, QImage
from PySide6.QtWidgets import (
    QApplication,
    QComboBox,
    QHBoxLayout,
    QLabel,
    QPushButton,
    QMessageBox,
)
from commands import Command, normalize
from assistant_engine import infer, pilot, Worker
from setup_panel import Setup, load_settings


def sample(image):
    tiny = image.scaled(128, 80).convertToFormat(QImage.Format_Grayscale8)
    return np.frombuffer(tiny.constBits(), dtype="uint8").copy().reshape(80, 128)


def different(a, b, action):
    diff = np.abs(a.astype("int16") - b.astype("int16")) > 22
    if diff.mean() > 0.028:
        return True
    for suffix in ("", "2"):
        if "x" + suffix in action:
            x, y = int(action["x" + suffix] * 0.127), int(action["y" + suffix] * 0.079)
            if diff[max(0, y - 3) : y + 4, max(0, x - 4) : x + 5].mean() > 0.07:
                return True
    return False


def simple_task(text, pointer):
    t = normalize(text)
    x, y = pointer
    # Use an explicit pair of percentages. Do not silently fall back to the
    # current cursor on missing or out-of-range coordinates.
    location=re.fullmatch(r"(?:click at|کلیک کن روی|کلیک روی)\s+(\d{1,3})\s*(?:%|٪|درصد)[,،\s]+(\d{1,3})\s*(?:%|٪|درصد)",text.strip(),re.IGNORECASE)
    if location:
        px,py=map(int,location.groups())
        if max(px,py)>100:return None
        return dict(action="click",x=px*10,y=py*10,count=1,button="left")
    if ("کلیک" in t or "click" in t) and re.search(r"\d",text) and not t.startswith(("تایپ کن ","بنویس ","type ")):
        return None
    if t in (
        "اسکرول پایین",
        "برو پایین",
        "scroll down",
        "اسکرول بالا",
        "برو بالا",
        "scroll up",
    ):
        dy = -3 if "بالا" in t or "up" in t else 3
        return dict(action="scroll", x=x, y=y, dy=dy)
    if t in ("کلیک کن", "اینجا کلیک کن", "دوبار کلیک کن", "راست کلیک کن", "click"):
        return dict(
            action="click",
            x=x,
            y=y,
            count=2 if "دوبار" in t else 1,
            button="right" if "راست" in t else "left",
        )
    if t in ("اینتر", "اینتر بزن", "تب", "enter", "tab"):
        return dict(action="key", keys=["tab" if t in ("تب", "tab") else "enter"])
    for prefix in ("تایپ کن ", "بنویس ", "type "):
        if text.lower().startswith(prefix) and text[len(prefix) :].strip():
            return dict(action="type", text=text[len(prefix) :].strip())
    return None


def description(a):
    kind = a["action"]
    names = {
        "move": tr("حرکت نشانگر"),
        "drag": tr("کشیدن"),
        "click": tr("کلیک"),
        "scroll": tr("پیمایش"),
        "wait": tr("صبر"),
        "type": tr("تایپ"),
        "key": tr("کلید"),
        "done": tr("پایان"),
        "ask": tr("پرسش"),
    }
    label = names.get(kind, kind)
    if kind == "key":
        return label + "  " + "+".join(a["keys"])
    if "text" in a:
        return label + "  " + a["text"]
    if "x" in a:
        label += f"  ({a['x']}, {a['y']})"
    if kind == "click":
        label += f"   {a.get('button', 'left')} × {a.get('count', 1)}"
    if kind == "scroll":
        label += "  " + str(a["dy"])
    if kind == "drag":
        label += f"  →  ({a['x2']}, {a['y2']})"
    return label


def shortcut_state():
    """Poll only the dedicated shortcut and Esc. Never subscribe to a key stream."""
    if sys.platform == "win32":
        key = lambda code: bool(ctypes.windll.user32.GetAsyncKeyState(code) & 0x8000)
        return key(27), key(17) and key(16) and key(32)
    if sys.platform == "darwin":
        if not hasattr(shortcut_state, "cg"):
            shortcut_state.cg = ctypes.CDLL(
                "/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics"
            )
            shortcut_state.cg.CGEventSourceKeyState.restype = ctypes.c_bool
        key = lambda code: shortcut_state.cg.CGEventSourceKeyState(1, code)
        return key(53), (key(59) or key(62)) and (key(56) or key(60)) and key(49)
    return False, False


class Session(QObject):
    def __init__(self, bar, rows):
        super().__init__(bar)
        self.bar = bar
        self.settings = load_settings()
        self.generation = 0
        self.threads = set()
        self.mode = QComboBox()
        self.mode.addItems([tr("نقاشی"), tr("راهنمای صفحه"), tr("کار با کامپیوتر")])
        self.mode.setStyleSheet(
            "QComboBox{background:#243950;color:white;padding:6px;border-radius:7px;} "
            "QComboBox QAbstractItemView{background:#243950;color:white;}"
        )
        self.approve = QPushButton(tr("اجرای گام"))
        self.approve.setEnabled(False)
        self.approve.setStyleSheet(
            "QPushButton:enabled{background:#23745f;} QPushButton:disabled{color:#75859d;}"
        )
        self.stop_btn = QPushButton(tr("توقف"))
        self.stop_btn.setStyleSheet("background:#782c40;color:#fff")
        self.setup = QPushButton(tr("تنظیم مدل"))
        row = QHBoxLayout()
        for b in (self.mode, self.setup, self.approve, self.stop_btn):
            b.setFixedHeight(32)
            row.addWidget(b)
        rows.addLayout(row)
        self.info = QLabel()
        self.info.setTextFormat(Qt.PlainText)
        self.info.setWordWrap(True)
        self.info.setMaximumWidth(454)
        self.info.setMaximumHeight(92)
        self.info.setAlignment(Qt.AlignRight | Qt.AlignVCenter)
        self.info.hide()
        rows.addWidget(self.info)
        self.mode.currentIndexChanged.connect(self.change)
        self.stop_btn.clicked.connect(self.reset_screen_consent)
        self.stop_btn.clicked.connect(self.disarm)
        self.stop_btn.clicked.connect(bar.escape)
        self.setup.clicked.connect(lambda: self.configure())
        self.approve.clicked.connect(self.confirm)
        self.screen_grants = set()
        self.screen_declined = set()
        self.yolo_until = 0
        self.full = False
        self.checked_at = 0
        self.focus = None
        self.automatic = False
        self.prev = (False, False)
        self.last_esc = 0
        self.pending = self.job = self.dialog = None
        self.busy = self.hidden = self.executing = False
        self.watch = QTimer(self, interval=850)
        self.watch.timeout.connect(self.observe)
        self.until = 0
        self.observed = None
        self.keys = QTimer(self, interval=55)
        self.keys.timeout.connect(self.poll)
        self.keys.start()
        self.bar.voice.partial.connect(self.partial)
        self.bar.voice.engine = "vosk"

    def partial(self, text):
        if self.bar.mic.isChecked() and text and not self.pending:
            self.bar.tell(text[:80])

    def armed(self):
        return self.yolo_until > time.monotonic() and bool(
            self.settings.get("allow_desktop_control")
        )

    def disarm(self):
        if self.yolo_until:
            self.yolo_until = 0
            self.full = False
            self.stop()

    def reset_screen_consent(self):
        self.screen_grants.clear()
        self.screen_declined.clear()

    def poll(self):
        hud = getattr(self.bar.resident, "hud", None)
        listening = (
            self.bar.mic.isChecked()
            or getattr(hud, "resume_requested", False)
            or getattr(hud, "standby", False)
        )
        quick = getattr(hud, "media", None)
        quick_active = quick is not None and quick.active()
        if (
            self.yolo_until or listening or self.screen_grants or quick_active
        ) and time.monotonic() > self.checked_at:
            self.checked_at = time.monotonic() + 0.4
            if not modes.interactive():
                self.reset_screen_consent()
                self.disarm()
                if hud:
                    hud.transfer = None
                    hud.stop()
                    if self.bar.cloud.isChecked():
                        self.bar.cloud.click()
                self.bar.escape()
                return
        if self.yolo_until and not self.armed():
            self.disarm()
        if QApplication.activeModalWidget():
            return
        esc, toggle = shortcut_state()
        if esc and not self.prev[0]:
            if self.bar.resident and hasattr(self.bar.resident,"stop_windows"):
                self.bar.resident.stop_windows()
            if (
                self.yolo_until
                or quick_active
                or listening
                or self.screen_grants
                or self.screen_declined
            ):
                self.reset_screen_consent()
                self.disarm()
                if hud:
                    hud.transfer = None
                    hud.stop()
                self.bar.escape()
            now = time.monotonic()
            if now - self.last_esc < 1:
                if self.bar.resident and self.bar.resident.hud.isVisible():
                    self.bar.resident.park()
                else:
                    self.bar.escape()
            self.last_esc = now
        if toggle and not self.prev[1] and self.settings.get("shortcut", True):
            if self.compact() and (self.busy or self.pending or self.hidden):
                self.bar.resident.park()
            elif self.bar.resident and self.bar.resident.hud.isVisible():
                if self.bar.mic.isChecked():
                    self.bar.resident.park()
                else:
                    self.bar.resident.hud.start()
            elif self.busy or self.pending or self.bar.mic.isChecked():
                self.bar.escape()
            elif self.bar.resident:
                self.bar.resident.open_voice(True, self.mode.currentIndex())
            else:
                self.bar.show()
                self.bar.raise_()
                self.bar.activateWindow()
                self.bar.entry.setFocus()
        self.prev = (esc, toggle)
        if self.until and time.monotonic() >= self.until:
            self.stop(tr("پیگیری صفحه تمام شد"))
            if self.compact() and (
                self.compact().resume_requested or self.compact().standby
            ):
                self.compact().task_done()
            return
        if (
            self.busy
            and not self.hidden
            and not self.executing
            and self.job
            and not self.until
        ):
            if (
                QCursor.pos() - self.origin
            ).manhattanLength() > 18 and not self.bar.underMouse():
                self.stop(tr("حرکت ماوس، کار را متوقف کرد"))
        if self.pending and time.monotonic() > self.expires:
            self.stop(tr("پیشنهاد منقضی شد. دوباره دستور بده."))

    def show_info(self, text):
        self.info.setText(text[:320])
        if self.compact():
            self.compact().notice = text[:220]
        self.info.setToolTip(text)
        self.info.setVisible(bool(text))
        self.bar.adjustSize()

    def configure(self, owner=None, search=False):
        self.bar.escape()
        self.dialog = Setup(owner or self.bar)
        if search:
            QTimer.singleShot(0, self.dialog, self.dialog.search)
        self.dialog.acceptedSettings.connect(self.configured)
        self.dialog.exec()
        self.dialog.deleteLater()
        self.dialog = None

    def configured(self, settings):
        self.reset_screen_consent()
        self.settings = settings
        self.mode.setCurrentIndex(0)
        if not self.bar.voice.isRunning():
            self.bar.voice.engine = (
                settings["speech"] if self.mode.currentIndex() else "vosk"
            )
        self.bar.tell(tr("مدل\u200cها آماده\u200cاند"))

    def change(self, index):
        self.bar.escape()
        if index and self.bar.voice.isRunning():
            self.mode.setCurrentIndex(0)
            return
        if index == 2 and not self.settings.get("allow_desktop_control"):
            self.mode.setCurrentIndex(0)
            self.show_info(tr("در «تنظیم مدل» اجازهٔ کنترل محلی را فعال کن"))
            return
        # Reuse a local decision only within this visible compact session.
        compact = self.compact()
        remembered = compact and index in self.screen_grants
        if index and not remembered and not (index == 2 and self.armed()):
            if compact and index in self.screen_declined:
                self.mode.setCurrentIndex(0)
                return
            answer = QMessageBox.question(
                self.bar,
                "Nabu Pilot",
                tr(
                    "برای این جلسه تصویر نمایشگر اصلی فقط روی دستگاه پردازش می\u200cشود. هر تصویر و متن فرمان در پوشهٔ موقت ذخیره و بعد از پردازش حذف می\u200cشود. "
                )
                + (
                    tr("اجرای هر کلیک، کلید یا تایپ نیاز به تأیید تو دارد. ")
                    if index == 2
                    else tr("در حالت راهنما کلیکی انجام نمی\u200cشود. ")
                )
                + tr("ادامه می\u200cدهی؟"),
                QMessageBox.Yes | QMessageBox.No,
                QMessageBox.No,
            )
            if answer != QMessageBox.Yes:
                if compact:
                    self.screen_declined.add(index)
                self.mode.setCurrentIndex(0)
                return
            if compact:
                self.screen_grants.add(index)
        self.bar.voice.engine = self.settings["speech"] if index else "vosk"
        self.bar.entry.setPlaceholderText(
            tr("کاری که می\u200cخواهی را بنویس و Enter بزن")
            if index
            else tr("مثلاً «بالا سمت راست ستاره بکش»  ↵")
        )
        self.bar.tell(
            tr("حالت نقاشی")
            if not index
            else tr("نمایشگر اصلی · ") + self.bar.voice.engine
        )
        self.show_info(
            tr("برای تشخیص صفحه «تنظیم مدل» را باز کن")
            if index and not self.settings.get("vision")
            else ""
        )

    def worker(self, fn, on_success):
        worker = Worker(self, fn)
        self.threads.add(worker)
        gen = self.generation
        self.job = worker
        worker.success.connect(
            lambda result: on_success(result) if self.generation == gen else None
        )
        worker.failure.connect(
            lambda err: self.fail(err) if self.generation == gen else None
        )
        worker.finished.connect(lambda: self.cleanup(worker))
        worker.start()

    def cleanup(self, worker):
        self.threads.discard(worker)
        if self.job is worker:
            self.job = None
        worker.deleteLater()

    def fail(self, error):
        self.stop(tr("گام اجرا نشد"))
        self.show_info(error)
        if self.compact():
            self.compact().problem(error)

    def stop(self, why=""):
        self.watch.stop()
        self.until = 0
        self.observed = None
        self.generation += 1
        for job in self.threads:
            job.cancel.set()
        self.job = None
        self.pending = None
        self.automatic = False
        self.executing = self.busy = False
        self.approve.setEnabled(False)
        self.restore()
        self.clear_hint()
        if self.compact():
            self.bar.hide()
            if why:
                self.compact().notice = why
        if why or self.info.text():
            self.show_info(why)

    def clear_hint(self):
        for b in self.bar.boards.values():
            b.hint = None
            b.update()

    def delayed(self, ms, fn):
        gen = self.generation
        QTimer.singleShot(ms, self, lambda: fn() if gen == self.generation else None)

    def compact(self):
        hud = getattr(self.bar.resident, "hud", None)
        return hud if getattr(hud, "in_pilot", False) else None

    def hide(self):
        self.hidden = True
        if self.compact():
            self.compact().capture(True)
        for board in self.bar.boards.values():
            board.hide()
        self.bar.hide()

    def restore(self):
        if self.hidden:
            self.hidden = False
            for board in self.bar.boards.values():
                board.show()
            if self.compact():
                self.compact().capture(False)
            else:
                self.bar.show()
                self.bar.raise_()

    def request(self, text):
        if normalize(text) in {
            "توقف",
            "بس کن",
            "بایست",
            "لغو",
            "stop",
            "گوش نده",
            "میکروفون خاموش",
        }:
            self.bar.escape()
            return True
        if not text or self.executing:
            return False
        self.stop()
        if self.bar.bucket.isChecked():self.bar.bucket.click()
        if self.bar.pen.isChecked():
            self.bar.pen.click()
        if self.mode.currentIndex() == 1 and self.settings.get("follow"):
            self.until = time.monotonic() + 60
        self.task = text[:500]
        self.history = []
        self.last_action = None
        self.next()
        return True

    def observe(self):
        remaining = int(self.until - time.monotonic())
        if remaining <= 0:
            self.stop(tr("پیگیری صفحه تمام شد"))
            if self.compact() and (
                self.compact().resume_requested or self.compact().standby
            ):
                self.compact().task_done()
            return
        if self.busy or self.hidden or QApplication.activeModalWidget():
            return
        self.bar.tell((tr("پیگیری صفحه • ") + f"{remaining}" + tr(" ثانیه")))
        try:
            image = self.frame()
        except Exception as err:
            self.fail(str(err))
            return
        scene = sample(image)
        # Ignore toolbar and countdown changes in this display fingerprint.
        rect = self.bar.frameGeometry().intersected(self.geometry)
        if not rect.isEmpty():
            left = max(
                0,
                int((rect.left() - self.geometry.left()) * 128 / self.geometry.width())
                - 2,
            )
            top = max(
                0,
                int((rect.top() - self.geometry.top()) * 80 / self.geometry.height())
                - 2,
            )
            right = (
                int((rect.right() - self.geometry.left()) * 128 / self.geometry.width())
                + 3
            )
            bottom = (
                int((rect.bottom() - self.geometry.top()) * 80 / self.geometry.height())
                + 3
            )
            scene[top:bottom, left:right] = 0
        if self.observed is not None and different(self.observed, scene, {}):
            self.observed = None
            self.next()
        else:
            self.observed = scene

    def next(self):
        if self.full and len(self.history) >= 40:
            self.stop("Full · 40 steps")
            return
        if not self.full and len(self.history) >= 10:
            self.stop(tr("۱۰ گام تمام شد. ادامه را مشخص کن."))
            return
        self.busy = True
        self.origin = QCursor.pos()
        self.screen = QApplication.primaryScreen()
        self.geometry = self.screen.geometry()
        self.clear_hint()
        self.hide()
        self.delayed(190, self.capture)

    def frame(self):
        if (
            QApplication.primaryScreen() != self.screen
            or self.screen.geometry() != self.geometry
        ):
            raise RuntimeError(tr("نمایشگر تغییر کرده است"))
        img = self.screen.grabWindow(0).toImage()
        if img.isNull():
            raise RuntimeError(tr("مجوز ضبط صفحه را بررسی کن"))
        img = img.scaled(1280, 1024, Qt.KeepAspectRatio, Qt.SmoothTransformation)
        if sample(img).std() < 1.2:
            raise RuntimeError(tr("تصویر خالی است. مجوز ضبط صفحه را بررسی کن."))
        return img

    def capture(self):
        try:
            image = self.frame()
            self.sample = sample(image)
            self.focus = modes.foreground()
        except Exception as error:
            self.fail(str(error))
            return
        self.restore()
        pos = self.origin - self.geometry.topLeft()
        pointer = [
            max(0, min(1000, round(v * 1000 / max(1, lim - 1))))
            for v, lim in (
                (pos.x(), self.geometry.width()),
                (pos.y(), self.geometry.height()),
            )
        ]
        self.simple = simple_task(self.task, pointer)
        if self.simple:
            self.proposal({"action": self.simple})
            return
        if not self.settings.get("vision"):
            self.stop(tr("مدل بینایی نصب نشده. «تنظیم مدل» را باز کن."))
            return
        data = QBuffer()
        data.open(QIODevice.WriteOnly)
        image.save(data, "PNG")
        png = bytes(data.data())
        data.close()
        self.show_info(
            (
                tr("گام ")
                + f"{len(self.history) + 1}"
                + tr("  •  تحلیل محلی صفحه    |    ")
                + f"{self.task}"
            )
        )
        task, history, settings = self.task, list(self.history), dict(self.settings)
        self.worker(
            lambda cancel, _: infer(task, png, pointer, history, settings, cancel),
            self.proposal,
        )

    def proposal(self, reply):
        self.busy = False
        a = reply["action"]
        kind = a["action"]
        info = "\n".join(
            filter(
                None,
                [reply.get("observation", ""), reply.get("label", ""), description(a)],
            )
        )
        if kind in ("ask", "done"):
            if self.compact():
                self.compact().notice = info
                self.compact().show_state("done" if kind == "done" else "approval")
            self.stop(info)
            if kind == "done" and self.compact():
                self.compact().task_done()
            return
        if kind == "wait":
            self.show_info(info)
            self.history.append("wait")
            self.delayed(min(a["ms"], 3500), self.next)
            return
        if self.last_action == a:
            self.stop(tr("مدل یک گام را تکرار کرد. دستور را اصلاح کن."))
            return
        if "x" in a:
            b = self.bar.boards.get(self.screen)
            if b:
                b.mark(
                    Command("arrow", "yellow", a["x"] / 1000, a["y"] / 1000, "small")
                )
        self.show_info(self.task + "\n" + info)
        if self.mode.currentIndex() == 2 and self.settings.get("allow_desktop_control"):
            self.pending = a
            self.expires = time.monotonic() + 40
            self.automatic = not (a["action"]=="click" and re.search(r"\d",self.task)) and self.armed() and modes.can_automate(
                a, self.full, self.task, info
            )
            if self.automatic:
                self.clear_hint()
                self.hide()
                self.delayed(230, self.check_and_act)
                return
            self.approve.setEnabled(True)
            if self.compact():
                # Only expand for explicit approval. A click on the mini icon
                # never authorizes an action. Keep the target unobscured for capture.
                self.bar.home()
                self.bar.move(self.bar.x(), self.bar.y() + 38)
                self.bar.show()
                self.bar.raise_()
                self.compact().sync()
        else:
            if self.compact():
                self.compact().show_state("done")
            if self.until > time.monotonic() and not self.simple:
                self.observed = None
                self.watch.start()
                self.bar.tell(tr("پیگیری تغییر صفحه فعال است"))
            else:
                if self.compact() and (
                    self.compact().resume_requested or self.compact().standby
                ):
                    self.delayed(2400, self.compact().task_done)
                else:
                    self.delayed(14000, self.clear_hint)

    def confirm(self):
        a = self.pending
        if not a or self.mode.currentIndex() != 2 or time.monotonic() > self.expires:
            self.stop()
            return
        if a["action"] in ("type", "key", "drag"):
            box = QMessageBox(self.bar)
            box.setTextFormat(Qt.PlainText)
            box.setText(tr("این گام در برنامهٔ مقصد اجرا شود؟\n") + description(a))
            box.setStandardButtons(QMessageBox.Yes | QMessageBox.No)
            box.setDefaultButton(QMessageBox.No)
            if box.exec() != QMessageBox.Yes or self.pending is not a:
                self.stop()
                return
        self.approve.setEnabled(False)
        self.clear_hint()
        self.hide()
        self.delayed(230, self.check_and_act)

    def check_and_act(self):
        a = self.pending
        if (
            not a
            or time.monotonic() > self.expires
            or (self.automatic and not self.armed())
        ):
            self.stop()
            return
        try:
            if self.automatic and (
                not self.focus
                or self.focus != modes.foreground()
                or not modes.interactive()
            ):
                self.stop(tr("صفحه تغییر کرد. فرمان قبلی اجرا نشد."))
                return
            if different(self.sample, sample(self.frame()), a):
                self.stop(tr("صفحه تغییر کرد. فرمان قبلی اجرا نشد."))
                return
        except Exception as err:
            self.fail(str(err))
            return
        self.pending = None
        self.executing = True
        self.last_action = a
        origin = QCursor.pos()
        self.pointer_start = origin
        if "x" in a and a["action"] != "drag":
            self.glide(a, 0)
        else:
            self.apply(a)

    def glide(self, a, step):
        if self.automatic and not self.armed():
            self.stop()
            return
        if (QCursor.pos() - self.pointer_start).manhattanLength() > 12:
            self.executing = False
            self.stop(tr("تو کنترل را در دست گرفتی"))
            return
        if step >= 14:
            self.apply(a)
            return
        g = self.geometry
        target = g.topLeft()
        target.setX(g.left() + round((g.width() - 1) * a["x"] / 1000))
        target.setY(g.top() + round((g.height() - 1) * a["y"] / 1000))
        self.pointer_start += (target - self.pointer_start) / (14 - step)
        QCursor.setPos(self.pointer_start)
        self.delayed(
            max(10, self.settings.get("speed", 650) // 14),
            lambda: self.glide(a, step + 1),
        )

    def apply(self, a):
        automatic = self.automatic
        until = self.yolo_until
        full = self.full
        focus = self.focus
        if automatic and (
            not self.armed() or (not full and a["action"] not in ("move", "scroll"))
        ):
            self.stop()
            return

        def send(cancel, _):
            if cancel.is_set():
                return
            config = os.environ.get("NABU_INK_AGENT_CONFIG")
            if not config:
                from cloud_panel import enrollment

                config = enrollment() or models.CACHE / "settings.json"
            if cancel.is_set():
                return
            if automatic:
                if (
                    time.monotonic() >= until
                    or cancel.is_set()
                    or not modes.interactive()
                    or not focus
                    or modes.foreground() != focus
                ):
                    return
                if full:
                    return pilot(
                        dict(
                            op="session",
                            action=a,
                            session_until_ms=int(time.time() * 1000) + 4500,
                        ),
                        config,
                    )
                return pilot(dict(op="navigate", action=a), config)
            return pilot(dict(op="apply", action=a, confirmed=True), config)

        self.worker(send, self.applied)

    def applied(self, result):
        self.executing = False
        self.restore()
        if not result or not result.get("applied"):
            self.stop(tr("گام تأیید نشد"))
            return
        if self.compact():
            self.compact().show_state("done")
        self.history.append(description(self.last_action))
        self.show_info(tr("گام اجرا شد    •    ") + self.history[-1])
        if not self.simple:
            self.delayed(650, self.next)
        elif self.compact() and (
            self.armed() or self.compact().standby or self.compact().resume_requested
        ):
            self.automatic = False
            self.compact().task_done()
