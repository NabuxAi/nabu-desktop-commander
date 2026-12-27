"""A small, text-free voice control for macOS and Windows."""

import math
import sys
import json
import models
import pilot_modes as modes
import time
from collections import deque
from PySide6.QtCore import Qt, QTimer, QPoint, QRectF, QPointF
from PySide6.QtGui import (
    QColor,
    QPainter,
    QPen,
    QLinearGradient,
    QKeySequence,
    QShortcut,
)
from PySide6.QtWidgets import QApplication, QWidget, QMenu, QInputDialog, QMessageBox
from PySide6.QtGui import QCursor
import desktop_locale as loc
import ready_cue
from localized_commands import adapt
from commands import parse
from voice_hud import launch_approved, open_target, QuickMedia, media_request


def top_center(area, size):
    # The available area excludes the menu bar, notch and docked taskbars.
    return QPoint(area.x() + (area.width() - size.width()) // 2, area.top() + 8)


class CompactVoice(QWidget):
    def __init__(self, ctl):
        super().__init__(
            None,
            Qt.Tool
            | Qt.FramelessWindowHint
            | Qt.WindowStaysOnTopHint
            | Qt.NoDropShadowWindowHint,
        )
        self.setWindowTitle("Nabu Pilot")
        self.setAttribute(Qt.WA_TranslucentBackground)
        self.setAttribute(Qt.WA_ShowWithoutActivating)
        self.setAttribute(Qt.WA_MacAlwaysShowToolWindow)
        self.setFixedSize(76, 32)
        self.setCursor(Qt.PointingHandCursor)
        self.setWindowIcon(ctl.icon)
        self.ctl = ctl
        self.bar = ctl.bar
        self.media = QuickMedia(self)
        self.chrome_busy = False
        self.standby = False
        self.intent = 0
        self.transfer = None
        self.phase = "idle"
        self.samples = deque([0.0] * 7, maxlen=7)
        self.notice = ""
        self.flash_until = 0.0
        self.flash = ""
        self.connected_screen = None
        self.microphone_open = False
        self.resume_requested = False
        self.decoding = False
        self.preparing = False
        self.in_pilot = False
        self.in_capture = False
        self.t0 = time.monotonic()
        self.pulse = QTimer(self, interval=40)
        self.pulse.timeout.connect(self.sync)
        voice = self.bar.voice
        voice.level.connect(self.level)
        voice.active.connect(self.ready)
        voice.error.connect(self.problem)
        voice.decoding.connect(self.transcribing)
        voice.finished.connect(self.finished)
        self.shortcut = QShortcut(QKeySequence("Esc"), self, activated=ctl.park)
        self.sync()

    def auto_start(self):
        return loc.prefs().value("voiceOnOpen", False, type=bool)

    def anchor(self, *args):
        screen = self.connected_screen
        if screen and screen in QApplication.screens():
            self.move(top_center(screen.availableGeometry(), self.size()))

    def select_screen(self):
        screen = QApplication.screenAt(QCursor.pos()) or QApplication.primaryScreen()
        if screen != self.connected_screen:
            if self.connected_screen in QApplication.screens():
                self.connected_screen.availableGeometryChanged.disconnect(self.anchor)
            self.connected_screen = screen
            screen.availableGeometryChanged.connect(self.anchor)
            self.setScreen(screen)
        self.anchor()

    def show_center(self, listen, mode):
        self.intent = mode
        self.in_pilot = False
        self.transfer = None
        self.flash_until = 0
        self.notice = ""
        self.select_screen()
        self.show()
        self.anchor()
        self.raise_()
        self.pulse.start()
        self.sync()
        if listen:
            self.start()

    def start(self):
        b = self.bar
        if self.in_pilot:
            if b.session.pending or b.session.busy or b.session.hidden:
                return
            if b.session.executing:
                return
            self.task_done()
            if self.standby:
                return
        if not self.isVisible() or b.voice.isRunning() or not b.mic.isEnabled():
            return
        self.notice = ""
        self.flash_until = 0
        b.voice.engine = loc.engine(b.session.settings.get("speech", "vosk"))
        from accessibility import begin,enabled
        if enabled() and not begin(self):return
        b.voice.app_names = list(self.ctl.panel.cloud.apps)
        if self.standby:
            b.voice.continuous.set()
        else:
            b.voice.continuous.clear()
        self.resume_requested = False
        self.preparing = True
        b.mic.click()
        self.sync()

    def stop(self):
        self.media.until = 0
        self.media.cancel_selection()
        if self.transfer is None:
            self.resume_requested = False
            self.standby = False
            self.bar.voice.continuous.clear()
        if self.bar.mic.isChecked():
            self.bar.mic.click()
        self.samples = deque([0.0] * 7, maxlen=7)
        self.preparing = self.decoding = False
        self.sync()

    def level(self, v):
        if self.microphone_open:
            self.samples.append(max(0, min(1, v)))

    def ready(self):
        self.preparing = False
        self.microphone_open = True
        self.sync()

    def transcribing(self, active):
        self.decoding = bool(active) and self.bar.mic.isChecked()
        self.sync()

    def problem(self, why):
        if not self.isVisible():
            return
        self.notice = str(why)[:230]
        self.show_state("error", 5)

    def show_state(self, name, duration=1.1):
        self.flash = name
        self.flash_until = time.monotonic() + duration
        self.sync()

    def finished(self):
        self.preparing = self.decoding = self.microphone_open = False
        self.sync()
        if not self.transfer and not self.in_pilot:
            if self.media.until==float("inf"):self.media.until=0
            self.standby = False
            self.bar.voice.continuous.clear()
        if self.isVisible() and self.transfer:
            # Qt can notify the GUI before the worker completes its cleanup.
            if self.bar.voice.isRunning():
                QTimer.singleShot(15, self, self.finished)
                return
            mode, text = self.transfer
            self.transfer = None
            self.handoff(mode, text)

    def sync(self):
        session = self.bar.session
        if self.in_pilot and session.executing:
            state = "working"
        elif self.chrome_busy:
            state = "working"
        elif self.in_pilot and session.pending:
            state = "approval"
        elif (
            self.transfer
            or self.decoding
            or self.preparing
            or (self.in_pilot and session.busy)
        ):
            state = "thinking"
        elif time.monotonic() < self.flash_until:
            state = self.flash
        elif self.microphone_open and self.bar.mic.isChecked():
            state = "listening"
        else:
            state = "idle"
        self.phase = state
        self.setAccessibleName("Nabu Pilot · " + loc.label(state))
        self.setAccessibleDescription(
            loc.label("stop" if self.bar.mic.isChecked() else "start")
        )
        if self.isVisible():
            self.pulse.setInterval(250 if state == "idle" else 40)
            self.update()

    def mouseReleaseEvent(self, event):
        if event.button() == Qt.LeftButton and self.rect().contains(
            event.position().toPoint()
        ):
            if self.bar.mic.isChecked():
                self.stop()
            elif self.in_pilot and (self.bar.session.pending or self.bar.session.busy):
                self.ctl.park()
            else:
                self.start()

    def use_persian(self, on):
        if self.bar.mic.isChecked():
            self.stop()
        self.bar.session.reset_screen_consent()
        loc.set_tiny("fa" if on else "")
        self.notice = "فارسی · TinyASR" if on else loc.LABELS[loc.LANG]["name"]
        self.sync()

    def drawing(self, on):
        if self.bar.cloud.isChecked() != on:
            self.bar.cloud.click()
        if on and not self.bar.cloud.isChecked():
            self.problem("MCP offline")
        self.update()

    def chrome_command(self, command):
        from chrome_link import invoke
        from assistant_engine import Worker

        if self.chrome_busy:
            return
        self.chrome_busy = True
        session = self.bar.session
        worker = Worker(session, lambda cancel, _: invoke(command, cancel))
        session.threads.add(worker)

        def complete(result):
            if self.bar.isVisible() and not worker.cancel.is_set():
                self.bar.tell(
                    "Chrome ✓" if result.get("ok") else result.get("error", "Chrome")
                )
            elif self.isVisible() and not worker.cancel.is_set():
                if result.get("ok"):
                    self.show_state("done")
                else:
                    self.problem(result.get("error", "Chrome"))

        def finished():
            self.chrome_busy = False
            session.cleanup(worker)

        worker.success.connect(complete)
        worker.failure.connect(lambda err: self.problem(str(err)))
        worker.finished.connect(finished)
        worker.start()

    def copy_chrome(self):
        from chrome_link import config

        QApplication.clipboard().setText(
            json.dumps(config(), indent=2, ensure_ascii=False)
        )
        self.show_state("done")

    def copy_checks(self):
        from windows_checks import config
        try:setup=config(loc.LANG=="fa")
        except OSError as err:
            self.problem(str(err))
            return
        QApplication.clipboard().setText(json.dumps(setup,indent=2,ensure_ascii=False))
        self.show_state("done")

    def run_check(self,name):
        from windows_checks import Review,Approval
        self.bar.session.disarm()
        Review(name,Approval(),fa=loc.LANG=="fa",local=True,parent=self).exec()

    def copy_mcp(self):
        from assistant_engine import binary

        path = binary()
        if not path.is_file():
            self.problem("MCP helper missing")
            return
        config = {
            "mcpServers": {"nabu-ink": {"command": str(path), "args": ["ink-mcp"]}}
        }
        QApplication.clipboard().setText(
            json.dumps(config, indent=2, ensure_ascii=False)
        )
        self.show_state("done")

    def task_done(self):
        self.in_pilot = False
        self.bar.session.mode.setCurrentIndex(0)
        self.bar.hide()
        self.sync()
        if self.standby or self.resume_requested:
            QTimer.singleShot(
                200,
                self,
                lambda: (
                    self.start()
                    if (self.standby or self.resume_requested)
                    and self.isVisible()
                    and not self.in_pilot
                    and modes.interactive()
                    else None
                ),
            )

    def listen_always(self, on):
        if not on:
            self.stop()
            return
        if not modes.interactive():
            return
        msg = (
            "میکروفون تا توقف، پنهان کردن یا قفل ویندوز روشن می‌ماند. صدا روی دستگاه پردازش می‌شود. قبل از هر فرمان بگو «نابو». صدای افراد دیگر هم ممکن است فرمان بدهد. برای توقف Esc بزن."
            if loc.LANG == "fa"
            else "Keep the visible microphone on until stopped, hidden or locked? Processing is local. Begin each command with Nabu. Other speakers can also trigger it. Esc stops listening."
        )
        if (
            QMessageBox.question(
                self,
                "Nabu Pilot · 24/7",
                msg,
                QMessageBox.Yes | QMessageBox.No,
                QMessageBox.No,
            )
            != QMessageBox.Yes
        ):
            return
        if not self.isVisible() or not modes.interactive():
            return
        self.standby = True
        self.bar.voice.continuous.set()
        if self.bar.mic.isChecked():
            self.bar.countdown.stop()
            self.bar.timer_label.setText("● 24/7")
        else:
            self.start()

    def startup_changed(self, on):
        try:
            modes.set_autostart(on)
            self.show_state("done")
        except Exception:
            self.problem("Check the installed Nabu Pilot shortcut")

    def local_policy(self, enable):
        from cloud_panel import enrollment
        import pilot_access
        from launch_settings import ask, tr
        from setup_panel import load_settings, save_settings

        s = self.bar.session
        try:
            path = enrollment()
            before = load_settings()
            cfg = {}
            if path:
                raw, cfg = pilot_access.read_config(path)
            if (
                enable
                and before.get("allow_desktop_control")
                and (not path or cfg.get("allow_desktop_control") is True)
            ):
                s.settings.update(before)
                return True
            if not enable:
                s.disarm()
            msg = (
                tr(
                    "Allow desktop control by local Pilot tools? This setting stays on until revoked. Full and YOLO still need separate session approval. No cloud input or terminal permission is added.",
                    "اجازهٔ کنترل دسکتاپ به ابزارهای محلی پایلوت داده شود؟ این تنظیم تا لغو باقی می‌ماند. Full و YOLO همچنان فعال‌سازی جدا می‌خواهند. مجوز تایپ از راه دور یا ترمینال اضافه نمی‌شود.",
                )
                if enable
                else tr(
                    "Disable local Pilot desktop control?",
                    "کنترل محلی دسکتاپ برای پایلوت غیرفعال شود؟",
                )
            )
            if path:
                msg += (
                    "\n\n"
                    + tr(
                        "This also changes allow_desktop_control in the linked local profile for device ",
                        "مجوز allow_desktop_control در پروفایل محلی دستگاه هم تغییر می‌کند. شناسهٔ پایانی ",
                    )
                    + cfg["device_id"][-6:]
                )
            if not ask(msg):
                return False
            if load_settings() != before:
                raise ValueError("Settings changed")
            # Save Pilot settings first. The existing agent policy is checked
            # again by the helper for every individual OS action.
            save_settings(dict(before, allow_desktop_control=enable))
            try:
                if path and cfg.get("allow_desktop_control", False) != enable:
                    pilot_access.update_permission(
                        path, raw, "allow_desktop_control", enable
                    )
            except Exception:
                save_settings(before)
                raise
            s.settings.update(load_settings())
            return True
        except Exception:
            self.problem(
                tr(
                    "Check your local Commander profile and Model settings.",
                    "پروفایل محلی کامندر و تنظیم مدل را بررسی کن.",
                )
            )
            return False

    def yolo(self, on, full=False):
        s = self.bar.session
        if not on:
            s.disarm()
            return
        if ready_cue.WINDOWS and not self.local_policy(True):
            return
        if not s.settings.get("allow_desktop_control"):
            self.problem(loc.label("models"))
            self.ctl.configure()
            return
        msg = (
            "تا ۱۰ دقیقه تصویر صفحه روی همین دستگاه تحلیل می‌شود. حرکت ماوس و اسکرول بدون تأیید انجام می‌شود. کلیک، تایپ، کشیدن و کلیدها تأیید می‌خواهند. برای توقف Esc بزن."
            if loc.LANG == "fa"
            else "For up to 10 minutes Pilot can analyze the screen locally and move or scroll without asking again. Clicks, typing, drags and keys still need approval. Press Esc to stop."
        )
        if full:
            msg = (
                "با انتخاب Full، برنامه تا توقف یا قفل ویندوز صفحه را برای هر فرمان تحلیل می‌کند و می‌تواند بدون پرسیدن کلیک کند، بنویسد، بکشد، اسکرول کند و کلیدهای پیمایش را بزند. تشخیص ممکن است اشتباه باشد. روی صفحه‌های حساس استفاده نکن. توقف با Esc."
                if loc.LANG == "fa"
                else "Full analyzes the screen on request and can click, drag, type, move, scroll and use navigation keys without asking each time until stopped or locked. Mistakes can affect open apps. Avoid sensitive screens. Press Esc to stop."
            )
        if (
            QMessageBox.question(
                self,
                "Nabu Pilot · " + ("Full" if full else "YOLO"),
                msg,
                QMessageBox.Yes | QMessageBox.No,
                QMessageBox.No,
            )
            == QMessageBox.Yes
            and self.isVisible()
            and modes.interactive()
        ):
            s.full = full
            s.yolo_until = float("inf") if full else time.monotonic() + 600
            self.sync()

    def make_menu(self):
        menu = QMenu(self)
        menu.setLayoutDirection(Qt.RightToLeft if loc.rtl() else Qt.LeftToRight)
        menu.setStyleSheet(
            "QMenu{menu-scrollable:1;background:#17192a;color:#f8f9ff;border:1px solid #444760;border-radius:11px;padding:5px;font-size:14px} QMenu::item{padding:7px 24px;border-radius:7px} QMenu::item:selected{background:#53419b} QMenu::separator{background:#393851;height:1px;margin:5px 8px}"
        )
        if self.notice:
            menu.addAction(self.notice).setEnabled(False)
        menu.addAction(loc.label(self.phase)).setEnabled(False)
        menu.addSeparator()
        on = self.bar.mic.isChecked()
        switch = menu.addAction(
            loc.label("stop" if on else "start"), self.stop if on else self.start
        )
        switch.setEnabled(
            not (self.in_pilot and (self.bar.session.pending or self.bar.session.busy))
        )
        from accessibility import title
        menu.addAction(title(), self.ctl.permissions)
        if self.ctl.panel.win_access:
            from windows_access import title as windows_title
            menu.addAction(windows_title(),self.ctl.windows_page)
            if self.ctl.panel.win_access.proc:
                menu.addAction(self.ctl.disconnect_windows)
        self.media.menu(menu)
        menu.addAction(loc.label("enter"), self.typed)
        auto = menu.addAction(loc.label("auto"))
        auto.setCheckable(True)
        auto.setChecked(self.auto_start())
        auto.toggled.connect(lambda on: loc.prefs().setValue("voiceOnOpen", on))
        if ready_cue.WINDOWS:
            cue = menu.addAction(loc.label("ready_sound"))
            cue.setCheckable(True)
            cue.setChecked(ready_cue.enabled())
            cue.toggled.connect(lambda on: loc.prefs().setValue("micReadySound", on))
        fa = loc.LANG == "fa"
        if models.language_picker():
            from tiny_languages import select_language

            menu.addAction(
                "زبان‌های TinyASR" if fa else "TinyASR languages",
                lambda: select_language(self.bar),
            ).setEnabled(not self.in_pilot)
        if sys.platform in ("win32", "darwin"):
            from launch_settings import chrome_setup

            menu.addAction(
                "اتصال کروم" if fa else "Chrome bridge settings",
                lambda: chrome_setup(False),
            )
        if models.bundled_tiny():
            tiny = menu.addAction("فارسی  ·  TinyASR")
            tiny.setCheckable(True)
            tiny.setChecked(loc.persian_voice())
            tiny.toggled.connect(self.use_persian)
            tiny.setEnabled(not self.in_pilot)
        engine = loc.engine(self.bar.session.settings.get("speech", "vosk"))
        menu.addAction(
            (
                loc.tiny_code()
                or loc.LABELS.get(
                    loc.speech_language(), {"name": loc.speech_language()}
                )["name"]
            )
            + "  ·  "
            + ("TinyASR" if engine == "tinyasr" else engine)
        ).setEnabled(False)
        menu.addSeparator()
        drawing = menu.addAction("رسم با MCP" if fa else "MCP drawing")
        drawing.setCheckable(True)
        drawing.setChecked(self.bar.cloud.isChecked())
        drawing.toggled.connect(self.drawing)
        menu.addAction(
            "کپی تنظیمات MCP محلی" if fa else "Copy local MCP config", self.copy_mcp
        )
        if ready_cue.WINDOWS:
            from launch_settings import review
            from windows_checks import CHECKS
            checks=menu.addMenu("بررسی ویندوز با PowerShell" if fa else "Windows checks · PowerShell")
            for name,labels in CHECKS.items():
                checks.addAction(labels[int(fa)],lambda checked=False,key=name:self.run_check(key))
            checks.addSeparator()
            checks.addAction("کپی تنظیمات MCP بررسی ویندوز" if fa else "Copy Windows checks MCP config",self.copy_checks)

            menu.addAction(
                "مجوز رسم ابری" if fa else "Cloud drawing permission",
                lambda: review(drawing=True),
            )
        menu.addAction(
            "کپی تنظیمات MCP کروم" if fa else "Copy Chrome MCP config", self.copy_chrome
        )
        if self.bar.session.screen_grants or self.bar.session.screen_declined:
            menu.addAction(
                "بازنشانی مجوز صفحه" if fa else "Reset screen consent",
                self.bar.session.reset_screen_consent,
            )
        auto_nav = menu.addAction(
            "YOLO  ·  حرکت و اسکرول" if fa else "YOLO  ·  Move & scroll"
        )
        auto_nav.setCheckable(True)
        auto_nav.setChecked(self.bar.session.armed() and not self.bar.session.full)
        auto_nav.setEnabled(auto_nav.isChecked() or not self.in_pilot)
        auto_nav.toggled.connect(self.yolo)
        if ready_cue.WINDOWS:
            full = menu.addAction(
                "Full  ·  کنترل سیستم" if fa else "Full  ·  Desktop control"
            )
            full.setCheckable(True)
            full.setChecked(self.bar.session.armed() and self.bar.session.full)
            full.setEnabled(full.isChecked() or not self.in_pilot)
            full.toggled.connect(lambda on: self.yolo(on, True))
            wake = menu.addAction("۲۴/۷  ·  با «نابو»" if fa else "24/7  ·  Say Nabu")
            wake.setCheckable(True)
            wake.setChecked(self.standby)
            wake.setEnabled(not self.in_pilot or self.standby)
            wake.toggled.connect(self.listen_always)
            control = menu.addAction(
                "مجوز کنترل محلی" if fa else "Local desktop permission"
            )
            control.setCheckable(True)
            control.setChecked(
                bool(self.bar.session.settings.get("allow_desktop_control"))
            )
            control.toggled.connect(self.local_policy)
            boot = menu.addAction(
                "اجرا هنگام ورود به ویندوز" if fa else "Start with Windows"
            )
            boot.setCheckable(True)
            boot.setChecked(modes.autostart())
            boot.toggled.connect(self.startup_changed)
        menu.addSeparator()
        languages = menu.addMenu(
            loc.label("language") + "  ·  " + loc.LABELS[loc.LANG]["name"]
        )
        for code, labels in loc.LABELS.items():
            act = languages.addAction(labels["name"])
            act.setCheckable(True)
            act.setChecked(loc.LANG == code)
            act.triggered.connect(lambda checked=False, c=code: self.change_language(c))
        menu.addSeparator()
        menu.addAction(loc.label("panel"), self.ctl.present)
        if getattr(self.ctl, "updater", None):
            from update_ui import title
            menu.addAction(title(), self.ctl.updater.show)
            menu.addAction(self.ctl.update_report_label(), self.ctl.update_report)
        menu.addAction(loc.label("models"), lambda: self.ctl.configure())
        if ready_cue.WINDOWS:
            from cloud_panel import monitor_text, show_brightness
            from launch_settings import review
            menu.addAction(
                monitor_text("Monitor brightness", "روشنایی مانیتورها", "سطوع الشاشات"),
                lambda: show_brightness(self),
            )
            menu.addAction(loc.label("cloud_launch"), lambda: review())
        menu.addAction(loc.label("hide"), self.ctl.park)
        menu.addAction(loc.label("quit"), self.ctl.quit)
        return menu

    def change_language(self, code):
        if code == loc.LANG:
            return
        was_on = self.bar.mic.isChecked()
        self.transfer = None
        self.bar.session.reset_screen_consent()
        loc.switch(code, self.ctl)
        if self.in_pilot:
            self.ctl.open_voice(False, 0)
        elif was_on:
            self.stop()
        self.notice = ""
        self.sync()

    def contextMenuEvent(self, event):
        menu = self.make_menu()
        menu.exec(self.mapToGlobal(QPoint(0, self.height() + 4)))
        menu.deleteLater()

    def typed(self):
        if self.bar.session.busy or self.bar.session.pending:
            return
        if self.in_pilot:
            self.task_done()
        self.stop()
        dialog = QInputDialog(self)
        dialog.setWindowTitle("Nabu Pilot")
        dialog.setLabelText(loc.label("enter"))
        dialog.setTextValue("")
        dialog.setOkButtonText(loc.label("begin"))
        dialog.setCancelButtonText(loc.label("cancel"))
        loc.style(dialog)
        if dialog.exec() and dialog.textValue().strip():
            self.dispatch(dialog.textValue().strip()[:500])
        dialog.deleteLater()

    def dispatch(self, raw, spoken=False):
        if not self.isVisible() or self.transfer or self.in_pilot:
            return
        if not raw.strip() or "[unk]" in raw:
            self.show_state("error")
            return
        from accessibility import shortcut
        if shortcut(self,raw):
            return
        if spoken and QApplication.activeModalWidget():
            return
        quick = media_request(raw)
        if quick:
            self.media.run(quick, spoken=spoken)
            return
        text = adapt(raw, loc.speech_language())
        if not text:
            self.show_state("error")
            return
        cmd = parse(text)
        if cmd and cmd.kind == "stop":
            self.bar.session.reset_screen_consent()
            self.bar.session.disarm()
            self.stop()
            return
        from chrome_link import voice_command

        chrome = voice_command(text)
        if chrome:
            self.chrome_command(chrome)
            return
        target = open_target(text, self.ctl.panel.cloud.apps)
        if target:
            self.show_state("done" if launch_approved(target) else "error")
            return
        if text.casefold() in (
            "open panel",
            "پنل نابو",
            "پنل رو باز کن",
            "پنل را باز کن",
        ):
            self.ctl.present()
            return
        from pilot_ui import simple_task

        direct = simple_task(text, [0, 0])
        if cmd and not direct:
            if cmd.kind in ("pen", "pointer"):
                self.handoff(0, text)
            else:
                ok = self.bar.command(text)
                self.show_state("done" if ok else "error", 0.72)
            return
        if text.lower().startswith("open ") or "باز کن" in text:
            self.problem(loc.label("connection"))
            return
        explicit = text.casefold().startswith(
            (
                "اجرا کن ",
                "کنترل کن ",
                "راهنمایی کن ",
                "صفحه رو ",
                "control ",
                "guide ",
                "show me ",
            )
        )
        # A low-confidence transcript is never an implicit request for capture.
        if spoken and not direct and not explicit and not self.bar.session.full:
            self.show_state("idle")
            return
        mode = self.intent or (
            2
            if direct
            or self.bar.session.full
            or text.casefold().startswith(("اجرا کن ", "کنترل کن ", "control "))
            else 1
        )
        settings = self.bar.session.settings
        if (mode == 2 and not settings.get("allow_desktop_control")) or (
            not direct and not settings.get("vision")
        ):
            self.problem(loc.label("models"))
            return
        if mode in self.bar.session.screen_declined and not self.bar.session.armed():
            self.notice = (
                "برای درخواست دوباره، از منو مجوز صفحه را بازنشانی کن."
                if loc.LANG == "fa"
                else "Use Reset screen consent to ask again."
            )
            self.show_state("idle")
            return
        self.handoff(mode, text)

    def handoff(self, mode, text):
        if self.bar.voice.isRunning():
            self.resume_requested = bool(mode and self.bar.mic.isChecked())
            self.transfer = (mode, text)
            self.stop()
            return
        if mode == 0:
            self.ctl.open_mode(0)
            self.bar.command(text)
            return
        if self.ctl.blocked():
            self.resume_requested = False
            return
        self.in_pilot = True
        self.bar.session.mode.setCurrentIndex(mode)
        if self.bar.session.mode.currentIndex() != mode:
            self.task_done()
            self.show_state("idle")
            return
        self.bar.command(text)
        self.sync()

    def capture(self, hidden):
        if not self.in_pilot:
            return
        self.in_capture = hidden
        if hidden:
            self.hide()
        else:
            self.show()
            self.anchor()
            self.raise_()
            self.pulse.start()
            self.sync()

    def closeEvent(self, event):
        event.ignore()
        self.ctl.park()

    def hideEvent(self, event):
        self.pulse.stop()
        self.media.until = 0
        if not self.in_capture:
            self.transfer = None
            self.stop()
        super().hideEvent(event)

    def paintEvent(self, e):
        p = QPainter(self)
        p.setRenderHint(QPainter.Antialiasing)
        p.setRenderHint(QPainter.SmoothPixmapTransform)
        t = time.monotonic() - self.t0
        g = QLinearGradient(0, 0, 60, 32)
        g.setColorAt(0, QColor("#211c38"))
        g.setColorAt(0.6, QColor("#111223"))
        g.setColorAt(1, QColor("#0b101c"))
        p.setPen(QPen(QColor("#676085"), 1))
        p.setBrush(g)
        p.drawRoundedRect(QRectF(0.5, 0.5, 75, 31), 15.5, 15.5)
        p.drawPixmap(4, 2, 28, 28, self.ctl.icon.pixmap(56, 56))
        for on, x, color in [
            (
                self.bar.session.armed(),
                26,
                "#ff5566" if self.bar.session.full else "#ffac42",
            ),
            (self.media.active(), 33, "#bb84ff"),
            (self.bar.cloud.isChecked() or self.ctl.panel.cloud.media_bridge.nonce or (self.ctl.panel.win_access and self.ctl.panel.win_access.proc), 8, "#39dffe"),
            (self.standby, 17, "#52ff95"),
        ]:
            if on:
                p.setPen(QPen(QColor("#17192a"), 1))
                p.setBrush(QColor(color))
                p.drawEllipse(QPointF(x, 25), 3.5, 3.5)
        p.translate(52, 16)

        def stroke(c, width=2):
            p.setPen(QPen(QColor(c), width, Qt.SolidLine, Qt.RoundCap, Qt.RoundJoin))
            p.setBrush(Qt.NoBrush)

        if self.phase == "listening":
            for i, v in enumerate(self.samples):
                a = 1.6 + min(8.0, v**0.55 * 8.2)
                stroke(
                    [
                        "#61e5ff",
                        "#68e8da",
                        "#8affe3",
                        "#8bfbd2",
                        "#8ee4ff",
                        "#a7baff",
                        "#c19cff",
                    ][i],
                    2.35,
                )
                p.drawLine(QPointF((i - 3) * 4, -a), QPointF((i - 3) * 4, a))
        elif self.phase == "thinking":
            for i in range(3):
                x = (i - 1) * 8
                a = math.sin(t * 8 - i * 1.25)
                p.setPen(Qt.NoPen)
                p.setBrush(QColor("#c1a0ff"))
                p.drawEllipse(QPointF(x, -3.3 * a), 2.1 + 0.45 * a, 2.1 + 0.45 * a)
        elif self.phase == "working":
            stroke("#67d2ff", 2.5)
            p.drawArc(QRectF(-7, -7, 14, 14), -int(285 * t * 16), 240 * 16)
        elif self.phase == "done":
            stroke("#66f4c9", 2.6)
            p.drawLine(-7, 0, -2, 5)
            p.drawLine(-2, 5, 8, -5)
        elif self.phase == "approval":
            stroke("#ffd28f", 2.8)
            p.drawLine(-3, -5, -3, 5)
            p.drawLine(3, -5, 3, 5)
        elif self.phase == "error":
            stroke("#ff8b9e", 1.6)
            p.drawEllipse(QPointF(0, 0), 8, 8)
            stroke("#ff8b9e", 2)
            p.drawLine(0, -4, 0, 0)
            p.drawPoint(0, 4)
        else:
            stroke("#bdc3dd", 1.65)
            p.drawRoundedRect(QRectF(-3.2, -8, 6.4, 10), 3.2, 3.2)
            p.drawArc(QRectF(-6.5, -7, 13, 13), 180 * 16, 180 * 16)
            p.drawLine(0, 6, 0, 8)
            p.drawLine(-3, 8, 3, 8)
            stroke("#141528", 4)
            p.drawLine(-8, -8, 8, 8)
            stroke("#c4c6da", 1.6)
            p.drawLine(-8, -8, 8, 8)
        # Keep the live microphone unambiguous even during transcription.
        if self.microphone_open and self.phase != "listening":
            p.setPen(Qt.NoPen)
            p.setBrush(QColor("#63f1cd"))
            p.drawEllipse(QPointF(-20, -8), 2, 2)
        p.end()
