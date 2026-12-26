"""Review, grant or remove access to the installed Pilot on this Windows PC."""

import sys
from pathlib import Path
from PySide6.QtWidgets import QApplication, QMessageBox, QInputDialog
from PySide6.QtCore import Qt
import desktop_locale as loc
import pilot_access as access
from install_panel import destination, verify
from cloud_panel import status

TITLE = "Nabu Commander Cloud"


def tr(en, fa):
    return fa if loc.LANG == "fa" else en


def ask(text):
    box = QMessageBox(
        QMessageBox.Question, TITLE, text, QMessageBox.Yes | QMessageBox.No
    )
    box.setTextFormat(Qt.PlainText)
    box.setDefaultButton(QMessageBox.No)
    box.button(QMessageBox.Yes).setText(tr("Yes", "بله"))
    box.button(QMessageBox.No).setText(tr("No", "خیر"))
    loc.style(box)
    return box.exec() == QMessageBox.Yes


def inform(text):
    box = QMessageBox(QMessageBox.Information, TITLE, text)
    box.setTextFormat(Qt.PlainText)
    loc.style(box)
    box.exec()


def manage(setup=False, drawing=False):
    if sys.platform != "win32":
        return
    base = destination()
    if (
        Path(__file__).resolve().parent != base
        or "NabuPilot.exe" not in verify(base)["files"]
    ):
        raise ValueError("Use the installed copy")
    launcher = base / "NabuPilot.exe"
    choices = {}
    for p in access.profiles():
        try:
            raw, cfg = (
                access.read_config(p) if drawing else access.snapshot(p, launcher)
            )
        except (ValueError, OSError):
            continue
        device = cfg["device_id"]
        label = f"{device[-6:]}   ·   {p}"
        choices[label] = (
            p,
            raw,
            device,
            cfg.get("allow_screen_draw") is True
            if drawing
            else cfg.get("desktop_apps", {}).get(access.ALIAS) == str(launcher),
        )
    if not choices:
        inform(
            tr(
                "No compatible local Nabu profile was found. No permissions changed. Open Pilot → Connection to check pairing. If another program already uses this name, keep its entry and review it locally.",
                "پروفایل سازگار پیدا نشد یا نام برنامه قبلاً استفاده شده است. مجوزی تغییر نکرد. اتصال دستگاه را از بخش «اتصال به نابو» بررسی کن.",
            )
        )
        return
    label = next(iter(choices))
    if len(choices) > 1:
        label, ok = QInputDialog.getItem(
            None,
            TITLE,
            tr(
                "Choose your linked Windows profile", "پروفایل ویندوز متصل را انتخاب کن"
            ),
            list(choices),
            0,
            False,
        )
        if not ok:
            return
    path, raw, device, granted = choices[label]
    if drawing:
        if not granted:
            state, checked = status(path)
            if checked != device or state not in ("online", "offline"):
                raise ValueError("Unverified profile")
        question = (
            tr(
                "Disable the linked account’s drawing permission?",
                "مجوز رسم حساب متصل غیرفعال شود؟",
            )
            if granted
            else tr(
                "Allow temporary marks from your linked account only while MCP drawing is on? Your Commander agent and cloud service must also support draw. This does not enable clicks or audio.",
                "وقتی رسم با MCP روشن است، به حساب متصل اجازهٔ رسم موقت بدهم؟ عامل و سرویس ابری باید از draw پشتیبانی کنند. دسترسی به کلیک یا میکروفون اضافه نمی‌شود.",
            )
        )
        if ask(
            question
            + "\n\n"
            + tr("Device ending in ", "پایان شناسهٔ دستگاه ")
            + device[-6:]
        ):
            access.update_drawing(path, raw, not granted)
            restart(path)
        return
    if granted and setup:
        inform(
            tr(
                "Nabu Pilot is already on this profile’s allowed app list. Restart the existing Commander agent if the app is missing online.",
                "نام نابو پایلوت در فهرست مجاز هست. اگر آنلاین دیده نمی‌شود، عامل قبلی را دوباره باز کن.",
            )
        )
        return
    if granted:
        question = tr(
            "Remove permission to open Nabu Pilot on this PC? Other app permissions stay unchanged.",
            "اجازهٔ باز کردن نابو پایلوت روی این رایانه برداشته شود؟ بقیهٔ مجوزها حفظ می‌شوند.",
        )
    else:
        state, checked = status(path)
        if checked != device or state not in ("online", "offline"):
            raise ValueError("Verify enrollment first")
        question = tr(
            "Allow the linked Nabu account to open Nabu Pilot on this PC? The app will show its indicator. A local click is needed to listen. This adds no terminal, file or microphone permission.",
            "حساب متصل نابو اجازه داشته باشد نابو پایلوت را روی این رایانه باز کند؟ برای شنیدن باید روی نشان کلیک کنی. دسترسی ترمینال، فایل یا میکروفون اضافه نمی‌شود.",
        )
    if not ask(
        question + "\n\n" + tr("Device ending in ", "پایان شناسهٔ دستگاه ") + device[-6:]
    ):
        return
    access.update(path, raw, launcher, not granted)
    restart(path)


