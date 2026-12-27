"""Resident desktop panel. Keeping the tray alive does not keep the microphone on."""

import desktop_locale as loc
import pilot_updates
from desktop_locale import tr
import sys

import psutil
from PySide6.QtCore import Qt, QTimer, QLockFile, QSize
from PySide6.QtGui import QKeySequence, QShortcut
from PySide6.QtWidgets import (
    QApplication,
    QFrame,
    QHBoxLayout,
    QLabel,
    QMenu,
    QPushButton,
    QStackedWidget,
    QSystemTrayIcon,
    QVBoxLayout,
    QWidget,
    QMessageBox,
)
from cloud_panel import Cloud
from panel_art import brand_icon, line, Sky, Tile, Orb, TITLES
import models
from voice_hud import VoiceHUD

CSS = """
QLabel, QCheckBox, QPushButton, QListWidget {font-size:14px;color:#faf5ff;background:transparent;}
QCheckBox{spacing:9px;}
QCheckBox::indicator {width:17px;height:17px;border-radius:6px;background:#192552;border:1px solid #91bbec;}
QCheckBox::indicator:checked {background:#48e7bf;border:3px solid #1b266a;width:13px;height:13px;}
QLabel#brand {font-size:18px;font-weight:bold;}
QLabel#title {font-size:26px;font-weight:bold;}
QLabel#sub {font-size:13px;color:#decdf7;}
QLabel#status {font-size:15px;font-weight:600;}
QLabel#metric {font-size:15px;font-weight:bold;color:#faf7ff;}
QFrame#side {background:rgba(19, 7, 47, 115); border-radius:18px;border:1px solid rgba(250,230,255,40);}
QFrame#stats, QListWidget {background:rgba(230,230,255,17);border:1px solid rgba(240,220,255,40);border-radius:14px;}
QPushButton {padding:7px 12px;border-radius:11px;background:rgba(246,247,255,21); border:1px solid rgba(250,240,255,30);}
QPushButton#nav {text-align:right;padding:10px 13px;font-weight:600;border-radius:14px;background:transparent;border:1px solid transparent;}
QPushButton#light {border:0;padding:2px;background:transparent;}
QPushButton:hover, QPushButton#nav:hover,QPushButton#light:hover{background:rgba(255,255,255,38);}
QPushButton:focus {border:1px solid rgba(255,255,255,150);}
QPushButton#nav:checked {background:qlineargradient(x1:0,y1:0,x2:1,y2:1,stop:0 rgba(245,199,255,61),stop:1 rgba(224,216,255,30));border:1px solid rgba(252,229,255,90);}
QPushButton#action {background:#416cde;color:#fff;font-weight:bold;}
QPushButton#action:hover {background:#547ff0;}
QPushButton:disabled{color:#a395c7;}
QListWidget::item:selected{background:#514a95;}
QToolTip {background:#211346;color:white;padding:5px;}
"""


def button(name, key, callback, kind="nav"):
    b = QPushButton(line(key), "  " + name if name else "")
    b.setLayoutDirection(Qt.RightToLeft if loc.rtl() else Qt.LeftToRight)
    b.setObjectName(kind)
    b.setIconSize(QSize(21, 21))
    b.clicked.connect(lambda _=False: callback())
    b.setCursor(Qt.PointingHandCursor)
    return b


def label(text, kind="sub"):
    l = QLabel(text)
    l.setObjectName(kind)
    l.setTextFormat(Qt.PlainText)
    l.setAlignment(Qt.AlignCenter)
    return l


