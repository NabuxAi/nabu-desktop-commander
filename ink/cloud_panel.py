"""Explicit, restricted Commander Cloud session. The enrollment stays untouched."""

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
        self.setLayoutDirection(Qt.RightToLeft)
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
        self.message = QLabel("با «بررسی اتصال» وضعیت دستگاه را از نابو بگیر.")
        self.message.setTextFormat(Qt.PlainText)
        self.message.setWordWrap(True)
        self.message.setMinimumHeight(48)
        self.message.setObjectName("status")
        stack.addWidget(self.message)
        self.inspect = QPushButton("بررسی اتصال")
        self.inspect.clicked.connect(lambda: self.check(False))
        self.connect = QPushButton("اتصال به نابو")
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
        self.web = QCheckBox("باز کردن سایت، جست‌وجوی وب و مقصدهای انتخابی")
        self.web.setChecked(True)
        self.draw = QCheckBox("دریافت شکل با روشن کردن دکمهٔ ابر روی نوار قلم")
        for b in (self.web, self.draw):
            opts.addWidget(b)
        row = QHBoxLayout()
        for name, f in (
            ("برنامه", self.pick_app),
            ("پوشه", self.pick_folder),
            ("پوشهٔ مدل", self.pick_models),
            ("حذف انتخاب", self.remove),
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
            "این دسترسی‌ها فقط برای اتصال جدید همین پنل‌اند. از پوشهٔ مدل فقط نام و مسیر نسبی فایل‌های مرتبط به حساب نابو فرستاده می‌شود."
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
                self, "انتخاب برنامه", "/Applications", "Applications (*.app)"
            )
        elif sys.platform == "linux":
            p, _ = QFileDialog.getOpenFileName(self, "انتخاب فایل اجرایی", "/usr/bin")
            if p:
                p = str(Path(p).resolve())
                if not Path(p).is_file() or not os.access(p, os.X_OK):
                    return
        else:
            p, _ = QFileDialog.getOpenFileName(
                self, "انتخاب برنامه", "", "Applications (*.exe)"
            )
        if p and (sys.platform == "linux" or Path(p).suffix.lower() in (".exe", ".app")) and len(self.apps) < 20:
            self.apps[Path(p).stem] = p
            self.update_rows()

    def folder_choice(self):
        p = QFileDialog.getExistingDirectory(self, "انتخاب پوشه")
        if p:
            path = Path(p).resolve()
            if (
                path.parent == path
                or path == Path.home()
                or str(path).startswith("\\\\")
            ):
                self.message.setText("یک زیرپوشهٔ محلی مشخص انتخاب کن.")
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
        self.message.setText("در حال بررسی اتصال…")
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
        self.message.setText("بررسی اتصال کامل نشد. اینترنت و ثبت دستگاه را بررسی کن.")

    def grant(self, device):
        nav = self.web.isChecked()
        return dict(
            device=device,
            navigate=nav,
            folder=self.folder if nav else "",
            apps=dict(self.apps) if nav else {},
            models=list(self.roots),
            draw=self.draw.isChecked(),
        )

    def checked(self, result):
        state, device = result
        self.message.setText(
            {
                "new": "این دستگاه هنوز ثبت نشده است.",
                "unlinked": "ورود و اتصال دوباره لازم است.",
                "online": "دستگاه آنلاین است. اتصال موجود را حفظ می‌کنیم.",
                "offline": "حساب متصل است. عامل دستگاه آفلاین است.",
                "other": "این پروفایل به سرور دیگری متصل است.",
            }[state]
        )
        if not self.launch or state in ("online", "other") or self.proc:
            return
        pair = state in ("new", "unlinked")
        if pair and (
            os.getenv("NABU_INK_AGENT_CONFIG")
            or (self.path and self.path != profiles()[0])
        ):
            self.message.setText("این پروفایل را با راه‌انداز اصلی خودش متصل کن.")
            return
        grant = self.grant(device)
        summary = (
            "برای اتصال دستگاه، صفحهٔ ورود نابو در مرورگر باز شود؟"
            if pair
            else "\n".join(
                [
                    "اتصال این پنل تا زمان قطع یا خروج فعال می‌ماند.",
                    "جست‌وجو و وب" if grant["navigate"] else "وب خاموش",
                    *grant["apps"].values(),
                    grant["folder"],
                    *("نام مدل‌ها در " + p for p in self.roots),
                    "علامت‌گذاری با اجازهٔ جداگانه" if grant["draw"] else "",
                    "اتصال را شروع کنم؟",
                ]
            )
        )
        dialog = QMessageBox(self)
        dialog.setWindowTitle("Nabu Commander Cloud")
        dialog.setTextFormat(Qt.PlainText)
        dialog.setText(summary)
        dialog.setStandardButtons(QMessageBox.Yes | QMessageBox.No)
        dialog.setDefaultButton(QMessageBox.No)
        if dialog.exec() != QMessageBox.Yes:
            return
        try:
            self.proc = run_local(
                ["verify"]
                if pair
                else ["agent", "--config", str(self.path), "--panel"],
                None if pair else grant,
            )
        except OSError:
            self.failed()
            return
        self.pairing = pair
        self.options.setEnabled(False)
        self.timer.start()
        self.connect.setText("توقف ورود" if pair else "قطع اتصال پنل")
        self.message.setText(
            "ورود را در مرورگر تکمیل کن."
            if pair
            else "عامل پنل اجرا شد. برای تأیید آنلاین بودن، اتصال را بررسی کن."
        )

    def poll(self):
        if self.proc is None or self.proc.poll() is None:
            return
        ok = self.proc.returncode == 0 and self.pairing
        self.stop()
        self.message.setText(
            "ورود انجام شد. برای شروع، اتصال را بزن."
            if ok
            else "عامل متوقف شد. اتصال را دوباره بررسی کن."
        )

    def stop(self):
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
        self.connect.setText("اتصال به نابو")
        self.message.setText("اتصال پنل متوقف شد.")
        self.options.setEnabled(True)
