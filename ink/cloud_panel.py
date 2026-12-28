"""Explicit, restricted Commander Cloud session. The enrollment stays untouched."""

import desktop_locale as loc
from desktop_locale import tr
import http.client
import json
import os
import re
from pathlib import Path
import subprocess
import sys

from PySide6.QtCore import Qt, QTimer, QProcess
from PySide6.QtWidgets import (
    QWidget,
    QDialog,
    QScrollArea,
    QSlider,
    QSpinBox,
    QLabel,
    QLineEdit,
    QVBoxLayout,
    QHBoxLayout,
    QPushButton,
    QFileDialog,
    QCheckBox,
    QMessageBox,
    QListWidget,
)
from assistant_engine import Worker, binary
from session_access import SessionSelection, cloud_choices, link_report, next_probe
import models

HOST = "link.nabuxai.com"


def profiles():
    override = os.getenv("NABU_INK_AGENT_CONFIG")
    if override:
        return [Path(override)]
    if sys.platform == "win32":
        # Go os.UserConfigDir uses roaming AppData. Windows installers also use Local.
        dirs = [
            Path(os.environ[k])
            for k in ("APPDATA", "LOCALAPPDATA")
            if os.environ.get(k)
        ]
    elif sys.platform == "darwin":
        dirs = [Path.home() / "Library/Application Support"]
    else:
        dirs = [Path(os.getenv("XDG_CONFIG_HOME", Path.home() / ".config"))]
    return list(
        dict.fromkeys(
            p / "NabuCommander" / name
            for name in ("agent-central.json", "agent.json")
            for p in dirs
        )
    )


def enrollment():
    return next((p for p in profiles() if p.is_file()), None)


def status(path, *, details=False):
    if path is None:
        return ("new", "")
    if path.is_symlink() or path.stat().st_size > 128 * 1024:
        raise ValueError("invalid enrollment")
    data = json.loads(path.read_text(encoding="utf-8-sig"))
    if data.get("server") != "https://" + HOST:
        return ("other", "")
    device, token = data["device_id"], data["token"]
    if not device or len(token) < 32:
        raise ValueError("incomplete enrollment")
    conn = http.client.HTTPSConnection(HOST, timeout=5)
    try:
        conn.request(
            "POST",
            "/v1/agent/link-status",
            body=b"",
            headers={"Authorization": "Bearer " + token, "X-Device-ID": device},
        )
        reply = conn.getresponse()
        if reply.status != 200:
            raise OSError("link status unavailable")
        report = link_report(json.loads(reply.read(4096)), device)
        return report if details else report[:2]
    finally:
        conn.close()


def run_local(args, grant=None):
    p = subprocess.Popen(
        [str(binary()), *args],
        stdin=subprocess.PIPE if grant else subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        creationflags=models.NO_WINDOW,
    )
    if grant:
        try:
            p.stdin.write(json.dumps(grant, ensure_ascii=False).encode() + b"\n")
            p.stdin.flush()
        except OSError:
            p.kill()
            p.wait()
            raise
    return p



def monitor_text(en, fa, ar):
    return {"fa": fa, "ar": ar}.get(loc.LANG, en)