def restart(path):
    import os

    standard = path == Path(os.environ["LOCALAPPDATA"]) / "NabuCommander/agent.json"
    if standard and ask(
        tr(
            "Saved. Restart the standard Nabu Commander task for this Windows user now? This briefly interrupts the connection.",
            "ذخیره شد. وظیفهٔ استاندارد نابو کامندر این کاربر را دوباره اجرا کنم؟ اتصال برای چند لحظه قطع می‌شود.",
        )
    ):
        if access.restart_standard_agent(path):
            inform(
                tr(
                    "The task is running. Allow up to 15 seconds for the next status update. Check device permissions in Nabu Commander Cloud.",
                    "وظیفه در حال اجراست. تا ۱۵ ثانیه بعد مجوزها را در نابو کامندر کلاد بررسی کن.",
                )
            )
            return
    inform(
        tr(
            "Saved. Close and reopen your existing Nabu Desktop Commander agent once to reload its permissions. A running agent keeps its previous permissions until restarted.",
            "ذخیره شد. برای اعمال تغییر، برنامهٔ قبلی Nabu Desktop Commander را یک‌بار ببند و دوباره باز کن. تا آن زمان دسترسی‌های قبلی برقرارند.",
        )
    )


def chrome_setup(installation=False):
    from chrome_link import register
    if installation:
        if not ask(tr("Enable the local Nabu Chrome bridge for this Windows user? Load the Chrome folder from the extracted package in Chrome. Choose one tab or all web tabs in the extension.","اتصال محلی کروم برای این کاربر ویندوز فعال شود؟ پوشهٔ Chrome را از بستهٔ استخراج‌شده در کروم بارگذاری کن. یک تب یا همهٔ تب‌های وب را در افزونه انتخاب کن.")):return
        enable=True
    else:
        choices=[tr("Enable","فعال‌سازی"),tr("Remove registration","حذف اتصال")]
        choice,ok=QInputDialog.getItem(None,"Nabu Chrome",tr("Local Chrome bridge","اتصال محلی کروم"),choices,0,False)
        if not ok:return
        enable=choice==choices[0]
    try:
        register(enable)
        if not installation:inform(tr("Enabled. Connect one or all tabs from the Nabu icon.","فعال شد. از آیکون نابو یک یا همهٔ تب‌ها را وصل کن.") if enable else tr("Removed. Disconnect any existing tab from the extension.","حذف شد. اتصال تب فعلی را از افزونه قطع کن."))
    except (OSError,ValueError,KeyError):
        inform(tr("Chrome bridge setup failed. Reinstall Pilot and retry from the menu.","اتصال کروم برقرار نشد. برنامه را دوباره نصب کن و از منو تلاش کن."))

def review(setup=False, drawing=False):
    try:
        manage(setup, drawing)
    except Exception:
        inform(
            tr(
                "Could not verify the installed app, linked profile or saved settings. Check the connection and reopen Cloud launch settings. No new access has been confirmed.",
                "برنامه، اتصال حساب یا تنظیمات محلی تأیید نشد. اتصال را بررسی کن و تنظیمات اجرای ابری را دوباره باز کن. مجوز جدیدی تأیید نشده است.",
            )
        )


if __name__ == "__main__":
    app = QApplication(sys.argv)
    loc.setup(app)
    from PySide6.QtCore import QLockFile
    import models

    models.CACHE.mkdir(mode=0o700, parents=True, exist_ok=True)
    lock = QLockFile(str(models.CACHE / "panel.lock"))
    lock.setStaleLockTime(0)
    while not lock.tryLock(250):
        if not ask(
            tr(
                "Another Pilot instance is running. Quit it from the system tray, then choose Yes to start the new version. Choose No to finish without starting it.",
                "نسخهٔ قبلی هنوز باز است. از سینی ویندوز Quit را بزن و برای اجرای نسخهٔ تازه بله را انتخاب کن. خیر نصب را بدون اجرا تمام می‌کند.",
            )
        ):
            sys.exit(11)
    lock.unlock()
    if models.bundled_tiny():
        from tiny_languages import LABELS
        codes=["en","fa","ar","ar-Gulf",""]
        current=loc.tiny_code() or ("fa" if loc.persian_voice() or loc.LANG=="fa" else "en")
        if current not in codes:codes.append(current)
        options=[LABELS[c]+" · TinyASR" if c else "Follow UI language" for c in codes]
        voice, ok = QInputDialog.getItem(
            None,
            "Nabu Pilot",
            "Speech language  /  زبان گفتار",
            options,
            codes.index(current),
            False,
        )
        if ok:
            loc.set_tiny(codes[options.index(voice)])
        chrome_setup(True)
    review(setup=True)
    if ask(
        tr(
            "Listen locally until stopped, hidden or locked? Others nearby can trigger commands. Wait for the short ready sound before speaking.",
            "تا توقف، مخفی شدن یا قفل ویندوز گوش بدهم؟ صدای افراد نزدیک هم می‌تواند فرمان بدهد. بعد از صدای کوتاه صحبت کن.",
        )
    ):
        sys.exit(10)