class Panel(Sky):
    def __init__(self, ctl):
        super().__init__(
            None,
            Qt.Window
            | Qt.FramelessWindowHint
            | Qt.WindowMinimizeButtonHint
            | Qt.WindowMaximizeButtonHint,
        )
        self.ctl = ctl
        self.cloud_view = False
        self.setWindowTitle("Nabu Desktop Commander")
        self.setAttribute(Qt.WA_TranslucentBackground)
        self.setStyleSheet(CSS)
        self.setMinimumSize(795, 574)
        area = QApplication.primaryScreen().availableGeometry()
        self.resize(min(area.width() - 10, 930), min(area.height() - 24, 602))
        root = QHBoxLayout(self)
        if loc.DESKTOP:
            root.setDirection(QHBoxLayout.RightToLeft)
        root.setContentsMargins(12, 12, 12, 12)
        root.setSpacing(12)
        left = QVBoxLayout()
        root.addLayout(left, 1)
        top = QHBoxLayout()
        top.setSpacing(6)
        left.addLayout(top)
        for key, title, fn, color in (
            ("close", tr('بستن پنل'), self.close, "#ff605f"),
            ("min", tr('کوچک کردن'), self.showMinimized, "#ffbf39"),
            ("max", tr('تغییر اندازه'), self.zoom, "#35cb72"),
        ):
            b = button("", key, fn, "light")
            b.setToolTip(title)
            b.setAccessibleName(title)
            b.setFixedSize(28, 26)
            if sys.platform == "darwin":
                b.setIconSize(QSize(0, 0))
                b.setFixedSize(14, 14)
                b.setStyleSheet(
                    "QPushButton#light{border-radius:7px;background:" + color + ";}"
                )
            top.addWidget(b)
        top.addStretch()
        top.addWidget(label("Nabu Desktop Commander   ·   " + pilot_updates.version().replace("-beta.", " β")))
        top.addStretch()
        top.addSpacing(62)
        self.views = QStackedWidget()
        left.addWidget(self.views, 1)
        start = QWidget()
        main = QVBoxLayout(start)
        main.setContentsMargins(10, 5, 10, 8)
        main.setSpacing(5)
        self.views.addWidget(start)
        main.addStretch(1)
        main.addWidget(label(tr('امروز چه کاری انجام بدیم؟'), "title"))
        self.hint = label(tr('یک حالت انتخاب کن و شروع رو بزن'))
        main.addWidget(self.hint)
        main.addSpacing(10)
        row = QHBoxLayout()
        row.setSpacing(9)
        if not loc.DESKTOP:
            row.setDirection(QHBoxLayout.RightToLeft)
        self.tiles = []
        for i in range(3):
            tile = Tile(i)
            row.addWidget(tile, 1)
            self.tiles.append(tile)
            tile.clicked.connect(lambda _, n=i: self.select(n))
        self.tiles[0].setChecked(True)
        main.addLayout(row, 10)
        self.begin = Orb()
        self.begin.clicked.connect(lambda: ctl.open_mode(self.index()))
        main.addWidget(self.begin, 0, Qt.AlignHCenter)
        stats = QFrame(objectName="stats")
        sr = QHBoxLayout(stats)
        sr.setContentsMargins(8, 8, 8, 8)
        self.metrics = []
        for name in (tr('رم آزاد'), tr('مدل بینایی'), tr('موتور گفتار')):
            col = QVBoxLayout()
            col.setSpacing(1)
            m = label("—", "metric")
            col.addWidget(m)
            col.addWidget(label(name))
            sr.addLayout(col, 1)
            self.metrics.append(m)
        main.addWidget(stats)
        self.cloud = Cloud()
        self.views.addWidget(self.cloud)
        self.win_access=None
        if sys.platform=="win32":
            from windows_access import WindowsAccess
            self.win_access=WindowsAccess(self)
            self.views.addWidget(self.win_access)
        side = QFrame(objectName="side")
        side.setFixedWidth(208)
        root.addWidget(side)
        sr = QVBoxLayout(side)
        sr.setContentsMargins(12, 23, 12, 13)
        sr.setSpacing(8)
        lockup = QHBoxLayout()
        text = QVBoxLayout()
        text.setSpacing(1)
        text.addWidget(label("Nabu Pilot", "brand"))
        text.addWidget(label("Desktop Commander"))
        lockup.addLayout(text, 1)
        logo = QLabel()
        logo.setPixmap(ctl.icon.pixmap(48, 48))
        lockup.addWidget(logo)
        sr.addLayout(lockup)
        sr.addSpacing(18)
        self.home_btn = button(tr('میز کار'), "home", lambda: self.page(0))
        self.net_btn = button(tr('اتصال به نابو'), "cloud", lambda: self.page(1))
        self.home_btn.setCheckable(True)
        self.net_btn.setCheckable(True)
        self.voice_btn = button(tr('فرمان صوتی'), "voice", lambda: ctl.open_voice(True, self.index()))
        for b in (
            self.home_btn,
            self.voice_btn,
            button(tr('تنظیم مدل'), "model", ctl.configure),
            button(tr('جست\u200cوجوی مدل'), "search", lambda: ctl.configure(True)),
            self.net_btn,
        ):
            sr.addWidget(b)
        if self.win_access:
            from windows_access import title as win_title
            self.windows_btn=button(win_title(),"hide",ctl.windows_page)
            self.windows_btn.setCheckable(True)
            sr.addWidget(self.windows_btn)
            sr.setSpacing(4)
        if loc.DESKTOP:
            from accessibility import title as permissions_title
            sr.addWidget(button(permissions_title(), "model", ctl.permissions))
        sr.addStretch()
        self.state = label(tr('پردازش روی دستگاه'))
        sr.addWidget(self.state)
        sr.addWidget(
            label(tr('منوی پنل') if sys.platform == "linux" else "Ctrl + Shift + Space")
        )
        sr.addSpacing(5)
        sr.addWidget(button(tr('خروج کامل'), "quit", ctl.quit))
        self.page(0)
        self.stats_timer = QTimer(self, interval=3000)
        self.stats_timer.timeout.connect(self.refresh)
        QShortcut(QKeySequence("Esc"), self, activated=self.close)
        QShortcut(
            QKeySequence("Return"),
            self,
            activated=lambda: None if self.cloud_view else self.begin.click(),
        ).setAutoRepeat(False)
        self.refresh()

    def index(self):
        return next((i for i, t in enumerate(self.tiles) if t.isChecked()), 0)

    def select(self, n):
        self.tiles[n].setChecked(True)
        self.hint.setText(
            (
                tr('با ماوس بکش یا یک شکل رو با صدا توصیف کن'),
                tr('محل کار رو ببین، بدون اجرای کلیک'),
                tr('هر گام رو قبل از اجرا بررسی کن'),
            )[n]
        )

    def page(self, i):
        self.views.setCurrentIndex(i)
        self.home_btn.setChecked(i == 0)
        self.net_btn.setChecked(i == 1)
        if self.win_access:
            self.windows_btn.setChecked(i==2)
            if i==2:self.win_access.refresh()
        self.cloud_view = i != 0
        self.update()

    def refresh(self):
        mem = psutil.virtual_memory()
        cfg = self.ctl.bar.session.settings
        vision = cfg.get("vision", "")
        title = (
            "GUI-Owl " + vision[7:].upper()
            if vision.startswith("guiowl-")
            else tr('اختصاصی')
            if vision
            else tr('انتخاب نشده')
        )
        for m, s in zip(
            self.metrics,
            [
                f"{mem.available / 2**30:.1f} / {mem.total / 2**30:.0f} GB",
                title,
                loc.engine(cfg.get("speech","vosk")).title().replace("Tinyasr", "TinyASR"),
            ],
        ):
            m.setText(s)
        if self.win_access and self.win_access.proc:
            self.state.setText(self.win_access.status.text().split("   ·   ")[0])
            return
        self.state.setText(
            tr('عامل پنل در حال اجراست')
            if self.cloud.proc and not self.cloud.pairing
            else tr('پردازش روی دستگاه')
        )

    def mousePressEvent(self, e):
        if e.button() == Qt.LeftButton and e.position().y() < 70:
            self.windowHandle().startSystemMove()

    def mouseDoubleClickEvent(self, e):
        if e.position().y() < 50:
            self.zoom()

    def zoom(self):
        if self.isMaximized():
            self.showNormal()
        else:
            self.showMaximized()

    def showEvent(self, e):
        self.refresh()
        self.stats_timer.start()
        super().showEvent(e)

    def hideEvent(self, e):
        self.stats_timer.stop()
        super().hideEvent(e)

    def closeEvent(self, e):
        e.ignore()
        self.ctl.park()