class MonitorBrightness(QDialog):
    """Use the bundled Windows agent. Reading a level never writes it back."""

    def __init__(self, parent):
        super().__init__(parent)
        self.setWindowTitle(monitor_text("Monitor brightness", "روشنایی مانیتورها", "سطوع الشاشات"))
        self.setLayoutDirection(Qt.RightToLeft if loc.rtl() else Qt.LeftToRight)
        self.setMinimumWidth(420)
        self.setStyleSheet("""
            QDialog {background:#17192a;color:#fff}
            QLabel,QCheckBox {color:#efeffb;font-size:14px}
            QLabel#detail {color:#bfbbd7;font-size:13px}
            QPushButton,QSpinBox {border:1px solid #535670;border-radius:7px;
                background:#2c2e46;color:white;padding:7px 12px}
            QPushButton#minimum {background:#5b46ad;border-color:#9388d5}
            QPushButton:disabled {color:#979ab0;background:#292b41}
            QPushButton:hover {border-color:#bfb5fc}
            QSlider::groove:horizontal {height:5px;background:#464968;border-radius:2px}
            QSlider::sub-page:horizontal {background:#a190fc;border-radius:2px}
            QSlider::handle:horizontal {width:15px;margin:-5px 0;background:white;border-radius:7px}
        """)
        box = QVBoxLayout(self)
        box.setContentsMargins(20, 20, 20, 20)
        box.setSpacing(12)
        box.addWidget(QLabel(monitor_text("Monitors in desktop order, left to right",
            "ترتیب مانیتورها در ویندوز، از چپ به راست", "ترتيب الشاشات من اليسار إلى اليمين")))
        self.rows = {}
        for n in (1, 2):
            line = QHBoxLayout()
            line.addWidget(QLabel(monitor_text("Monitor", "مانیتور", "الشاشة") + f" {n}"))
            slider = QSlider(Qt.Horizontal)
            slider.setLayoutDirection(Qt.LeftToRight)
            number = QSpinBox()
            number.setSuffix(" %")
            number.setButtonSymbols(QSpinBox.NoButtons)
            number.setAlignment(Qt.AlignCenter)
            number.setLayoutDirection(Qt.LeftToRight)
            number.setAccessibleName(f"Monitor {n} (%)")
            slider.setAccessibleName(f"Monitor {n} (%)")
            for widget in (slider, number):
                widget.setRange(0, 100)
                line.addWidget(widget)
            number.valueChanged.connect(slider.setValue)
            slider.valueChanged.connect(number.setValue)
            apply = QPushButton(monitor_text("Apply", "اعمال", "تطبيق"))
            apply.clicked.connect(lambda checked=False, i=n: self.apply_level(i))
            line.addWidget(apply)
            box.addLayout(line)
            state = QLabel()
            state.setObjectName("detail")
            state.setWordWrap(True)
            state.setTextFormat(Qt.PlainText)
            box.addWidget(state)
            self.rows[n] = (slider, number, apply, state)
        self.link = QCheckBox(monitor_text("Apply changes to both monitors",
            "تغییر را روی هر دو مانیتور اعمال کن", "تطبيق التغيير على الشاشتين"))
        box.addWidget(self.link)
        actions = QHBoxLayout()
        self.minimum = QPushButton(monitor_text("Both to 0%", "هر دو روی صفر", "أدنى سطوع للشاشتين"))
        self.minimum.setObjectName("minimum")
        self.minimum.clicked.connect(lambda: self.request("both", "0"))
        self.power_off = QPushButton(monitor_text("Turn off both monitors", "خاموش کردن هر دو مانیتور", "إطفاء الشاشتين"))
        self.power_off.clicked.connect(lambda: self.request("display_off", "both"))
        self.refresh = QPushButton(monitor_text("Refresh", "بازخوانی", "تحديث"))
        self.refresh.clicked.connect(lambda: self.request("status"))
        actions.addWidget(self.minimum)
        actions.addWidget(self.refresh)
        box.addLayout(actions)
        box.addWidget(self.power_off)
        self.message = QLabel()
        self.message.setWordWrap(True)
        self.message.hide()
        self.message.setTextFormat(Qt.PlainText)
        box.addWidget(self.message)
        for button in self.findChildren(QPushButton):
            button.setAutoDefault(False)
        self.proc = QProcess(self)
        self.proc.finished.connect(self.finished)
        self.proc.errorOccurred.connect(self.process_error)
        self.limit = QTimer(self, singleShot=True, interval=15000)
        self.limit.timeout.connect(self.proc.kill)
        self.request("status")

    def apply_level(self, n):
        target = "both" if self.link.isChecked() else str(n)
        self.request(target, str(self.rows[n][1].value()))

    def request(self, *args):
        if self.proc.state() != QProcess.NotRunning:
            return
        if args == ("display_off", "both"):
            self.targets = ()
            self.setEnabled(False)
            self.message.show()
            self.message.setText(monitor_text("Turning off both monitors…", "در حال خاموش کردن هر دو مانیتور…", "جارٍ إطفاء الشاشتين…"))
            self.limit.start()
            self.proc.start(str(binary()), list(args))
            return
        self.targets = (1, 2) if args[0] in ("both", "status") else (int(args[0]),)
        self.setEnabled(False)
        self.message.show()
        self.message.setText(monitor_text("Checking brightness…", "در حال بررسی روشنایی…", "جارٍ التحقق من السطوع…"))
        self.limit.start()
        self.proc.start(str(binary()), ["brightness", *args])

    def process_error(self, error):
        if error == QProcess.FailedToStart:
            self.finished(-1)

    def finished(self, code, *unused):
        self.limit.stop()
        self.setEnabled(True)
        if not self.targets:
            try:
                report = json.loads(bytes(self.proc.readAllStandardOutput()))
            except ValueError:
                report = None
            if (code == 0 and isinstance(report, dict) and report.get("active_targets") == 2
                    and report.get("sent") is True and report.get("session_off") is True):
                self.message.setText(monitor_text("Windows confirmed display standby.", "ویندوز خاموشی نمایشگرها را تأیید کرد.", "أكّد ويندوز إطفاء الشاشتين."))
            else:
                self.message.setText(monitor_text(
                    "Standby not confirmed. Check that Windows has two active displays.",
                    "خاموشی تأیید نشد. تعداد نمایشگرهای فعال ویندوز را بررسی کن.",
                    "تعذر تأكيد الإطفاء. تأكد من وجود شاشتين نشطتين في ويندوز."))
            return
        try:
            rows = json.loads(bytes(self.proc.readAllStandardOutput()))
            readings = {v["monitor"]: v for v in rows if isinstance(v, dict)}
        except (ValueError, KeyError, TypeError):
            readings = {}
        for i in self.targets:
            slider, number, apply, state = self.rows[i]
            row = readings.get(i, {})
            value = row.get("percent")
            verified = row.get("verified") is True and type(value) is int and 0 <= value <= 100
            for control in (slider, number, apply):
                control.setEnabled(verified)
            number.setSpecialValueText("" if verified else "—")
            if verified:
                number.setValue(value)
                state.setText(monitor_text("Confirmed", "تأییدشده", "تم التحقق") + f"  \u2066{value}%\u2069")
            else:
                number.setValue(0)
                state.setText(monitor_text("No verified reading", "مقدار تأیید نشد", "لم يتم التحقق من السطوع"))
        both = all(row[2].isEnabled() for row in self.rows.values())
        self.minimum.setEnabled(both)
        self.link.setEnabled(both)
        if not both:
            self.link.setChecked(False)
        self.message.setVisible(not both or code != 0)
        self.message.setText("" if both and code == 0 else monitor_text(
            "Check the monitor connection and DDC/CI, then refresh.",
            "اتصال و DDC/CI مانیتور را بررسی کن و بازخوانی را بزن.",
            "تحقق من توصيل الشاشة وإعداد DDC/CI ثم اضغط على تحديث."))

    def done(self, result):
        if self.proc.state() != QProcess.NotRunning:
            self.proc.kill()
            self.proc.waitForFinished(1000)
        super().done(result)


