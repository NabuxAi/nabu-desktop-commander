"""Only a foreground, explicitly granted media session. No network listener."""

import os
from pathlib import Path
import re
import secrets
import stat
import time

from PySide6.QtCore import QTimer, QObject, Signal
from PySide6.QtWidgets import QApplication
import pilot_modes


def decode(raw):
    if raw in {
        "dim",
        "bright",
        "reset",
        "mute",
        "unmute",
        "pause",
        "resume",
        "stop_music",
    }:
        return raw, None
    verb, _, value = raw.partition(" ")
    if verb == "brightness" and re.fullmatch(r"[2-9][0-9]|100", value):
        return verb, int(value)
    if verb == "volume" and re.fullmatch(r"[0-9]|[1-7][0-9]|80", value):
        return verb, int(value)
    if (
        verb == "play"
        and 1 <= len(value) <= 80
        and value[0].isalnum()
        and all(c.isalnum() or c in " _'-" for c in value)
    ):
        return verb, value
    return None


class MediaInbox(QObject):
    lost = Signal()

    def __init__(self, parent, apply, root=None):
        super().__init__(parent)
        self.root = root or Path.home() / ".nabu-media"
        self.marker = self.root / "active"
        self.apply = apply
        self.nonce = ""
        self.timer = QTimer(self, interval=180)
        self.timer.timeout.connect(self.poll)
        self.beat = 0

    def enable(self):
        self.disable()
        self.root.mkdir(mode=0o700, exist_ok=True)
        info = self.root.lstat()
        if not stat.S_ISDIR(info.st_mode) or (
            os.name != "nt" and (info.st_uid != os.getuid() or info.st_mode & 0o077)
        ):
            raise PermissionError("Private folder required")
        nonce = secrets.token_hex(16)
        part = self.root / (nonce + ".tmp")
        with part.open("x", encoding="ascii") as f:
            f.write(nonce)
        part.replace(self.marker)
        self.nonce = nonce
        self.beat = time.monotonic()
        self.timer.start()
        return nonce

    def owns(self):
        return bool(
            self.nonce
            and stat.S_ISREG(self.marker.lstat().st_mode)
            and self.marker.stat().st_size == 32
            and self.marker.read_text("ascii") == self.nonce
        )

    def disable(self):
        self.timer.stop()
        try:
            if self.owns():
                self.marker.unlink()
        except (OSError, ValueError):
            pass
        self.nonce = ""

    def poll(self):
        try:
            if (
                not self.owns()
                or not pilot_modes.interactive()
                or time.monotonic() - self.beat > 6
            ):
                self.disable()
                self.lost.emit()
                return
            if time.monotonic() - self.beat > 2:
                self.marker.touch(exist_ok=True)
                self.beat = time.monotonic()
            for path in self.root.glob(self.nonce + "-*.media"):
                if not re.fullmatch(self.nonce + r"-[0-9a-f]{32}\.media", path.name):
                    continue
                info = path.lstat()
                if (
                    not stat.S_ISREG(info.st_mode)
                    or info.st_size > 256
                    or not -1 <= time.time() - info.st_mtime < 3
                ):
                    continue
                command = decode(path.read_text("utf8"))
                if (
                    command
                    and self.owns()
                    and not QApplication.activeModalWidget()
                    and self.apply(command)
                ):
                    path.rename(path.with_suffix(".ok"))
                else:
                    path.unlink()
        except (ValueError, OSError):
            self.disable()
            self.lost.emit()
