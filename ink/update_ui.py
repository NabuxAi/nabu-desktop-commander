"""Non-blocking updates for an installed Pilot. No remote update controls."""

import queue
import threading
import time
from datetime import datetime

from PySide6.QtCore import QObject, Qt, QTimer
from PySide6.QtWidgets import (
    QCheckBox,
    QDialog,
    QHBoxLayout,
    QLabel,
    QPushButton,
    QVBoxLayout,
)

import desktop_locale as loc
import pilot_updates as updates


def t(en, fa, ar):
    return {"fa": fa, "ar": ar}.get(loc.LANG, en)


def ltr(text):
    return "\u2066" + text + "\u2069" if loc.rtl() else text


def title():
    return t("App updates", "به‌روزرسانی برنامه", "تحديثات التطبيق")


class Updater(QObject):
    def __init__(self, resident, store):
        super().__init__(resident.panel)
        self.resident = resident
        self.store = store
        self.reply = queue.SimpleQueue()
        self.busy = self.cancelled = False
        self.dialog = None
        self.message = ""
        self.poll = QTimer(self, interval=250)
        self.poll.timeout.connect(self.finish)
        self.apply = QTimer(self, interval=15000)
        self.apply.timeout.connect(self.apply_when_idle)
        self.timer = QTimer(self, interval=60 * 1000)
        self.timer.timeout.connect(self.schedule)
        self.timer.start()
        QTimer.singleShot(15000, self, self.schedule)

    def confirm_launch(self):
        if not self.resident.quitting:
            try:
                self.store.healthy()
                self.store.clean()
            except OSError:
                # A failed state write must not promote a trial to known-good.
                pass
            self.refresh()

    def apply_when_idle(self):
        state = self.store.state
        if not state.get("pending") or state.get("enabled", True) is not True:
            self.apply.stop()
            return
        ctl = self.resident
        bar, cloud, hud = ctl.bar, ctl.panel.cloud, ctl.hud
        session = bar.session
        media = getattr(hud, "media", None)
        access = ctl.panel.win_access
        if (
            self.busy
            or self.dialog
            or ctl.quitting
            or ctl.app.activeModalWidget()
            or ctl.app.activePopupWidget()
            or (ctl.panel.isVisible() and not ctl.panel.isMinimized())
            or cloud.worker
            or cloud.proc
            or (access is not None and access.proc is not None)
            or (media is not None and (
                media.active() or media.playing or media.searching or media.audio_busy
                or media.selection or media.shades
            ))
            or bar.isVisible()
            or bar.entry.text()
            or bar.cloud.isChecked()
            or bar.mic.isChecked()
            or bar.voice.isRunning()
            or session.threads
            or session.pending
            or session.busy
            or session.hidden
            or session.executing
            or session.dialog
            or any(
                getattr(hud, k, False)
                for k in (
                    "transfer",
                    "microphone_open",
                    "decoding",
                    "preparing",
                    "in_capture",
                    "in_pilot",
                )
            )
            or any(
                b.items or b.live or b.future or b.remote_items or b.pen
                for b in bar.boards.values()
            )
        ):
            return
        self.apply.stop()
        self.store.restart = True
        ctl.quit()

    def schedule(self):
        if self.store.due(time.time()):
            self.check()

    def save(self, **kwargs):
        try:
            self.store.save(**kwargs)
            return True
        except OSError:
            self.message = t(
                "Cannot save the update. Check free space.",
                "ذخیره نشد. فضای خالی را بررسی کن.",
                "تعذّر الحفظ. تحقق من المساحة المتاحة.",
            )
            return False

    def toggle(self, on):
        self.message = ""
        if self.save(
            **({"enabled": True} if on else {"enabled": False, "pending": None})
        ):
            if not on and self.busy:
                self.cancelled = True
            if on:
                self.schedule()
        self.refresh()

    def check(self):
        if (
            self.busy
            or self.resident.quitting
            or any(self.store.state.get(k) for k in ("restore", "trial", "pending"))
        ):
            return
        self.message = ""
        self.busy = True
        self.cancelled = False
        floor, reply = self.store.floor, self.reply

        def worker():
            try:
                reply.put(("ok", updates.download(floor)))
            except (OSError, TimeoutError):
                reply.put(("offline", None))
            except Exception:  # noqa: BLE001 - isolate package and cache errors from the desktop
                reply.put(("rejected", None))

        threading.Thread(target=worker, name="Pilot update check", daemon=True).start()
        self.poll.start()
        self.refresh()

    def finish(self):
        try:
            status, result = self.reply.get_nowait()
        except queue.Empty:
            return
        self.busy = False
        self.poll.stop()
        if self.cancelled or self.resident.quitting:
            self.refresh()
            return
        if status == "ok" and result:
            try:
                self.store.stage(*result)
            except OSError:
                status = "disk"
            except Exception:  # noqa: BLE001 - isolate package and cache errors from the desktop
                status = "rejected"
            else:
                if self.store.state.get("enabled", True) is True:
                    self.apply.start()
                self.refresh()
                return
        self.save(checked=time.time(), error=False if status == "ok" else status)
        self.refresh()

    def summary(self):
        s = self.store.state
        if self.message:
            return self.message
        if self.busy:
            return t(
                "Checking for updates…",
                "در حال بررسی به‌روزرسانی…",
                "جارٍ البحث عن تحديثات…",
            )
        if s.get("restore"):
            return t(
                "The previous version will open next time.",
                "دفعهٔ بعد نسخهٔ قبلی باز می‌شود.",
                "سيعمل الإصدار السابق عند الفتح التالي.",
            )
        if s.get("trial"):
            return t(
                "Checking this launch…",
                "در حال بررسی اجرای نسخهٔ جدید…",
                "جارٍ التحقق من التشغيل…",
            )
        if s.get("pending"):
            version = ltr(s["pending"]["version"])
            if not s.get("enabled", True):
                return t(
                    f"{version} is ready for the next launch.",
                    f"نسخهٔ {version} با اجرای بعدی فعال می‌شود.",
                    f"الإصدار {version} جاهز للتشغيل التالي.",
                )
            return t(
                f"{version} is ready. Pilot will restart automatically when idle.",
                f"نسخهٔ {version} آماده است. بعد از پایان کار، برنامه خودکار راه‌اندازی می‌شود.",
                f"الإصدار {version} جاهز. سيُعاد تشغيل التطبيق تلقائيًا عند الخمول.",
            )
        if s.get("error") == "offline":
            return t(
                "Could not reach GitHub. Try again later.",
                "اتصال به گیت‌هاب برقرار نشد. بعداً دوباره امتحان کن.",
                "تعذّر الاتصال بـ GitHub. حاول لاحقًا.",
            )
        if s.get("error") == "disk":
            return t(
                "Check disk space and folder access.",
                "فضای دیسک و دسترسی به پوشه را بررسی کن.",
                "تحقق من مساحة التخزين وصلاحية المجلد.",
            )
        if s.get("error"):
            return t(
                "Update rejected. Could not verify this release.",
                "تأیید بسته ممکن نبود. به‌روزرسانی رد شد.",
                "تعذّر التحقق من الإصدار. رُفض التحديث.",
            )
        if s.get("restored"):
            return t(
                "The previous working version was restored.",
                "نسخهٔ سالم قبلی بازیابی شد.",
                "تمت استعادة الإصدار السابق.",
            )
        if s.get("blocked") and updates.number(s["blocked"]) > updates.number(
            self.store.running
        ):
            return (
                t("Skipped", "نسخهٔ ردشده", "الإصدار المتخطّى") + "  " + ltr(s["blocked"])
            )
        if s.get("checked"):
            return t(
                "No newer compatible release found.",
                "نسخهٔ سازگار جدیدتری پیدا نشد.",
                "لا يوجد إصدار متوافق أحدث.",
            )
        return t("No checks yet.", "هنوز بررسی نشده.", "لم يتم التحقق بعد.")

    def change(self):
        try:
            if self.store.state.get("pending"):
                self.store.discard()
            elif self.store.state.get("restore"):
                self.store.save(restore=False)
            else:
                self.store.rollback()
        except OSError:
            self.message = t(
                "Could not save this choice.",
                "ثبت انتخاب ممکن نبود.",
                "تعذّر حفظ الاختيار.",
            )
        self.refresh()

    def show(self):
        if self.dialog:
            self.dialog.raise_()
            return
        d = self.dialog = QDialog(self.resident.panel)
        d.setWindowTitle(title())
        d.setMinimumWidth(420)
        d.setStyleSheet("""
        QDialog{background:#1b1438;}
        QLabel,QCheckBox{color:#eeeafa;font-size:14px;}
        QLabel#heading{font-size:20px;font-weight:600;}
        QLabel#detail{font-size:13px;color:#c2b9e3;}
        QLabel#result{background:#2c2450;border-radius:12px;padding:13px;}
        QPushButton{background:#3d3561;color:white;border-radius:10px;padding:9px 14px;}
        QPushButton#primary{background:#7044c9;} QPushButton:hover{background:#624d98;}
        QPushButton:disabled{color:#aa9fc5;background:#30294b;}
        """)
        box = QVBoxLayout(d)
        box.setContentsMargins(22, 20, 22, 20)
        box.setSpacing(14)

        def label(text, name):
            item = QLabel(text)
            item.setObjectName(name)
            item.setTextFormat(Qt.PlainText)
            item.setWordWrap(True)
            box.addWidget(item)
            return item

        label("Nabu Pilot   ·   " + self.store.running, "heading")
        self.result = label("", "result")
        self.last = label("", "detail")
        self.enabled = QCheckBox(
            t(
                "Automatically download and install updates",
                "دانلود و نصب خودکار به‌روزرسانی‌ها",
                "تنزيل التحديثات وتثبيتها تلقائيًا",
            )
        )
        self.enabled.toggled.connect(self.toggle)
        box.addWidget(self.enabled)
        label(
            t(
                "Pilot checks GitHub every hour and restarts when idle. Active sessions and drawings delay the restart.",
                "پایلوت ساعتی یک بار گیت‌هاب را بررسی می‌کند. نصب خودکار تا پایان جلسه و پاک کردن نقاشی‌ها صبر می‌کند.",
                "يتحقق من GitHub كل ساعة ويُعاد تشغيله بعد انتهاء الجلسات ومسح الرسومات.",
            ),
            "detail",
        )
        row = QHBoxLayout()
        box.addLayout(row)
        self.action = QPushButton()
        self.action.clicked.connect(self.change)
        row.addWidget(self.action)
        row.addStretch()
        self.manual = QPushButton(t("Check now", "بررسی الآن", "تحقق الآن"))
        self.manual.setObjectName("primary")
        self.manual.clicked.connect(self.check)
        row.addWidget(self.manual)
        close = QPushButton(t("Close", "بستن", "إغلاق"))
        close.clicked.connect(d.close)
        row.addWidget(close)
        self.refresh()
        loc.style(d)
        try:
            d.exec()
        finally:
            self.dialog = None
            d.deleteLater()

    def refresh(self):
        if not self.dialog:
            return
        s = self.store.state
        self.result.setText(self.summary())
        self.last.setVisible(bool(s.get("checked")))
        if s.get("checked"):
            self.last.setText(
                t("Last check", "آخرین بررسی", "آخر تحقق")
                + "   "
                + ltr(datetime.fromtimestamp(s["checked"]).strftime("%Y-%m-%d   %H:%M"))
            )
        self.enabled.blockSignals(True)
        self.enabled.setChecked(s.get("enabled", True))
        self.enabled.blockSignals(False)
        self.manual.setEnabled(
            not self.busy and not any(s.get(k) for k in ("trial", "restore", "pending"))
        )
        self.action.setVisible(bool(s.get("current") or s.get("pending")))
        self.action.setEnabled(not self.busy and not s.get("trial"))
        if s.get("pending"):
            self.action.setText(t("Skip this version", "رد این نسخه", "تخطّي الإصدار"))
        elif s.get("restore"):
            self.action.setText(t("Cancel rollback", "لغو بازگشت", "إلغاء الاستعادة"))
        else:
            self.action.setText(
                t("Restore previous", "بازگشت به قبلی", "استعادة السابق")
            )
