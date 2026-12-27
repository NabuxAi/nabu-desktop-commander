"""Model picker. Opening this window never installs models or starts the mic."""

import desktop_locale as loc
from desktop_locale import tr
import sys
import json
from pathlib import Path
from PySide6.QtCore import Qt, Signal
from PySide6.QtWidgets import (
    QCheckBox,
    QComboBox,
    QDialog,
    QFileDialog,
    QFormLayout,
    QHBoxLayout,
    QLabel,
    QPushButton,
    QVBoxLayout,
    QPlainTextEdit,
)
import models
import find_models
from assistant_engine import Worker, install


def load_settings():
    try:
        data = json.loads((models.CACHE / "settings.json").read_text(encoding="utf8"))
        if isinstance(data, dict) and data.get("speech") in (
            "vosk",
            "tinyasr",
            "whisper-tiny",
            "whisper-base",
            "whisper-small",
        ):
            return data
    except (OSError, ValueError):
        pass
    return {"speech": "vosk", "vision": "", "speed": 650, "shortcut": True}


def save_settings(value):
    models.CACHE.mkdir(parents=True, exist_ok=True, mode=0o700)
    file = models.CACHE / "settings.json"
    tmp = file.with_suffix(".tmp")
    tmp.write_text(json.dumps(value, ensure_ascii=False, indent=2), encoding="utf8")
    tmp.replace(file)