class Resident:
    def __init__(self, bar, tray_available=None):
        self.app = QApplication.instance()
        self.app.setQuitOnLastWindowClosed(False)
        self.bar = bar
        self.icon = brand_icon()
        self.app.setWindowIcon(self.icon)
        bar.setWindowIcon(self.icon)
        self.quitting = False
        self.panel = Panel(self)
        bar.resident = self
        if loc.DESKTOP:
            from compact_voice import CompactVoice
            self.hud = CompactVoice(self)
            self.app.screenRemoved.connect(lambda screen: QTimer.singleShot(0,self.hud,self.hud.select_screen))
            loc.style(self.panel)
            loc.style(self.bar)
        else:
            self.hud = VoiceHUD(self)
        bar.panel_button.show()
        available = (
            QSystemTrayIcon.isSystemTrayAvailable()
            if tray_available is None
            else tray_available
        )
        self.tray = None
        self.menu = QMenu()
        self.menu.addAction(self.icon, "Nabu Desktop Commander", self.present)
        if hasattr(self.hud, "media"):
            from accessibility import title as permissions_title
            self.panel.cloud.media_receiver=self.hud.media.online
            self.menu.addAction(permissions_title(),self.permissions)
            self.hud.media.menu(self.menu, allow_mode=False)
        self.menu.addAction(tr('شروع فرمان صوتی'), lambda: self.open_voice(True))
        if self.panel.win_access:
            self.windows_action=self.menu.addAction("",self.windows_page)
            self.disconnect_windows=self.menu.addAction("",self.stop_windows)
            self.panel.win_access.state_changed.connect(self.windows_state)
            self.windows_state()
        self.menu.addSeparator()
        for i, t in enumerate(TITLES):
            self.menu.addAction(tr(t), lambda checked=False, n=i: self.open_mode(n))
        self.menu.addAction(tr('تنظیم مدل'), self.configure)
        self.menu.addAction(tr('اتصال به نابو'), self.connection)
        self.updater = None
        if tray_available is None and pilot_updates.store:
            from update_ui import Updater, title
            self.updater = Updater(self, pilot_updates.store)
            self.menu.addAction(title(), self.updater.show)
            self.menu.addAction(self.update_report_label(), self.update_report)
        self.menu.addSeparator()
        self.menu.addAction(tr('توقف و بستن ابزارها'), self.park)
        self.menu.addAction(tr('خروج کامل'), self.quit)
        if available:
            self.tray = QSystemTrayIcon(self.icon, self.panel)
            self.tray.setToolTip("Nabu Desktop Commander")
            self.tray.setContextMenu(self.menu)
            self.tray.activated.connect(self.activated)
            self.tray.show()
        self.app.aboutToQuit.connect(self.cleanup)
        self.app.applicationStateChanged.connect(self.reopened)
        self.away()
        if tray_available is None:
            if sys.platform == "win32" and "--cloud-open" in self.app.arguments():
                self.cloud_open()
            else:
                self.startup(listen_once=sys.platform == "win32" and "--listen-once" in self.app.arguments())
        else:
            self.present()

    def update_report_label(self):
        from update_ui import t
        return t("Update report", "گزارش به‌روزرسانی", "تقرير التحديث")

    def update_report_text(self):
        """Local diagnostics only. Include no account, host, session, or file names."""
        import json
        import platform
        store = self.updater.store
        active = store.state.get("current")
        trial = store.state.get("trial")
        ref = trial or active or {}
        if ref.get("version") != store.running:
            ref = {}
        from datetime import datetime, timezone

        checked = store.state.get("checked")
        try:
            last = (datetime.fromtimestamp(checked, timezone.utc).isoformat(timespec="seconds")
                    if isinstance(checked, (int, float)) and checked > 0 else None)
        except (OverflowError, OSError, ValueError):
            last = None
        failure = store.state.get("error")
        if failure:
            check = failure if failure in ("disk", "offline", "rejected") else "error"
        else:
            check = "ok" if last else "never"
        phase = "trial" if trial and ref else "confirmed" if ref else "base"
        return json.dumps(
            {
                "app": "Nabu Pilot",
                "os": platform.system(),
                "arch": platform.machine(),
                "base": pilot_updates.VERSION,
                "running": store.running,
                "status": phase,
                "automatic_checks": store.state.get("enabled", True) is True,
                "last_check_utc": last,
                "last_check_result": check,
                "sha256": ref.get("sha256"),
                "pending": (store.state.get("pending") or {}).get("version"),
                "rollback_requested": bool(store.state.get("restore")),
            },
            indent=2,
        )

    def update_report(self):
        from update_ui import t
        from PySide6.QtWidgets import QDialog, QPlainTextEdit

        dialog = QDialog(self.panel)
        dialog.setWindowTitle(self.update_report_label())
        dialog.setMinimumWidth(480)
        dialog.setStyleSheet(CSS + """
            QDialog {background: #1b1438;}
            QPlainTextEdit {font-size: 13px; color:#e7e4fa; background:#281e48;
                            border:1px solid #5f5087; border-radius:10px; padding:10px;}
        """)
        box = QVBoxLayout(dialog)
        box.setContentsMargins(20, 18, 20, 18)
        heading = label(self.update_report_label(), "brand")
        box.addWidget(heading)
        output = QPlainTextEdit()
        output.setReadOnly(True)
        output.setMinimumHeight(330)
        box.addWidget(output)
        info = label(t("Only copied when you choose Copy.", "فقط با زدن دکمهٔ کپی، گزارش کپی می‌شود.", "لن يُنسخ التقرير حتى تضغط على نسخ."))
        box.addWidget(info)
        row = QHBoxLayout()
        box.addLayout(row)
        copy = QPushButton(t("Copy", "کپی", "نسخ"))
        copy.setObjectName("action")
        close = QPushButton(t("Close", "بستن", "إغلاق"))
        row.addStretch()
        row.addWidget(copy)
        row.addWidget(close)

        def refresh():
            report = self.update_report_text()
            if output.toPlainText() != report:
                output.setPlainText(report)

        def copy_report():
            refresh()
            self.app.clipboard().setText(output.toPlainText())
            info.setText(t("Copied", "کپی شد", "تم النسخ"))

        copy.clicked.connect(copy_report)
        close.clicked.connect(dialog.close)
        loc.style(dialog)
        output.setLayoutDirection(Qt.LeftToRight)
        refresh()
        timer = QTimer(dialog, interval=750)
        timer.timeout.connect(refresh)
        timer.start()
        try:
            dialog.exec()
        finally:
            timer.stop()
            dialog.deleteLater()

    def activated(self, reason):
        if reason in (QSystemTrayIcon.Trigger, QSystemTrayIcon.DoubleClick):
            self.present()

    def reopened(self, state):
        if (
            sys.platform == "darwin"
            and state == Qt.ApplicationActive
            and not self.bar.isVisible()
            and not self.bar.session.hidden
            and not self.panel.isVisible()
            and not self.hud.isVisible()
            and not self.menu.isVisible()
        ):
            self.present()

    def cloud_open(self):
        # Showing the app remotely is never a request to start a microphone.
        # Preserve existing user activity, local prompts and active sessions.
        if self.quitting or self.blocked() or self.bar.mic.isChecked() or self.bar.voice.isRunning():
            return
        if self.bar.session.busy or self.bar.session.pending or self.bar.session.hidden:
            return
        if self.hud.isVisible():
            self.hud.raise_()
        elif self.bar.isVisible():
            self.bar.raise_()
        elif self.panel.isVisible():
            self.present()
        else:
            self.open_voice(False)

    def startup(self, listen_once=False):
        if loc.DESKTOP:
            self.open_voice(listen_once or self.hud.auto_start())
        else:
            self.present()

    def open_voice(self, listen=True, mode=0):
        if self.blocked():
            return
        if self.hud.isVisible() and self.bar.mic.isChecked():
            self.hud.raise_()
            self.hud.activateWindow()
            return
        self.away()
        self.panel.hide()
        for board in self.bar.boards.values():
            board.show()
        self.hud.show_center(listen, mode)

    def away(self):
        self.bar.session.reset_screen_consent()
        self.bar.session.disarm()
        if loc.DESKTOP:
            self.hud.in_capture=False
            self.hud.in_pilot=False
            self.hud.transfer=None
        self.hud.hide()
        self.bar.escape()
        self.bar.voice.engine = "vosk"
        self.bar.voice.app_names = None
        if self.bar.session.mode.currentIndex():
            self.bar.session.mode.setCurrentIndex(0)
        if self.bar.cloud.isChecked():
            self.bar.cloud.click()
        self.bar.hide()
        for b in self.bar.boards.values():
            b.hide()

    def blocked(self):
        modal = QApplication.activeModalWidget()
        if modal:
            modal.raise_()
            modal.activateWindow()
        return bool(modal or self.quitting)

    def present(self):
        if self.blocked():
            return
        self.away()
        if self.panel.isMinimized():
            self.panel.showNormal()
        self.panel.show()
        self.panel.raise_()
        self.panel.activateWindow()
        self.panel.refresh()

    def connection(self):
        self.present()
        self.panel.page(1)

    def open_mode(self, n=0, voice=False):
        if self.blocked():
            return
        self.away()
        self.panel.select(n)
        self.panel.hide()
        for b in self.bar.boards.values():
            b.show()
        self.bar.showNormal()
        self.bar.home()
        self.bar.raise_()
        self.bar.activateWindow()
        s = self.bar.session
        s.mode.setCurrentIndex(n)
        if s.mode.currentIndex() != n:
            return
        if voice and self.bar.mic.isEnabled():
            self.bar.mic.click()
        elif not n:
            self.bar.tell(tr('برای رسم آزاد «قلم» یا برای فرمان صوتی «بگو» را بزن'))
        self.bar.entry.setFocus()

    def windows_state(self):
        from windows_access import title
        from voice_hud import media_text as t
        page=self.panel.win_access
        on=page.proc is not None
        self.panel.windows_btn.setText("  "+title()+("   ●" if on else ""))
        self.windows_action.setText(title()+("   ●" if on else ""))
        self.disconnect_windows.setText(t("Disconnect Windows","قطع دسترسی ویندوز","قطع اتصال Windows"))
        self.disconnect_windows.setVisible(on)
        if self.tray:
            self.tray.setToolTip("Nabu Pilot"+(" · "+title()+" · "+page.status.text() if on else ""))
        self.panel.refresh()

    def windows_page(self):
        if self.panel.win_access and not self.blocked():
            self.present()
            self.panel.page(2)
            self.panel.win_access.cards["files"][0].setFocus() if not self.panel.win_access.proc else self.panel.win_access.primary.setFocus()

    def stop_windows(self):
        page=self.panel.win_access
        if page is not None and page.proc is not None:page.stop()

    def permissions(self):
        from accessibility import show
        show(self)

    def configure(self, search=False):
        if self.blocked():
            return
        self.present()
        self.bar.session.configure(self.panel, search)
        self.panel.refresh()

    def park(self):
        if self.blocked():
            return
        self.stop_windows()
        self.away()
        if (
            self.tray
            and self.tray.isVisible()
            and QSystemTrayIcon.isSystemTrayAvailable()
        ):
            self.panel.hide()
        else:
            self.panel.showMinimized()

    def quit(self):
        if self.blocked():
            return
        self.quitting = True
        self.stop_windows()
        self.away()
        self.panel.cloud.stop()
        self.panel.hide()
        self.finish()

    def finish(self):
        if (
            self.bar.session.threads
            or self.bar.voice.isRunning()
            or self.panel.cloud.worker
        ):
            QTimer.singleShot(100, self.finish)
            return
        self.cleanup()
        self.bar.close()
        self.app.quit()

    def cleanup(self):
        self.stop_windows()
        if hasattr(self.hud, "media"):
            self.hud.media.close()
        self.hud.hide()
        if self.tray:
            self.tray.hide()
        self.panel.cloud.stop()
        self.bar.voice.stop()
        self.bar.bridge.disable()