def show_brightness(parent):
    dialog = MonitorBrightness(parent)
    dialog.exec()
    dialog.deleteLater()


class Cloud(QWidget):
    def __init__(self):
        super().__init__()
        self.setLayoutDirection(Qt.RightToLeft if loc.rtl() else Qt.LeftToRight)
        stack = QVBoxLayout(self)
        stack.setContentsMargins(6, 3, 6, 4)
        stack.setSpacing(11)
        self.worker = self.proc = None
        self.probe_generation = 0
        self.probe_in = 2
        self.apps = {}
        self.folder = ""
        self.roots = []
        self.pairing = False
        self.timer = QTimer(self, interval=1000)
        self.timer.timeout.connect(self.poll)
        self.message = QLabel(tr('با «بررسی اتصال» وضعیت دستگاه را از نابو بگیر.'))
        self.message.setTextFormat(Qt.PlainText)
        self.message.setWordWrap(True)
        self.message.setMinimumHeight(48)
        self.message.setObjectName("status")
        stack.addWidget(self.message)
        self.inspect = QPushButton(tr('بررسی اتصال'))
        self.inspect.clicked.connect(lambda: self.check(False))
        self.connect = QPushButton(tr('اتصال به نابو'))
        self.connect.clicked.connect(self.start)
        self.connect.setObjectName("action")
        top = QHBoxLayout()
        for btn in (self.inspect, self.connect):
            top.addWidget(btn)
        stack.addLayout(top)
        self.selection = SessionSelection()
        self.preset = QPushButton("Super Full Access")
        self.preset.clicked.connect(self.toggle_preset)
        self.downloads = None
        self.brightness = None
        self.display_off = None
        if sys.platform == "win32":
            local = QPushButton(monitor_text("Monitor brightness", "روشنایی مانیتورها", "سطوع الشاشات"))
            local.clicked.connect(lambda: show_brightness(self))
            stack.addWidget(local)
        self.options = QWidget()
        opts = QVBoxLayout(self.options)
        opts.setContentsMargins(0, 6, 0, 0)
        opts.setSpacing(9)
        opts.addWidget(self.preset)
        self.note = QLabel(monitor_text(
            "Select local session controls, then review and connect. SSH and deployment are separate.",
            "دسترسی‌های همین نشست را انتخاب کن و بعد از بازبینی وصل شو. SSH و انتشار جداگانه‌اند.",
            "اختر أذونات الجلسة وراجعها قبل الاتصال. مهام SSH والنشر منفصلان."))
        self.note.setObjectName("sub")
        self.note.setWordWrap(True)
        opts.addWidget(self.note)
        self.web = QCheckBox(tr('باز کردن سایت، جست\u200cوجوی وب و مقصدهای انتخابی'))
        self.web.setChecked(True)
        from media_inbox import MediaInbox
        from voice_hud import media_text
        self.media_receiver=None
        self.media_bridge=MediaInbox(self,lambda command: bool(self.media_receiver and self.media_receiver(command)))
        self.media_bridge.lost.connect(self.stop)
        self.media=QCheckBox(media_text("Media · dim, mute, volume and local music","رسانه · نور، صدا و پخش موسیقی محلی","السطوع والصوت والموسيقى المحلية"))
        self.media.setVisible(loc.DESKTOP)
        self.draw = QCheckBox(tr('دریافت شکل با روشن کردن دکمهٔ ابر روی نوار قلم'))
        self.checks = QCheckBox(monitor_text(
            "Allow fixed system, disk and process checks",
            "اجازهٔ بررسی سیستم، دیسک و پردازش‌ها با فرمان‌های ثابت",
            "السماح بفحوصات النظام والقرص والعمليات المحددة"))
        self.checks.setChecked(True)
        for b in (self.web, self.draw, self.checks, self.media):
            opts.addWidget(b)
        ssh_row = QHBoxLayout()
        self.ssh = QCheckBox(monitor_text("SSH tasks", "عملیات SSH", "مهام SSH"))
        self.ssh_host = QLineEdit()
        self.ssh_host.setPlaceholderText(monitor_text("OpenSSH alias", "نام اتصال SSH", "اسم اتصال SSH"))
        self.ssh_host.setMaxLength(63)
        self.ssh_host.setLayoutDirection(Qt.LeftToRight)
        self.ssh_deploy = QCheckBox(monitor_text("Allow deploy", "اجازهٔ انتشار", "السماح بالنشر"))
        self.ssh_host.setEnabled(False)
        self.ssh_deploy.setEnabled(False)
        self.ssh.toggled.connect(self.ssh_host.setEnabled)
        self.ssh.toggled.connect(self.ssh_deploy.setEnabled)
        self.ssh.toggled.connect(lambda enabled: None if enabled else self.ssh_deploy.setChecked(False))
        self.ssh_host.textChanged.connect(lambda _: self.ssh_deploy.setChecked(False))
        for item in (self.ssh, self.ssh_host, self.ssh_deploy):
            ssh_row.addWidget(item)
        opts.addLayout(ssh_row)
        if sys.platform == "win32":
            self.brightness = QCheckBox(monitor_text(
                "Allow remote brightness changes during this session",
                "اجازهٔ تغییر نور مانیتورها از راه دور در این نشست",
                "السماح بتغيير السطوع عن بُعد خلال هذه الجلسة"))
            opts.addWidget(self.brightness)
            self.display_off = QCheckBox(monitor_text(
                "Allow remote standby of both monitors this session",
                "اجازهٔ خاموش کردن هر دو مانیتور از راه دور در این نشست",
                "السماح بإطفاء الشاشتين عن بُعد خلال هذه الجلسة"))
            opts.addWidget(self.display_off)
            self.downloads = QCheckBox(monitor_text(
                "Downloads names only · confirm each request",
                "فقط نام موارد دانلودها با تأیید هر درخواست",
                "أسماء التنزيلات فقط مع تأكيد كل طلب"))
            opts.addWidget(self.downloads)
        row = QHBoxLayout()
        for name, f in (
            (tr('برنامه'), self.pick_app),
            (tr('پوشه'), self.pick_folder),
            (tr('پوشهٔ مدل'), self.pick_models),
            (tr('حذف انتخاب'), self.remove),
        ):
            b = QPushButton(name)
            b.clicked.connect(f)
            row.addWidget(b)
        opts.addLayout(row)
        self.items = QListWidget()
        self.items.setMinimumHeight(64)
        self.items.setMaximumHeight(115)
        self.items.setLayoutDirection(Qt.LeftToRight)
        opts.addWidget(self.items)
        scroll = QScrollArea()
        scroll.setWidgetResizable(True)
        scroll.setStyleSheet("QScrollArea {border:0; background:transparent}")
        scroll.setWidget(self.options)
        scroll.viewport().setAutoFillBackground(False)
        self.options.setAutoFillBackground(False)
        stack.addWidget(scroll, 1)
        note = QLabel(
            tr('این دسترسی\u200cها فقط برای اتصال جدید همین پنل\u200cاند. از پوشهٔ مدل فقط نام و مسیر نسبی فایل\u200cهای مرتبط به حساب نابو فرستاده می\u200cشود.')
        )
        note.setWordWrap(True)
        note.setObjectName("sub")
        stack.addWidget(note)

    def toggle_preset(self):
        if self.proc or self.worker:
            return
        if self.selection.active:
            self.restore_preset()
            return
        self.selection.select(cloud_choices(self))
        self.preset.setText(monitor_text(
            "Restore my previous selection", "بازگرداندن انتخاب قبلی", "استعادة الاختيار السابق"))

    def restore_preset(self):
        self.selection.restore()
        self.preset.setText("Super Full Access")

    def update_rows(self):
        self.items.clear()
        self.rows = []
        for name, path in self.apps.items():
            self.rows.append((name, path))
        if self.folder:
            self.rows.append(("Folder", self.folder))
        self.rows.extend(("Models", path) for path in self.roots)
        self.items.addItems([f"{kind}    ·    {path}" for kind, path in self.rows])

    def remove(self):
        i = self.items.currentRow()
        if i < 0:
            return
        if i < len(self.apps):
            self.apps.pop(list(self.apps)[i])
        elif self.folder and i == len(self.apps):
            self.folder = ""
        else:
            self.roots.remove(self.rows[i][1])
        self.update_rows()

    def pick_app(self):
        if sys.platform == "darwin":
            p, _ = QFileDialog.getOpenFileName(
                self, tr('انتخاب برنامه'), "/Applications", "Applications (*.app)"
            )
        elif sys.platform == "linux":
            p, _ = QFileDialog.getOpenFileName(self, tr('انتخاب فایل اجرایی'), "/usr/bin")
            if p:
                p = str(Path(p).resolve())
                if not Path(p).is_file() or not os.access(p, os.X_OK):
                    return
        else:
            p, _ = QFileDialog.getOpenFileName(
                self, tr('انتخاب برنامه'), "", "Applications (*.exe)"
            )
        if p and (sys.platform == "linux" or Path(p).suffix.lower() in (".exe", ".app")) and len(self.apps) < 20:
            self.apps[Path(p).stem] = p
            self.update_rows()

    def folder_choice(self):
        p = QFileDialog.getExistingDirectory(self, tr('انتخاب پوشه'))
        if p:
            path = Path(p).resolve()
            if (
                path.parent == path
                or path == Path.home()
                or str(path).startswith("\\\\")
            ):
                self.message.setText(tr('یک زیرپوشهٔ محلی مشخص انتخاب کن.'))
                return ""
            return str(path)
        return ""

    def pick_folder(self):
        self.folder = self.folder_choice() or self.folder
        self.update_rows()

    def pick_models(self):
        p = self.folder_choice()
        if p and p not in self.roots and len(self.roots) < 12:
            self.roots.append(p)
        self.update_rows()

    def start(self):
        if self.proc:
            self.stop()
        else:
            self.check(True)

    def check(self, start, *, background=False):
        if self.worker:
            return
        self.inspect.setEnabled(False)
        self.connect.setEnabled(self.proc is not None)
        self.options.setEnabled(False)
        if not background:
            self.message.setText(tr('در حال بررسی اتصال…'))
        if self.proc is None:
            self.path = enrollment()
        path = self.path
        self.probe_generation += 1
        self.active_probe = self.probe_generation
        self.launch = start
        self.worker = Worker(self, lambda cancel, notify: status(path, details=True))
        self.worker.success.connect(self.probe_done)
        self.worker.failure.connect(self.probe_failed)
        self.worker.finished.connect(self.reset)
        self.worker.start()

    def probe_done(self, result):
        if self.active_probe == self.probe_generation:
            self.checked(result)

    def probe_failed(self, *unused):
        if self.active_probe == self.probe_generation:
            self.failed()

    def reset(self):
        self.worker.deleteLater()
        self.worker = None
        self.inspect.setEnabled(True)
        self.connect.setEnabled(True)
        self.options.setEnabled(not self.proc)

    def failed(self, *unused):
        self.message.setText(tr('بررسی اتصال کامل نشد. اینترنت و ثبت دستگاه را بررسی کن.'))

    def grant(self, device):
        nav = self.web.isChecked()
        return dict(
            device=device,
            navigate=nav,
            folder=self.folder if nav else "",
            apps=dict(self.apps) if nav else {},
            models=list(self.roots),
            draw=self.draw.isChecked(),
            checks=self.checks.isChecked(),
            **({"downloads": True} if self.downloads is not None and self.downloads.isChecked() else {}),
            **({"ssh_host": self.ssh_host.text().strip(), "ssh_deploy": self.ssh_deploy.isChecked()}
               if self.ssh.isChecked() else {}),
            **({"display_off": True} if self.display_off is not None and self.display_off.isChecked() else {}),
            **({"brightness": True} if self.brightness is not None and self.brightness.isChecked() else {}),
        )

    def checked(self, result):
        state, device = result[:2]
        checks = result[2] if len(result) == 3 else None
        self.message.setText(
            {
                "new": tr('این دستگاه هنوز ثبت نشده است.'),
                "unlinked": tr('ورود و اتصال دوباره لازم است.'),
                "online": tr('دستگاه آنلاین است. اتصال موجود را حفظ می\u200cکنیم.'),
                "offline": tr('حساب متصل است. عامل دستگاه آفلاین است.'),
                "other": tr('این پروفایل به سرور دیگری متصل است.'),
            }[state]
        )
        if state == "online":
            lines = [self.message.text()]
            if checks is True:
                lines.append(monitor_text(
                    "The agent reports fixed system checks enabled.",
                    "عامل دستگاه فعال بودن بررسی‌های ثابت سیستم را گزارش کرد.",
                    "أبلغ الجهاز بتفعيل فحوصات النظام المحددة."))
            elif checks is False:
                lines.append(monitor_text(
                    "Fixed system checks are off for the connected agent.",
                    "بررسی‌های ثابت سیستم در اتصال فعلی غیرفعال است.",
                    "فحوصات النظام المحددة معطلة في الاتصال الحالي."))
            else:
                lines.append(monitor_text(
                    "The gateway did not report system check availability.",
                    "سرور وضعیت بررسی‌های سیستم را گزارش نکرد.",
                    "لم ترسل البوابة حالة فحوصات النظام."))
            if self.launch and self.proc is None:
                lines.append(monitor_text(
                    "These selections were not applied. Disconnect the other agent locally, wait up to 45 seconds, then review and connect here.",
                    "انتخاب‌های جدید اعمال نشد. اتصال عامل قبلی را روی همین دستگاه قطع کن، تا ۴۵ ثانیه صبر کن و دوباره از این پنل وصل شو.",
                    "لم تطبّق الاختيارات. افصل الاتصال السابق على هذا الجهاز وانتظر حتى ٤٥ ثانية ثم اتصل من هنا."))
            self.message.setText("\n".join(lines))
            return
        if not self.launch or state == "other" or self.proc:
            return
        pair = state in ("new", "unlinked")
        if pair and (
            os.getenv("NABU_INK_AGENT_CONFIG")
            or (self.path and self.path != profiles()[0])
        ):
            self.message.setText(tr('این پروفایل را با راه\u200cانداز اصلی خودش متصل کن.'))
            return
        grant = self.grant(device)
        if "ssh_host" in grant and not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,62}", grant["ssh_host"]):
            self.message.setText(monitor_text("Enter a trusted local SSH alias.",
                "نام اتصال معتبر SSH را روی همین دستگاه وارد کن.", "أدخل اسم اتصال SSH محلي موثوق."))
            return
        summary = (
            tr('برای اتصال دستگاه، صفحهٔ ورود نابو در مرورگر باز شود؟')
            if pair
            else "\n".join(
                [
                    tr('اتصال این پنل تا زمان قطع یا خروج فعال می\u200cماند.'),
                    tr('جست\u200cوجو و وب') if grant["navigate"] else tr('وب خاموش'),
                    monitor_text("Read and change monitor brightness",
                        "خواندن و تغییر روشنایی مانیتورها", "قراءة سطوع الشاشات وتغييره")
                    if grant.get("brightness") else "",
                    self.checks.text() if grant["checks"] else "",
                    self.downloads.text() if grant.get("downloads") else "",
                    (monitor_text("Share SSH alias with Nabu and approve every task", "ارسال نام اتصال SSH به نابو و تأیید هر درخواست",
                                  "مشاركة اسم اتصال SSH مع نابو والموافقة على كل مهمة") + " · " + grant["ssh_host"]
                     + (" · " + self.ssh_deploy.text() if grant["ssh_deploy"] else ""))
                    if grant.get("ssh_host") else "",
                    monitor_text("Turn off both monitors", "خاموش کردن هر دو مانیتور", "إطفاء الشاشتين")
                    if grant.get("display_off") else "",
                    *grant["apps"].values(),
                    grant["folder"],
                    *(tr('نام مدل\u200cها در ') + p for p in self.roots),
                    tr('علامت\u200cگذاری با اجازهٔ جداگانه') if grant["draw"] else "",
                    tr('اتصال را شروع کنم؟'),
                ]
            )
        )
        allow_media=not pair and bool(self.media_receiver) and self.media.isChecked()
        if allow_media:
            from voice_hud import media_text
            summary+="\n"+media_text("Allow online dimming, mute, volume (0–80) and playing tracks by title from the music folder until panel disconnect, without asking again?",
               "تا قطع اتصال پنل، تنظیم نور، میوت، صدا تا ۸۰ و پخش آهنگ با نام از پوشهٔ موسیقی از راه اینترنت بدون پرسش تکراری مجاز باشد؟",
               "السماح بالتحكم عن بعد بالسطوع والصوت والموسيقى حتى قطع الاتصال؟")
        dialog = QMessageBox(self)
        dialog.setWindowTitle("Nabu Commander Cloud")
        dialog.setTextFormat(Qt.PlainText)
        dialog.setText("\n".join(line for line in summary.splitlines() if line.strip()))
        dialog.setStandardButtons(QMessageBox.Yes | QMessageBox.No)
        dialog.setDefaultButton(QMessageBox.No)
        if dialog.exec() != QMessageBox.Yes:
            self.restore_preset()
            return
        try:
            if allow_media:
                grant["media"]=self.media_bridge.enable()
            self.proc = run_local(
                ["verify"]
                if pair
                else ["agent", "--config", str(self.path), "--panel"],
                None if pair else grant,
            )
        except OSError:
            self.media_bridge.disable()
            self.restore_preset()
            self.failed()
            return
        self.pairing = pair
        self.probe_in = 2
        self.options.setEnabled(False)
        self.timer.start()
        self.connect.setText(tr('توقف ورود') if pair else tr('قطع اتصال پنل'))
        self.message.setText(
            tr('ورود را در مرورگر تکمیل کن.')
            if pair
            else monitor_text("Agent started. Waiting for the gateway to confirm.",
                              "عامل اجرا شد. منتظر تأیید اتصال از سرور هستیم.",
                              "بدأ التشغيل. ننتظر تأكيد الاتصال من البوابة.")
        )

    def poll(self):
        if self.proc is None:
            return
        if self.proc.poll() is None:
            self.probe_in, due = next_probe(
                self.probe_in, pairing=self.pairing, busy=self.worker is not None)
            if due:
                self.check(False, background=True)
            return
        ok = self.proc.returncode == 0 and self.pairing
        self.stop()
        self.message.setText(
            tr('ورود انجام شد. برای شروع، اتصال را بزن.')
            if ok
            else tr('عامل متوقف شد. اتصال را دوباره بررسی کن.')
        )

    def stop(self):
        self.probe_generation += 1
        self.media_bridge.disable()
        self.launch = False
        self.restore_preset()
        self.media.setChecked(False)
        self.ssh.setChecked(False)
        self.ssh_host.clear()
        if self.brightness is not None:
            self.brightness.setChecked(False)
            self.display_off.setChecked(False)
            self.downloads.setChecked(False)
        self.timer.stop()
        p, self.proc = self.proc, None
        if p:
            if p.stdin:
                try:
                    p.stdin.close()
                except OSError:
                    pass
            if p.poll() is None:
                if self.pairing:
                    p.terminate()
                try:
                    p.wait(timeout=1)
                except subprocess.TimeoutExpired:
                    p.kill()
                    p.wait()
        self.connect.setText(tr('اتصال به نابو'))
        self.message.setText(tr('اتصال پنل متوقف شد.'))
        self.options.setEnabled(True)
