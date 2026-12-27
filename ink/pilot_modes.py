"""Local, visible desktop session controls. No background service or network input."""

import ctypes
import os
from pathlib import Path
import re
import shutil
import sys

from commands import normalize

WAKE = re.compile(r"^\s*(?:نابو|نابوکس|nabu|naboo)(?=$|[\s,،.!:؟])[\s,،.!:؟]*", re.I)


def wake_command(text):
    if normalize(text) in {
        "بس کن",
        "توقف",
        "گوش نده",
        "میکروفون خاموش",
        "stop",
        "stop listening",
        "توقف عن الاستماع",
        "اوقف الاستماع",
        "microphone off",
    }:
        return "stop"
    match = WAKE.match(text)
    return text[match.end() :].strip() if match else ""


def interactive():
    if sys.platform != "win32":
        return True
    try:
        api = ctypes.windll.user32
        api.OpenInputDesktop.restype = ctypes.c_void_p
        handle = api.OpenInputDesktop(0, False, 1)
        if not handle:
            return False
        try:
            name = ctypes.create_unicode_buffer(128)
            size = ctypes.c_ulong()
            ok = api.GetUserObjectInformationW(
                ctypes.c_void_p(handle),
                2,
                name,
                ctypes.sizeof(name),
                ctypes.byref(size),
            )
            return bool(ok and name.value.casefold() == "default")
        finally:
            api.CloseDesktop(ctypes.c_void_p(handle))
    except (OSError, AttributeError):
        return False


def foreground():
    if sys.platform != "win32":
        return 1
    api = ctypes.windll.user32
    api.GetForegroundWindow.restype = ctypes.c_void_p
    return api.GetForegroundWindow()


def window_title():
    if sys.platform != "win32":
        return ""
    buf = ctypes.create_unicode_buffer(512)
    ctypes.windll.user32.GetWindowTextW(ctypes.c_void_p(foreground()), buf, len(buf))
    return buf.value


# Additional local review if a task or proposed action appears consequential.
REVIEW = re.compile(
    r"\b(?:pay|payment|transfer|purchase|buy|checkout|delete|remove|send|publish|submit|format|password|passcode|otp|credential|sign in|install|uninstall|terminal|powershell|cmd|registry|administrator|security|grant|allow|permission|confirm)\b|پرداخت|خرید|انتقال|حذف|پاک کن|بفرست|ارسال|ثبت نهایی|انتشار|منتشر|رمز|گذرواژه|ورود|نصب|دسترسی|مجوز|تایید|تأیید|ترمینال|管理员|دفع|شراء|حذف|إرسال",
    re.I,
)


def can_automate(action, full, task, info):
    kind = action.get("action")
    if kind in {"move", "scroll"}:
        return True
    if not full or kind not in {"click", "type", "key", "drag"}:
        return False
    if kind == "key" and tuple(action.get("keys", ())) not in {
        ("tab",),
        ("shift", "tab"),
        ("esc",),
        ("escape",),
        ("up",),
        ("down",),
        ("left",),
        ("right",),
        ("pageup",),
        ("pagedown",),
        ("home",),
        ("end",),
        ("ctrl", "f"),
        ("cmd", "f"),
        ("ctrl", "l"),
        ("cmd", "l"),
    }:
        return False
    return (
        REVIEW.search(" ".join([task, info, action.get("text", ""), window_title()]))
        is None
    )


def shortcuts():
    from install_panel import NAME, destination

    if sys.platform != "win32" or destination() != Path(__file__).resolve().parent:
        raise OSError("Use the installed Windows app")
    programs = Path(os.environ["APPDATA"]) / "Microsoft/Windows/Start Menu/Programs"
    return programs / (NAME + ".lnk"), programs / "Startup" / (NAME + ".lnk")


def autostart():
    try:
        src, dst = shortcuts()
        return (
            not dst.is_symlink()
            and dst.is_file()
            and dst.read_bytes() == src.read_bytes()
        )
    except (OSError, KeyError):
        return False


def set_autostart(on):
    # Only manage an exact copy of this version's visible Start-menu link.
    from install_panel import windows_link, destination

    src, dst = shortcuts()
    if src.is_symlink() or dst.is_symlink() or not src.is_file():
        raise OSError("Missing or redirected Pilot link")
    windows_link(destination())
    if on and not autostart():
        dst.parent.mkdir(exist_ok=True)
        with src.open("rb") as source, dst.open("xb") as target:
            shutil.copyfileobj(source, target)
    elif not on and autostart():
        dst.unlink()
    if on != autostart():
        raise OSError("Could not change startup")
