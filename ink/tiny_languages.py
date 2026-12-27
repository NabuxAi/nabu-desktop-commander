"""Verified language models for the desktop builds. Only one engine is resident."""

import json
import os
import shutil
import tempfile
import urllib.request
from pathlib import Path
import models

manifest = json.loads((models.HERE / "tiny-packs.json").read_text("utf8"))
PACKS = manifest["packs"]
LABELS = manifest["labels"]
CHOICE = {code: file for file, row in PACKS.items() for code in row["codes"]}
CHOICE.update(en="en-ru-uk.tzf.gz", fa="fa.tzf.gz", bn="bn.tzf.gz")
REV = "39021c5372df3d311c9968583c60331e03ab097b"
SOURCES = (
    "https://raw.githubusercontent.com/dkaraush/tinyasr/" + REV + "/models/",
    "https://dkaraush.github.io/tinyasr/models/",
)


def path_for(name, folder=None):
    if name not in PACKS:
        raise ValueError("Unknown model")
    local = (folder or models.HERE / "tiny-fa") / name
    return local if local.is_file() else models.CACHE / "tiny-languages" / name


def present(name, check=True):
    file = path_for(name)
    return (
        file.is_file()
        and file.stat().st_size == PACKS[name]["size"]
        and (not check or models.digest(file) == PACKS[name]["sha256"])
    )


def install(names, cancel, send):
    total = sum(PACKS[name]["size"] for name in names if not present(name, False))
    if total and shutil.disk_usage(Path.home()).free < total + 120 * 1024 * 1024:
        raise ValueError("Insufficient free space")
    for i, name in enumerate(names, 1):
        if cancel.is_set():
            raise InterruptedError()
        if present(name):
            continue
        dest = path_for(name)
        if dest.parent != models.CACHE / "tiny-languages":
            raise ValueError("Reinstall Pilot to repair " + name)
        dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        expected = PACKS[name]["size"]
        for source in SOURCES:
            try:
                with tempfile.TemporaryDirectory(dir=dest.parent) as tmp:
                    part = Path(tmp) / name
                    with (
                        urllib.request.urlopen(source + name, timeout=40) as r,
                        part.open("wb") as out,
                    ):
                        if not r.url.startswith("https://"):
                            raise ValueError("HTTPS required")
                        while buf := r.read(524288):
                            if cancel.is_set():
                                raise InterruptedError()
                            out.write(buf)
                            if out.tell() > expected:
                                raise ValueError("Invalid model")
                            send(
                                f"{i}/{len(names)}    {name.split('.')[0]}   {100 * out.tell() // expected}%"
                            )
                    if (
                        part.stat().st_size != expected
                        or models.digest(part) != PACKS[name]["sha256"]
                    ):
                        raise ValueError("Invalid model")
                    os.replace(part, dest)
                break
            except InterruptedError:
                raise
            except (OSError, ValueError):
                continue
        else:
            raise ValueError("Download failed. Retry " + name)
    return True


