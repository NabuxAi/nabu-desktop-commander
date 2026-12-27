"""Local stdio MCP server for fixed, read-only Windows checks.

Requests carry a check name only. Never interpolate model data into a script.
An approval lives only inside this MCP process, for one specific check.
"""

import json
from pathlib import Path
import re
import subprocess
import sys
import time
from PySide6.QtCore import Qt, QTimer
from PySide6.QtWidgets import (
    QApplication,
    QCheckBox,
    QDialog,
    QFileDialog,
    QHBoxLayout,
    QLabel,
    QPlainTextEdit,
    QPushButton,
    QVBoxLayout,
)

CHECKS = {
    "powershell_version": (
        "PowerShell version",
        "نسخهٔ پاورشل",
        "$PSVersionTable.PSVersion.ToString()",
        r"\d+(?:\.\d+){1,3}",
    ),
    "windows_version": (
        "Windows version",
        "نسخهٔ ویندوز",
        "[Environment]::OSVersion.Version.ToString()",
        r"\d+(?:\.\d+){1,3}",
    ),
    "local_time": (
        "Local time",
        "ساعت محلی",
        "[DateTime]::Now.ToString('yyyy-MM-dd HH:mm:ss')",
        r"\d{4}-\d\d-\d\d \d\d:\d\d:\d\d",
    ),
    "system_disk_free_gib": (
        "System drive free space (GiB)",
        "فضای آزاد دیسک سیستم (GiB)",
        "[int64]([IO.DriveInfo]::new([IO.Path]::GetPathRoot([Environment]::SystemDirectory)).AvailableFreeSpace / 1GB)",
        r"\d{1,12}",
    ),
    "os_64_bit": (
        "64-bit operating system",
        "سیستم عامل ۶۴ بیتی",
        "[Environment]::Is64BitOperatingSystem",
        r"True|False",
    ),
}
REPEATABLE = {"powershell_version", "local_time", "os_64_bit"}
PROTOCOLS = ("2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25")


def config(fa=False):
    script = Path(__file__).resolve()
    python = script.parent / ".venv" / "Scripts" / "python.exe"
    if not python.is_file():
        raise FileNotFoundError("Install Nabu Pilot first.")
    return {
        "mcpServers": {
            "nabu-windows-checks": {
                "command": str(python),
                "args": ["-I", str(script), "--stdio"] + (["--fa"] if fa else []),
            }
        }
    }