def launch(app, bar):
    # The second launch asks the existing instance to reopen its window.
    models.CACHE.mkdir(mode=0o700, parents=True, exist_ok=True)
    lock = QLockFile(str(models.CACHE / "panel.lock"))
    lock.setStaleLockTime(0)
    wake = models.CACHE / "show-panel"
    cloud_wake = models.CACHE / "show-cloud-pilot"
    if not lock.tryLock(150):
        if lock.error() == QLockFile.LockFailedError:
            if sys.platform == "win32" and "--cloud-open" in app.arguments():
                cloud_wake.touch()
                return 0
            with wake.open("a"):
                pass
            if sys.platform == "win32" and "--listen-once" in app.arguments():
                QMessageBox.information(None, "Nabu Pilot", loc.label("already_open"))
            return 0
        QMessageBox.warning(None, "Nabu", tr('پوشهٔ تنظیمات در دسترس نیست.'))
        return 1
    wake.unlink(missing_ok=True)
    cloud_wake.unlink(missing_ok=True)
    ctl = Resident(bar())
    if ctl.updater and pilot_updates.store.state.get("trial"):
        def ready():
            if not ctl.quitting:
                try:
                    pilot_updates.store.healthy()
                except OSError:
                    pass  # Leave the trial unconfirmed, so the next start restores the old version.
                ctl.updater.refresh()
        QTimer.singleShot(5000, ctl.panel, ready)

    def check():
        if sys.platform=="win32" and cloud_wake.exists():
            cloud_wake.unlink(missing_ok=True)
            ctl.cloud_open()
        if wake.exists():
            wake.unlink(missing_ok=True)
            ctl.startup()

    tick = QTimer(ctl.panel, interval=750)
    tick.timeout.connect(check)
    tick.start()
    code = app.exec()
    lock.unlock()
    return code
