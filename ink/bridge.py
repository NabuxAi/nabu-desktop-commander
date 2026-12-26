"""Opt-in, one-way inbox for a local Commander agent. No listening port."""

import os
from pathlib import Path
import secrets
import stat
import time
import re
from PySide6.QtCore import QObject, QTimer, Signal
from commands import remote


class Bridge(QObject):
    lost = Signal()

    def __init__(self, parent, apply, root=None):
        super().__init__(parent)
        self.root = root or (Path.home() / ".nabu-ink")
        self.apply = apply
        self.session = self.root / "active"
        self.nonce = ""
        self.timer = QTimer(self, interval=180)
        self.timer.timeout.connect(self.poll)
        self.beat = 0

    def enable(self):
        self.root.mkdir(mode=0o700, parents=True, exist_ok=True)
        info = self.root.lstat()
        if not stat.S_ISDIR(info.st_mode) or (
            os.name != "nt" and (info.st_uid != os.getuid() or info.st_mode & 0o077)
        ):
            raise PermissionError("Ink needs a private folder")
        nonce = secrets.token_hex(16)
        part = self.root / (nonce + ".tmp")
        with part.open("x", encoding="ascii") as f:
            f.write(nonce + " " + str(int(time.time() * 1000)))
        part.replace(self.session)
        self.nonce = nonce
        self.beat = time.monotonic()
        self.timer.start()

    def owns_session(self):
        return (
            self.nonce
            and self.session.is_file()
            and not self.session.is_symlink()
            and self.session.stat().st_size < 64
            and self.session.read_text(encoding="ascii").startswith(self.nonce + " ")
        )

    def disable(self):
        self.timer.stop()
        try:
            if self.owns_session():
                self.session.unlink()
        except (OSError, ValueError):
            pass
        self.nonce = ""

    def poll(self):
        try:
            if not self.owns_session():
                self.disable()
                self.lost.emit()
                return
            if time.monotonic() - self.beat > 2:
                self.session.touch(exist_ok=True)
                self.beat = time.monotonic()
            for request in self.root.glob(self.nonce + "-*.ink"):
                if not re.fullmatch(self.nonce + r"-[a-f0-9]{32}\.ink", request.name):
                    continue
                try:
                    info = request.lstat()
                    if not stat.S_ISREG(info.st_mode) or info.st_size > 64:
                        continue
                    if not -1 <= time.time() - info.st_mtime < 3:
                        request.unlink()
                        continue
                    cmd = remote(request.read_text(encoding="ascii"))
                    if cmd and self.owns_session() and self.apply(cmd):
                        request.rename(request.with_suffix(".ok"))
                    else:
                        request.unlink()
                except (OSError, ValueError):
                    continue
        except (OSError, ValueError):
            self.disable()
            self.lost.emit()
