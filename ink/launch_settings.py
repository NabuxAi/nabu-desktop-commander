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


def manage(setup=False):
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
            raw, cfg = access.snapshot(p, launcher)
        except (ValueError, OSError):
            continue
        device = cfg["device_id"]
        label = f"{device[-6:]}   ·   {p}"
        choices[label] = (
            p,
            raw,
            device,
            cfg.get("desktop_apps", {}).get(access.ALIAS) == str(launcher),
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
                    "The task is running. Allow up to 15 seconds for the next status update. Verify the app list in Nabu Commander Cloud.",
                    "وظیفه در حال اجراست. تا ۱۵ ثانیه بعد فهرست برنامه‌ها را در نابو کامندر کلاد بررسی کن.",
                )
            )
            return
    inform(
        tr(
            "Saved. Close and reopen your existing Nabu Desktop Commander agent once to reload its app list. A running agent keeps its previous permissions until restarted.",
            "ذخیره شد. برای اعمال تغییر، برنامهٔ قبلی Nabu Desktop Commander را یک‌بار ببند و دوباره باز کن. تا آن زمان دسترسی‌های قبلی برقرارند.",
        )
    )


def review(setup=False):
    try:
        manage(setup)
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
    review(setup=True)
    if ask(
        tr(
            "Start listening locally now for up to 60 seconds? Wait for the short ready sound before speaking.",
            "الان برای حداکثر ۶۰ ثانیه گوش بدهم؟ بعد از صدای کوتاه صحبت کن.",
        )
    ):
        sys.exit(10)
