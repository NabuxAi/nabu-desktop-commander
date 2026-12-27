"""Desktop language preferences. Other clients retain their existing defaults."""

import sys
import json
import re
from pathlib import Path

from PySide6.QtCore import Qt, QSettings
from PySide6.QtGui import QFontDatabase, QFont
from PySide6.QtWidgets import QAbstractButton, QLabel, QLineEdit, QComboBox, QMenu

BASE = Path(__file__).resolve().parent
DESKTOP = sys.platform in ("win32", "darwin")
_data = json.loads((BASE / "languages.json").read_text("utf8"))
LABELS = _data["labels"]
EN = _data["english"]
KEYS = {v: k for k, v in LABELS["en"].items()}
KEYS["Start listening"] = "start"
KEYS["Stop and hide"] = "hide"
KEYS["Control"] = "control"
KEYS["Speak"] = "voice"
KEYS["Quit"] = "quit"
KEYS["Close"] = "hide"
LANG = "fa"
_families = None
_font_id = None


def prefs():
    return QSettings("NabuxAi", "NabuPilot")


def label(key):
    return LABELS[LANG][key]


def rtl():
    return LANG in ("fa", "ar")


def tr(original, lang=None):
    code = lang or LANG
    if code == "fa":
        return original
    text = EN.get(original, original)
    if code == "en":
        return text
    key = KEYS.get(text)
    return LABELS[code][key] if key else text


def persian_voice():
    return DESKTOP and sys.platform=="win32" and prefs().value("tinyPersian",False,type=bool)


def tiny_code():
    if DESKTOP and sys.platform in ("win32","darwin"):
        from tiny_languages import LABELS as languages
        code=prefs().value("tinyLanguage","")
        if code in languages:return code
    return ""

def set_tiny(code):
    if code:
        from tiny_languages import LABELS as languages
        if code not in languages:raise ValueError("Unknown TinyASR language")
    settings=prefs()
    settings.setValue("tinyLanguage",code)
    settings.setValue("tinyPersian",code=="fa")
    settings.sync()

def speech_language():
    code=tiny_code()
    if code:return code.replace("_","-").split("-")[0]
    return "fa" if persian_voice() else LANG


def engine(preferred):
    if not DESKTOP:
        return preferred
    if tiny_code() or persian_voice():
        return "tinyasr"
    if preferred in ("tinyasr", "vosk") and LANG != "fa":
        return "whisper-tiny"
    return preferred


def setup(app, language=None):
    global LANG, _font_id, _families
    if not DESKTOP:
        return
    code = language if language is not None else prefs().value("pilotLanguage", "en")
    LANG = code if code in LABELS else "en"
    if _font_id is None:
        _font_id = QFontDatabase.addApplicationFont(str(BASE / "Vazirmatn.ttf"))
        _families = app.font().families()
    app.setLayoutDirection(Qt.RightToLeft if rtl() else Qt.LeftToRight)
    f = QFont(app.font())
    f.setFamilies((["Vazirmatn"] if rtl() and _font_id >= 0 else []) + _families)
    app.setFont(f)


def style(root):
    if not DESKTOP:
        return
    root.setLayoutDirection(Qt.RightToLeft if rtl() else Qt.LeftToRight)
    align = (
        (Qt.AlignRight if rtl() else Qt.AlignLeft) | Qt.AlignVCenter | Qt.AlignAbsolute
    )
    for widget in root.findChildren(QLabel):
        if widget.pixmap() and not widget.pixmap().isNull():
            continue
        if rtl() or widget.alignment() & (Qt.AlignLeft | Qt.AlignRight):
            widget.setAlignment(align)
        if rtl() and re.search(r"[\u0600-\u06ff]", widget.text()):
            font = widget.font()
            font.setFamilies(["Vazirmatn", *_families])
            widget.setFont(font)
    for obj in root.findChildren(QLineEdit):
        obj.setAlignment(align)
    for obj in root.findChildren(QAbstractButton):
        if obj.objectName() == "nav":
            obj.setLayoutDirection(root.layoutDirection())
            # QPushButton mirrors the stylesheet alignment with its layout.
            obj.setStyleSheet("QPushButton#nav {text-align:left;}")


def switch(code, ctl):
    if not DESKTOP or code not in LABELS or code == LANG:
        return
    before = LANG
    ctl.hud.stop()
    if sys.platform in ("win32","darwin"):
        import models
        set_tiny("fa" if code=="fa" and models.language_picker() else "")
    prefs().setValue("pilotLanguage", code)
    setup(ctl.app, code)
    if getattr(ctl.panel,'win_access',None):ctl.panel.win_access.refresh()
    # Only translate strings from the static resource catalog. Never edit a
    # user-entered command, a transcript, a path or an application allowlist.
    convert = {tr(k, before): tr(k, code) for k in EN}

    def swap(text):
        return (
            "  " + convert.get(text[2:], text[2:])
            if text.startswith("  ")
            else convert.get(text, text)
        )

    for root in (ctl.panel, ctl.bar, ctl.menu):
        for w in root.findChildren(QLabel) + root.findChildren(QAbstractButton):
            if w in (ctl.bar.session.info, ctl.bar.note):
                continue
            if w.text() and w.text() != swap(w.text()):
                w.setText(swap(w.text()))
            if w.toolTip():
                w.setToolTip(swap(w.toolTip()))
            if w.accessibleName():
                w.setAccessibleName(swap(w.accessibleName()))
            if isinstance(w, QLabel):
                f = w.font()
                f.setFamilies(ctl.app.font().families())
                w.setFont(f)
        for w in root.findChildren(QLineEdit):
            w.setPlaceholderText(swap(w.placeholderText()))
        for w in root.findChildren(QComboBox):
            for i in range(w.count()):
                w.setItemText(i, swap(w.itemText(i)))
        if isinstance(root, QMenu):
            for action in root.actions():
                action.setText(swap(action.text()))
        style(root)
    ctl.panel.voice_btn.setText("  " + tr("فرمان صوتی"))
    ctl.bar.mic.setText(tr("بگو"))
    ctl.panel.cloud.setLayoutDirection(ctl.app.layoutDirection())
    ctl.panel.refresh()
    ctl.panel.update()
    ctl.hud.sync()
