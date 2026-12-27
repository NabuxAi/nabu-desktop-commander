"""Explicit, restricted Commander Cloud session. The enrollment stays untouched."""

import desktop_locale as loc
from desktop_locale import tr
import http.client
import json
import os
from pathlib import Path
import subprocess
import sys

from PySide6.QtCore import Qt, QTimer
from PySide6.QtWidgets import (
    QWidget,
    QLabel,
    QVBoxLayout,
    QHBoxLayout,
    QPushButton,
    QFileDialog,
    QCheckBox,
    QMessageBox,
    QListWidget,
)
from assistant_engine import Worker, binary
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


def status(path):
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
        state = json.loads(reply.read(4096))
        if state.get("linked") is False:
            return ("unlinked", device)
        if state.get("linked") is not True or type(state.get("online")) is not bool:
            raise ValueError("bad link status")
        return ("online" if state["online"] else "offline", device)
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


class Cloud(QWidget):
    def __init__(self):
        super().__init__()
        self.setLayoutDirection(Qt.RightToLeft if loc.rtl() else Qt.LeftToRight)
        stack = QVBoxLayout(self)
        stack.setContentsMargins(6, 3, 6, 4)
        stack.setSpacing(11)
        self.worker = self.proc = None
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
        self.options = QWidget()
        opts = QVBoxLayout(self.options)
        opts.setContentsMargins(0, 6, 0, 0)
        opts.setSpacing(9)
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
        self.display_off = QCheckBox(media_text("Allow standby of both monitors", "اجازهٔ خاموش کردن هر دو مانیتور", "السماح بإطفاء الشاشتين"))
        self.display_off.setVisible(sys.platform == "win32")
        for b in (self.web, self.draw, self.media, self.display_off):
            opts.addWidget(b)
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
        stack.addWidget(self.options)
        note = QLabel(
            tr('این دسترسی\u200cها فقط برای اتصال جدید همین پنل\u200cاند. از پوشهٔ مدل فقط نام و مسیر نسبی فایل\u200cهای مرتبط به حساب نابو فرستاده می\u200cشود.')
        )
        note.setWordWrap(True)
        note.setObjectName("sub")
        stack.addWidget(note)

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

    def check(self, start):
        if self.worker:
            return
        self.inspect.setEnabled(False)
        self.connect.setEnabled(False)
        self.options.setEnabled(False)
        self.message.setText(tr('در حال بررسی اتصال…'))
        self.path = enrollment()
        self.launch = start
        self.worker = Worker(self, lambda cancel, notify: status(self.path))
        self.worker.success.connect(self.checked)
        self.worker.failure.connect(self.failed)
        self.worker.finished.connect(self.reset)
        self.worker.start()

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
            **({"display_off": True} if sys.platform == "win32" and self.display_off.isChecked() else {}),
        )

    def checked(self, result):
        state, device = result
        self.message.setText(
            {
                "new": tr('این دستگاه هنوز ثبت نشده است.'),
                "unlinked": tr('ورود و اتصال دوباره لازم است.'),
                "online": tr('دستگاه آنلاین است. اتصال موجود را حفظ می\u200cکنیم.'),
                "offline": tr('حساب متصل است. عامل دستگاه آفلاین است.'),
                "other": tr('این پروفایل به سرور دیگری متصل است.'),
            }[state]
        )
        if self.launch and state=="online" and (self.media.isChecked() or self.display_off.isChecked()) and not self.proc:
            from voice_hud import media_text
            self.message.setText(media_text("Another agent is online. Stop it on this computer first. Reconnect from this panel once it is offline.",
                "عامل قبلی آنلاین است. ابتدا آن را روی همین دستگاه متوقف کن. وقتی آفلاین شد اتصال را از این پنل بزن.",
                "أوقف الوكيل الآخر على الجهاز أولاً ثم أعد الاتصال من هنا."))
        if not self.launch or state in ("online", "other") or self.proc:
            return
        pair = state in ("new", "unlinked")
        if pair and (
            os.getenv("NABU_INK_AGENT_CONFIG")
            or (self.path and self.path != profiles()[0])
        ):
            self.message.setText(tr('این پروفایل را با راه\u200cانداز اصلی خودش متصل کن.'))
            return
        grant = self.grant(device)
        summary = (
            tr('برای اتصال دستگاه، صفحهٔ ورود نابو در مرورگر باز شود؟')
            if pair
            else "\n".join(
                [
                    tr('اتصال این پنل تا زمان قطع یا خروج فعال می\u200cماند.'),
                    tr('جست\u200cوجو و وب') if grant["navigate"] else tr('وب خاموش'),
                    *grant["apps"].values(),
                    grant["folder"],
                    *(tr('نام مدل\u200cها در ') + p for p in self.roots),
                    tr('علامت\u200cگذاری با اجازهٔ جداگانه') if grant["draw"] else "",
                    tr('اتصال را شروع کنم؟'),
                ]
            )
        )
        if not pair and grant.get("display_off"):
            from voice_hud import media_text
            summary += "\n" + media_text("Allow standby of both monitors for this session?", "خاموش کردن هر دو مانیتور در این نشست مجاز باشد؟", "هل تسمح بإطفاء الشاشتين لهذه الجلسة؟")
        allow_media=not pair and bool(self.media_receiver) and self.media.isChecked()
        if allow_media:
            from voice_hud import media_text
            summary+="\n"+media_text("Allow online dimming, mute, volume (0–80) and playing tracks by title from the music folder until panel disconnect, without asking again?",
               "تا قطع اتصال پنل، تنظیم نور، میوت، صدا تا ۸۰ و پخش آهنگ با نام از پوشهٔ موسیقی از راه اینترنت بدون پرسش تکراری مجاز باشد؟",
               "السماح بالتحكم عن بعد بالسطوع والصوت والموسيقى حتى قطع الاتصال؟")
        dialog = QMessageBox(self)
        dialog.setWindowTitle("Nabu Commander Cloud")
        dialog.setTextFormat(Qt.PlainText)
        dialog.setText(summary)
        dialog.setStandardButtons(QMessageBox.Yes | QMessageBox.No)
        dialog.setDefaultButton(QMessageBox.No)
        if dialog.exec() != QMessageBox.Yes:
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
            self.failed()
            return
        self.pairing = pair
        self.options.setEnabled(False)
        self.timer.start()
        self.connect.setText(tr('توقف ورود') if pair else tr('قطع اتصال پنل'))
        self.message.setText(
            tr('ورود را در مرورگر تکمیل کن.')
            if pair
            else tr('عامل پنل اجرا شد. برای تأیید آنلاین بودن، اتصال را بررسی کن.')
        )

    def poll(self):
        if self.proc is None or self.proc.poll() is None:
            return
        ok = self.proc.returncode == 0 and self.pairing
        self.stop()
        self.message.setText(
            tr('ورود انجام شد. برای شروع، اتصال را بزن.')
            if ok
            else tr('عامل متوقف شد. اتصال را دوباره بررسی کن.')
        )

    def stop(self):
        self.media_bridge.disable()
        self.media.setChecked(False)
        self.display_off.setChecked(False)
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