def select_language(bar):
    from PySide6.QtCore import Qt
    from PySide6.QtWidgets import (
        QDialog,
        QVBoxLayout,
        QHBoxLayout,
        QListWidget,
        QListWidgetItem,
        QLineEdit,
        QPushButton,
        QLabel,
        QMessageBox,
    )
    import desktop_locale as loc
    from assistant_engine import Worker

    fa = loc.LANG == "fa"

    class Picker(QDialog):
        def __init__(self):
            super().__init__(
                bar if bar.isVisible() or not bar.resident else bar.resident.hud
            )
            self.worker = None
            self.setWindowTitle("TinyASR  ·  Nabu Pilot")
            self.setMinimumSize(438, 490)
            self.setWindowFlag(Qt.WindowStaysOnTopHint, True)
            self.setStyleSheet(
                "QDialog{background:#17182a;color:white} QLabel{color:#dedaf9;} QPushButton,QListWidget,QLineEdit{background:#25273e;color:white;border:1px solid #48475b;padding:8px;border-radius:8px} QListWidget::item{padding:6px} QListWidget::item:selected,QPushButton#use{background:#674bd6;color:white} QPushButton:disabled{color:#88889a}"
            )
            layout = QVBoxLayout(self)
            layout.setContentsMargins(18, 18, 18, 18)
            layout.addWidget(
                QLabel("زبان گفتار و گویش" if fa else "Speech language and dialect")
            )
            find = QLineEdit()
            find.setPlaceholderText("جست‌وجوی زبان…" if fa else "Search name or code…")
            layout.addWidget(find)
            self.list = QListWidget()
            layout.addWidget(self.list)
            self.info = QLabel()
            self.info.setWordWrap(True)
            layout.addWidget(self.info)
            actions = QHBoxLayout()
            self.use = QPushButton("استفاده" if fa else "Use language")
            self.use.setObjectName("use")
            self.all = QPushButton("دانلود همه" if fa else "Download all")
            self.cancel = QPushButton("بستن" if fa else "Close")
            for b in (self.use, self.all, self.cancel):
                actions.addWidget(b)
            layout.addLayout(actions)
            self.list.currentItemChanged.connect(self.details)
            self.use.clicked.connect(lambda: self.download(False))
            self.all.clicked.connect(lambda: self.download(True))
            self.cancel.clicked.connect(self.reject)
            find.textChanged.connect(self.filter)
            self.find = find
            self.fill()
            loc.style(self)

        def fill(self):
            self.list.clear()
            value = loc.tiny_code() or (
                "fa"
                if loc.persian_voice()
                else (loc.LANG if loc.LANG in LABELS else "en")
            )
            for code in sorted(
                LABELS,
                key=lambda c: (c not in ("fa", "en", "ar", "ar-Gulf"), LABELS[c]),
            ):
                row = QListWidgetItem(
                    ("✓  " if present(CHOICE[code], False) else "")
                    + LABELS[code]
                    + "   ["
                    + code
                    + "]"
                )
                row.setData(Qt.UserRole, code)
                self.list.addItem(row)
                if code == value:
                    self.list.setCurrentItem(row)
            self.filter(self.find.text())

        def filter(self, text):
            first = None
            for i in range(self.list.count()):
                item = self.list.item(i)
                item.setHidden(text.casefold() not in item.text().casefold())
                if first is None and not item.isHidden():
                    first = item
            if not self.list.currentItem() or self.list.currentItem().isHidden():
                self.list.setCurrentItem(first)
            self.use.setEnabled(first is not None and self.worker is None)

        def details(self, current, *_):
            if not current:
                return
            name = CHOICE[current.data(Qt.UserRole)]
            self.info.setText(
                ("آمادهٔ استفاده" if fa else "Available offline")
                if present(name, False)
                else f"{name.split('.')[0]}  ·  {PACKS[name]['size'] / 1048576:.1f} MiB"
            )

        def download(self, all_files):
            if self.worker:
                return
            if all_files:
                need = sum(r["size"] for f, r in PACKS.items() if not present(f, False))
                if (
                    need
                    and QMessageBox.question(
                        self,
                        "TinyASR",
                        ("دانلود همهٔ مدل‌ها؟  " if fa else "Download all models?  ")
                        + f"{need / 1048576:.0f} MiB",
                        QMessageBox.Yes | QMessageBox.No,
                        QMessageBox.No,
                    )
                    != QMessageBox.Yes
                ):
                    return
                self.code = ""
                names = list(PACKS)
            else:
                if not self.list.currentItem():
                    return
                self.code = self.list.currentItem().data(Qt.UserRole)
                names = [CHOICE[self.code]]
            for w in (self.use, self.all, self.find, self.list):
                w.setEnabled(False)
            self.cancel.setText("لغو" if fa else "Cancel")
            self.worker = Worker(
                self, lambda cancel, send: install(names, cancel, send)
            )
            self.worker.progress.connect(self.info.setText)
            self.worker.failure.connect(self.info.setText)
            self.worker.success.connect(self.saved)
            self.worker.finished.connect(self.finished_job)
            self.success = False
            self.worker.start()

        def saved(self, _):
            self.success = True

        def finished_job(self):
            aborted = self.worker.cancel.is_set()
            self.worker.deleteLater()
            self.worker = None
            if aborted:
                super().reject()
                return
            if self.success and self.code:
                loc.set_tiny(self.code)
                bar.tell("TinyASR · " + LABELS[self.code])
                self.accept()
                return
            for w in (self.use, self.all, self.find, self.list):
                w.setEnabled(True)
            self.cancel.setText("بستن" if fa else "Close")
            if self.success:
                self.fill()
                self.info.setText("✓  TinyASR")

        def reject(self):
            if self.worker:
                self.worker.cancel.set()
                return
            super().reject()

    bar.session.reset_screen_consent()
    if bar.mic.isChecked():
        bar.mic.click()
    picker = Picker()
    picker.exec()
    picker.deleteLater()