def execute(name):
    _, _, command, pattern = CHECKS[name]
    if sys.platform != "win32":
        raise OSError("Requires Windows")
    import ctypes

    path = ctypes.create_unicode_buffer(32768)
    length = ctypes.windll.kernel32.GetSystemDirectoryW(path, len(path))
    if not 0 < length < len(path):
        raise OSError("Windows directory unavailable")
    root = Path(path.value)
    exe = root / "WindowsPowerShell" / "v1.0" / "powershell.exe"
    result = subprocess.run(
        [str(exe), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", command],
        cwd=root,
        stdin=subprocess.DEVNULL,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        creationflags=subprocess.CREATE_NO_WINDOW,
        timeout=6,
        check=True,
        shell=False,
    )
    value = result.stdout.decode("ascii").strip()
    if not re.fullmatch(pattern, value):
        raise ValueError("Unexpected output")
    return value


class Approval:
    def __init__(self):
        self.name = None
        self.until = 0
        self.remaining = 0

    def allow(self, name):
        if name in REPEATABLE:
            self.name = name
            self.until = time.monotonic() + 600
            self.remaining = 10

    def active(self, name):
        return (
            name in REPEATABLE
            and self.name == name
            and self.remaining > 0
            and time.monotonic() < self.until
        )

    def revoke(self):
        self.name = None
        self.remaining = 0


class Review(QDialog):
    """Preview before running. Output stays local until Share is pressed."""

    def __init__(self, name, grant, fa=False, local=False, parent=None):
        super().__init__(parent)
        self.name, self.grant, self.fa, self.local = name, grant, fa, local
        self.auto = not local and grant.active(name)
        self.value = None
        self.shared = None
        self.setWindowTitle("Nabu Pilot  ·  Windows PowerShell")
        self.setWindowFlag(Qt.WindowStaysOnTopHint)
        self.setMinimumWidth(510)
        self.setStyleSheet("""
        QDialog {background:#1d1631;color:white}
        QLabel,QCheckBox {font-size:14px;color:#f7f4ff}
        QLabel#title {font-size:19px;font-weight:650}
        QPlainTextEdit {background:#130f22;color:#98f1dd;padding:10px;border:1px solid #514271;border-radius:8px;font-family:Consolas;font-size:14px}
        QPushButton {background:#43345e;color:white;border-radius:8px;padding:9px 18px;font-size:14px}
        QPushButton:hover {background:#594783}
        QPushButton#action {background:#7548c7;font-weight:bold}
        QPushButton:disabled {color:#b1a6cb;background:#362b4e}
        """)
        if fa:
            self.setLayoutDirection(Qt.RightToLeft)
        v = QVBoxLayout(self)
        v.setContentsMargins(21, 20, 21, 18)
        v.setSpacing(13)
        label = QLabel(CHECKS[name][int(fa)], objectName="title")
        v.addWidget(label)
        self.note = QLabel()
        self.note.setWordWrap(True)
        v.addWidget(self.note)
        self.code = QPlainTextEdit()
        self.code.setLayoutDirection(Qt.LeftToRight)
        self.code.setReadOnly(True)
        self.code.setPlainText(CHECKS[name][2])
        self.code.setFixedHeight(99)
        v.addWidget(self.code)
        self.repeat = QCheckBox(
            self.txt(
                "Auto-run and return this check up to 10 more times in 10 min",
                "اجرا و ارسال خودکار همین بررسی تا ۱۰ بار دیگر در ۱۰ دقیقه",
            )
        )
        self.repeat.setVisible(not local and not self.auto and name in REPEATABLE)
        v.addWidget(self.repeat)
        row = QHBoxLayout()
        v.addLayout(row)
        self.stop = QPushButton(self.txt("Cancel", "لغو"))
        self.save = QPushButton(self.txt("Save…", "ذخیره…"))
        self.run = QPushButton(self.txt("Run", "اجرا"), objectName="action")
        for button in [self.stop, self.save, self.run]:
            button.setAutoDefault(False)
            row.addWidget(button)
        self.stop.clicked.connect(self.reject)
        self.run.clicked.connect(self.next)
        self.save.clicked.connect(self.save_result)
        self.save.hide()
        self.run.setVisible(not self.auto)
        self.stop.setFocus()
        self.timeout = QTimer(self, singleShot=True)
        self.timeout.timeout.connect(self.reject)
        self.timeout.start(60000)
        if self.auto:
            self.note.setText(
                self.txt(
                    "Returning this result to the local MCP client in 4 seconds. Cancel to stop automatic checks.",
                    "تا ۴ ثانیهٔ دیگر نتیجه به کلاینت محلی MCP برمی‌گردد. لغو، اجرای خودکار را متوقف می‌کند.",
                )
            )
            QTimer.singleShot(4000, self, self.next)
        elif local:
            self.note.setText(
                self.txt(
                    "Local check. You can save the result as text.",
                    "بررسی محلی است. می‌توانی نتیجه را در فایل متنی ذخیره کنی.",
                )
            )
        else:
            self.note.setText(
                self.txt(
                    "A local MCP client requested this check. Run to review the output before sharing. The client may send shared results to a cloud model.",
                    "کلاینت محلی MCP این بررسی را درخواست کرده. ابتدا اجرا کن و نتیجه را ببین. کلاینت می‌تواند نتیجهٔ ارسالی را به مدل ابری بفرستد.",
                )
            )

    def txt(self, en, fa):
        return fa if self.fa else en

    def save_result(self):
        if self.value is None:
            return
        dest, _ = QFileDialog.getSaveFileName(
            self, self.windowTitle(), self.name + ".txt", "Text (*.txt)"
        )
        if dest:
            try:
                Path(dest).write_text(
                    self.name + " = " + self.value + "\n", encoding="utf-8"
                )
            except OSError:
                self.note.setText(
                    self.txt("Could not save the file.", "فایل ذخیره نشد.")
                )

    def next(self):
        if not self.isVisible():
            return
        if self.auto and not self.grant.active(self.name):
            self.reject()
            return
        if self.value is None:
            try:
                self.value = execute(self.name)
            except (OSError, ValueError, subprocess.SubprocessError):
                self.grant.revoke()
                self.run.hide()
                self.repeat.hide()
                self.note.setText(
                    self.txt(
                        "Check failed. No output shared.",
                        "بررسی ناموفق بود. خروجی ارسال نشد.",
                    )
                )
                return
            self.code.setPlainText(self.name + " = " + self.value)
            if not self.auto:
                self.repeat.setEnabled(False)
                self.save.show()
                self.run.setVisible(not self.local)
                self.run.setText(self.txt("Share result", "ارسال نتیجه"))
                self.stop.setText(self.txt("Close", "بستن"))
                self.note.setText(
                    self.txt(
                        "Only the displayed result will be returned to the requesting MCP client.",
                        "فقط همین نتیجه به کلاینت درخواست‌کننده داده می‌شود.",
                    )
                    if not self.local
                    else self.txt("Local result", "نتیجهٔ محلی")
                )
                self.timeout.start(60000)
                self.run.setEnabled(False)
                QTimer.singleShot(750, self, lambda: self.run.setEnabled(True))
                return
        if self.local:
            return
        if self.auto:
            self.grant.remaining -= 1
        elif self.repeat.isChecked():
            self.grant.allow(self.name)
        self.shared = self.value
        self.accept()

    def reject(self):
        self.grant.revoke()
        super().reject()


def review(name, grant, fa):
    dlg = Review(name, grant, fa)
    dlg.exec()
    return dlg.shared


def rpc(request, grant, fa):
    reply = {"jsonrpc": "2.0", "id": None}

    def error(code, msg):
        return {**reply, "error": {"code": code, "message": msg}}

    if (
        not isinstance(request, dict)
        or request.get("jsonrpc") != "2.0"
        or not isinstance(request.get("method"), str)
    ):
        return error(-32600, "Invalid request")
    if "id" not in request or request["id"] is None:
        return None
    if type(request["id"]) not in (str, int):
        return error(-32600, "Invalid id")
    reply["id"] = request["id"]
    method = request["method"]
    params = request.get("params", {})
    if not isinstance(params, dict):
        return error(-32602, "Expected parameters")
    if method == "initialize":
        protocol = params.get("protocolVersion")
        result = {
            "protocolVersion": protocol if protocol in PROTOCOLS else PROTOCOLS[-1],
            "capabilities": {"tools": {}},
            "serverInfo": {"name": "nabu-windows-checks", "version": "0.7.0-beta.11"},
        }
    elif method == "ping":
        result = {}
    elif method == "tools/list":
        result = {
            "tools": [
                {
                    "name": "windows_check",
                    "description": "Ask the local Windows user for one read-only diagnostic. The user can decline or return a single reviewed value.",
                    "inputSchema": {
                        "type": "object",
                        "properties": {
                            "check": {"type": "string", "enum": list(CHECKS)}
                        },
                        "required": ["check"],
                        "additionalProperties": False,
                    },
                    "annotations": {"readOnlyHint": True, "openWorldHint": False},
                }
            ]
        }
    elif method == "tools/call":
        args = params.get("arguments")
        if (
            params.get("name") != "windows_check"
            or not isinstance(args, dict)
            or set(args) != {"check"}
            or not isinstance(args["check"], str)
            or args["check"] not in CHECKS
        ):
            return error(-32602, "Expected a named Windows check")
        name = args["check"]
        value = review(name, grant, fa)
        text = "No result shared." if value is None else name + " = " + value
        result = {"isError": value is None, "content": [{"type": "text", "text": text}]}
    else:
        return error(-32601, "Unknown method")
    return {**reply, "result": result}


def serve():
    if sys.platform != "win32" or "--stdio" not in sys.argv:
        return 2
    app = QApplication([])
    app.setQuitOnLastWindowClosed(False)
    grant = Approval()
    while True:
        line = sys.stdin.buffer.readline(65537)
        if not line or len(line) > 65536:
            break
        if not line.strip():
            continue
        try:
            answer = rpc(json.loads(line), grant, "--fa" in sys.argv)
        except (ValueError, RecursionError):
            answer = {
                "jsonrpc": "2.0",
                "id": None,
                "error": {"code": -32700, "message": "Parse error"},
            }
        if answer:
            print(json.dumps(answer, ensure_ascii=True), flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(serve())