class Setup(QDialog):
    acceptedSettings = Signal(object)

    def __init__(self, owner):
        super().__init__(owner)
        self.setWindowTitle(tr('Nabu Pilot · مدل\u200cهای محلی'))
        self.setMinimumWidth(484)
        self.setStyleSheet("""
            QDialog{background:#21113d;color:white;}
            QLabel,QCheckBox{color:#d7e5f5;font-size:14px;}
            QCheckBox{spacing:9px;}
            QLabel#title{color:#dcc1ff;font-size:21px;font-weight:700;}
            QComboBox,QPushButton{background:#422970;color:#eff7ff;padding:9px;border-radius:8px;}
            QComboBox QAbstractItemView{background:#321d5c;color:white;}
            QPushButton#go{background:#7940c8;font-weight:700;}
            QPushButton:hover{background:#563991;}
            QPushButton:disabled{color:#8495a5;}
        """)
        self.worker = None
        self.custom = None
        self.saved = load_settings()
        self.hw = h = models.probe()
        recommended, vision, fallback = models.plan(h)
        recommended=loc.engine(recommended)
        self.fallback_key = fallback
        main = QVBoxLayout(self)
        main.setSpacing(12)
        main.setContentsMargins(22, 19, 22, 19)
        main.addWidget(QLabel("Nabu Pilot", objectName="title"))
        main.addWidget(QLabel(f"{h.os} {h.arch}   ·   {h.cores} cores   ·   {h.ram:.1f} GiB RAM"))
        main.addWidget(
            QLabel(f"Available    RAM {h.available:.1f}    GPU {h.vram:.1f}    Disk {h.disk:.1f} GiB")
        )
        form = QFormLayout()
        self.asr, self.vision, self.speed = QComboBox(), QComboBox(), QComboBox()
        self.asr.addItem(tr('Vosk · فرمان\u200cهای رسم'), "vosk")
        if h.tiny:
            self.asr.addItem(("TinyASR · "+(loc.tiny_code() or "fa")) if models.language_picker() else tr("TinyASR · فارسی"), "tinyasr")
        for size in ("tiny", "base", "small"):
            self.asr.addItem("Whisper " + size.title(), "whisper-" + size)
        self.vision.addItem(tr('بدون مدل بینایی'), "")
        if vision:
            for n in [2, 4, 8, 32]:
                name = f"guiowl-{n}b"
                self.vision.addItem(f"GUI-Owl 1.5 · {n}B", name)
                if name == vision:
                    break
        if models.runtime(h):
            self.vision.addItem(tr('مدل اختصاصی · GGUF'), "custom")
        for label, value in [(tr('آهسته'), 1250), (tr('معمولی'), 650), (tr('سریع'), 250)]:
            self.speed.addItem(label, value)
        self.asr.setCurrentIndex(max(0, self.asr.findData(recommended)))
        self.vision.setCurrentIndex(max(0, self.vision.findData(vision)))
        self.speed.setCurrentIndex(max(0, self.speed.findData(self.saved.get("speed", 650))))
        form.addRow(tr('گفتار فارسی'), self.asr)
        form.addRow(tr('ارائه\u200cدهندهٔ بینایی'), self.vision)
        form.addRow(tr('سرعت نشانگر'), self.speed)
        main.addLayout(form)
        self.find_btn = QPushButton(tr('جست\u200cوجوی مدل\u200cهای موجود در این کامپیوتر'))
        self.find_btn.clicked.connect(self.search)
        main.addWidget(self.find_btn)
        self.results = QPlainTextEdit()
        self.results.setReadOnly(True)
        self.results.setStyleSheet("background:#162638;color:#daf2ed;padding:6px;")
        self.results.setMaximumHeight(114)
        self.results.hide()
        main.addWidget(self.results)
        self.pick = QPushButton(tr('انتخاب وزن\u200cها و پروژکتور تصویر'))
        self.pick.clicked.connect(self.choose)
        main.addWidget(self.pick)
        self.alt = QCheckBox(tr('در صورت خطا از ') + fallback + tr(' استفاده کن'))
        self.keys = QCheckBox(tr('میان\u200cبر سراسری Ctrl + Shift + Space'))
        self.keys.setChecked(sys.platform != "linux" and self.saved.get("shortcut", True))
        if sys.platform == "linux":
            self.keys.setEnabled(False)
            self.keys.setText(tr('در لینوکس از منوی پنل استفاده کنید'))
        main.addWidget(self.alt)
        main.addWidget(self.keys)
        self.control = QCheckBox(tr('اجازهٔ کنترل محلی با تأیید هر گام') if not models.bundled_tiny() else ('کنترل محلی دسکتاپ' if loc.LANG=='fa' else 'Local desktop permission'))
        self.control.setChecked(self.saved.get("allow_desktop_control", False))
        main.addWidget(self.control)
        self.follow = QCheckBox(tr('پیگیری تغییر صفحه در حالت راهنما · ۶۰ ثانیه'))
        self.follow.setChecked(self.saved.get("follow", False))
        main.addWidget(self.follow)
        self.recommendation = QLabel((tr('پیشنهاد دستگاه    ') + f'{recommended}' + '   /   ' + (vision or tr("فقط گفتار"))))
        self.recommendation.setWordWrap(True)
        main.addWidget(self.recommendation)
        self.status = QLabel()
        self.status.setWordWrap(True)
        self.status.setMinimumHeight(48)
        self.status.setTextFormat(Qt.PlainText)
        main.addWidget(self.status)
        self.go = QPushButton(tr('نصب و استفاده'), objectName="go")
        self.cancel_button = QPushButton(tr('بستن'))
        self.cancel_button.clicked.connect(self.reject)
        self.go.clicked.connect(self.start_install)
        row = QHBoxLayout()
        row.addWidget(self.cancel_button)
        row.addWidget(self.go)
        main.addLayout(row)
        self.asr.currentIndexChanged.connect(self.details)
        self.vision.currentIndexChanged.connect(self.details)
        self.alt.toggled.connect(self.details)
        if (models.CACHE / "settings.json").is_file():
            if self.asr.findData(self.saved["speech"]) >= 0:
                self.asr.setCurrentIndex(self.asr.findData(self.saved["speech"]))
            current = self.vision.findData(self.saved.get("vision", ""))
            if current >= 0:
                self.vision.setCurrentIndex(current)
            self.custom = self.saved.get("custom")
            self.alt.setChecked(bool(self.saved.get("fallback")))
        if loc.tiny_code() or loc.persian_voice():
            self.asr.setCurrentIndex(max(0,self.asr.findData("tinyasr")))
        if loc.DESKTOP and loc.speech_language()!="fa" and not models.language_picker():
            if self.asr.currentData() in ("tinyasr","vosk"):
                self.asr.setCurrentIndex(self.asr.findData("whisper-tiny"))
            for name in ("tinyasr","vosk"):
                idx=self.asr.findData(name)
                if idx>=0:self.asr.model().item(idx).setEnabled(False)
        self.details()
        loc.style(self)

    def search(self):
        if self.worker and self.worker.isRunning():
            return
        self.worker = Worker(
            self, lambda cancel, send: find_models.search(find_models.roots(Path.home()), cancel, send)
        )
        self.go.setEnabled(False)
        self.find_btn.setEnabled(False)
        self.worker.progress.connect(self.status.setText)
        self.worker.success.connect(self.found)
        self.worker.failure.connect(self.status.setText)
        self.worker.finished.connect(self.finished_install)
        self.worker.start()

    def found(self, data):
        files, denied, truncated = data
        self.results.setPlainText("\n".join(files) or tr('در پوشه\u200cهای بررسی\u200cشده فایلی پیدا نشد'))
        self.results.show()
        self.status.setText(
            (f'{len(files)}' + tr(' فایل    •    ') + f'{denied}' + tr(' پوشهٔ غیرقابل دسترس'))
            + (tr('    •    جست\u200cوجو محدود شد') if truncated else "")
        )
        self.adjustSize()

    def choose(self):
        paths = []
        for title in (tr('وزن\u200cهای ادغام\u200cشدهٔ Nabu Pilot'), tr('پروژکتور متناسب با همین مدل')):
            name, _ = QFileDialog.getOpenFileName(self, title, "", "GGUF (*.gguf)")
            if not name:
                return
            with open(name, "rb") as fh:
                if fh.read(4) != b"GGUF" or name in paths:
                    self.status.setText(tr('دو فایل متفاوت و معتبر GGUF لازم است'))
                    return
            paths.append(name)
        if sum(Path(p).stat().st_size for p in paths) / models.GB > max(
            self.hw.vram, self.hw.available - 1.5
        ):
            self.status.setText(tr('برای این مدل حافظهٔ کافی در دسترس نیست'))
            return
        self.custom = paths
        self.details()

    def selection(self):
        voice, vision = self.asr.currentData(), self.vision.currentData()
        return dict(
            provider="gui-owl"
            if vision.startswith("guiowl-")
            else ("nabu-pilot" if vision == "custom" else "none"),
            speech=voice,
            vision=vision,
            runtime=models.runtime(self.hw),
            allow_desktop_control=self.control.isChecked(),
            follow=self.follow.isChecked(),
            speed=self.speed.currentData(),
            shortcut=self.keys.isChecked(),
            custom=self.custom if vision == "custom" else None,
            fallback=self.fallback_key if self.alt.isChecked() and voice == "tinyasr" else "",
        )

    def details(self):
        v = self.selection()
        self.alt.setVisible(v["speech"] == "tinyasr")
        self.pick.setVisible(v["vision"] == "custom")
        if self.custom:
            self.pick.setText(Path(self.custom[0]).name[:44])
        names = [v["speech"], v["fallback"], v["vision"]]
        if v["vision"]:
            names.append(v["runtime"])
        valid = models.fits(self.hw, names) and (v["vision"] != "custom" or bool(self.custom))
        self.go.setEnabled(valid)
        size = models.required(names) / 1048576
        self.status.setText(
            (tr('حجم دریافت مدل و موتور بینایی    ') + f'{size:.0f}' + tr(' MiB\nکتابخانه\u200cهای گفتار جداگانه نصب می\u200cشوند. پردازش روی همین دستگاه است.'))
            if valid
            else tr('فضای آزاد یا فایل\u200cهای مدل انتخابی را بررسی کن.')
        )

    def start_install(self):
        if self.worker and self.worker.isRunning():
            return
        selection = self.selection()
        if selection["vision"] == "custom" and not selection.get("custom"):
            self.details()
            return
        self.status.setText(tr('بررسی فایل\u200cها و آماده\u200cسازی…'))
        for w in (
            self.go,
            self.vision,
            self.asr,
            self.speed,
            self.alt,
            self.keys,
            self.pick,
            self.control,
            self.follow,
            self.find_btn,
        ):
            w.setEnabled(False)
        self.cancel_button.setText(tr('توقف نصب'))
        self.worker = Worker(self, lambda cancel, send: install(selection, cancel, send))
        self.worker.progress.connect(self.status.setText)
        self.worker.success.connect(self.success)
        self.worker.failure.connect(self.status.setText)
        self.worker.finished.connect(self.finished_install)
        self.worker.start()

    def success(self, settings):
        if self.worker.cancel.is_set():
            return
        try:
            save_settings(settings)
            if models.language_picker():
                loc.set_tiny((loc.tiny_code() or "fa") if settings["speech"]=="tinyasr" else "")
        except OSError:
            self.status.setText(tr('تنظیمات روی دیسک ذخیره نشد'))
            return
        self.acceptedSettings.emit(settings)
        self.accept()

    def finished_install(self):
        for w in (
            self.go,
            self.vision,
            self.asr,
            self.speed,
            self.alt,
            self.keys,
            self.pick,
            self.control,
            self.follow,
            self.find_btn,
        ):
            w.setEnabled(True)
        self.cancel_button.setText(tr('بستن'))
        if self.worker.cancel.is_set():
            self.status.setText(tr('نصب متوقف شد'))

    def reject(self):
        if self.worker and self.worker.isRunning():
            self.worker.cancel.set()
            self.status.setText(tr('در حال توقف…'))
            return
        super().reject()
