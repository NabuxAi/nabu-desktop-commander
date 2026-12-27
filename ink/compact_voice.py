"""A small, text-free voice control for macOS and Windows."""

import math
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
from PySide6.QtWidgets import QApplication, QWidget, QMenu, QInputDialog
from PySide6.QtGui import QCursor
import desktop_locale as loc
import ready_cue
from localized_commands import adapt
from commands import parse
from voice_hud import launch_approved, open_target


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
        self.intent = 0
        self.transfer = None
        self.phase = "idle"
        self.samples = deque([0.0] * 7, maxlen=7)
        self.notice = ""
        self.flash_until = 0.0
        self.flash = ""
        self.connected_screen = None
        self.microphone_open = False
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
            self.ctl.open_voice(True, self.intent)
            return
        if not self.isVisible() or b.voice.isRunning() or not b.mic.isEnabled():
            return
        self.notice = ""
        self.flash_until = 0
        b.voice.engine = loc.engine(b.session.settings.get("speech", "vosk"))
        b.voice.app_names = list(self.ctl.panel.cloud.apps)
        self.preparing = True
        b.mic.click()
        self.sync()

    def stop(self):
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

    def make_menu(self):
        menu = QMenu(self)
        menu.setLayoutDirection(Qt.RightToLeft if loc.rtl() else Qt.LeftToRight)
        menu.setStyleSheet(
            "QMenu{background:#17192a;color:#f8f9ff;border:1px solid #444760;border-radius:11px;padding:5px;font-size:14px} QMenu::item{padding:7px 24px;border-radius:7px} QMenu::item:selected{background:#53419b} QMenu::separator{background:#393851;height:1px;margin:5px 8px}"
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
        menu.addAction(loc.label("models"), lambda: self.ctl.configure())
        if getattr(self.ctl, "updater", None):
            from update_ui import title

            menu.addAction(title(), self.ctl.updater.show)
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
            self.ctl.open_voice(False, self.intent)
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

    def dispatch(self, raw):
        if not self.isVisible() or self.transfer or self.in_pilot:
            return
        if not raw.strip() or "[unk]" in raw:
            self.show_state("error")
            return
        text = adapt(raw, loc.LANG)
        if not text:
            self.show_state("error")
            return
        cmd = parse(text)
        if cmd and cmd.kind == "stop":
            self.stop()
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
        mode = self.intent or (
            2 if direct or text.startswith(("اجرا کن ", "کنترل کن ")) else 1
        )
        settings = self.bar.session.settings
        if (mode == 2 and not settings.get("allow_desktop_control")) or (
            not direct and not settings.get("vision")
        ):
            self.problem(loc.label("models"))
            return
        self.handoff(mode, text)

    def handoff(self, mode, text):
        if self.bar.voice.isRunning():
            self.transfer = (mode, text)
            self.stop()
            return
        if mode == 0:
            self.ctl.open_mode(0)
            self.bar.command(text)
            return
        if self.ctl.blocked():
            return
        self.in_pilot = True
        self.bar.session.mode.setCurrentIndex(mode)
        if self.bar.session.mode.currentIndex() != mode:
            self.in_pilot = False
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
