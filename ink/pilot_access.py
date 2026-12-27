"""Local Windows opt-in for one named app. Never send enrollment data to the UI."""

import ctypes
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tempfile

ALIAS = "Nabu Pilot"
ORIGIN = "https://link.nabuxai.com"
LIMIT = 128 * 1024


def _unique(pairs):
    result = {}
    seen = set()
    for name, value in pairs:
        key = name.casefold()
        if key in seen:
            raise ValueError("Ambiguous keys in profile")
        seen.add(key)
        result[name] = value
    return result


def _plain(path):
    info = path.lstat()
    return (
        stat.S_ISREG(info.st_mode)
        and info.st_nlink == 1
        and not getattr(info, "st_file_attributes", 0)
        & stat.FILE_ATTRIBUTE_REPARSE_POINT
        and path.resolve(strict=True) == path.absolute()
    )


def read_config(path):
    if (
        not path.is_absolute()
        or str(path).startswith("\\\\")
        or not _plain(path)
        or path.stat().st_size > LIMIT
    ):
        raise ValueError("Not a local profile")
    raw = path.read_bytes()
    cfg = json.loads(raw.decode("utf-8-sig"), object_pairs_hook=_unique)
    if (
        not isinstance(cfg, dict)
        or cfg.get("server") != ORIGIN
        or not isinstance(cfg.get("token"), str)
        or len(cfg["token"]) < 32
        or not isinstance(cfg.get("device_id"), str)
        or not re.fullmatch(r"[\w-]{1,96}", cfg["device_id"])
        or cfg.get("allow_desktop_navigation") is not True
        or not isinstance(cfg.get("desktop_apps", {}), dict)
        or any(k.casefold() == "desktop_apps" and k != "desktop_apps" for k in cfg)
    ):
        raise ValueError("Not an enrolled navigation profile")
    return raw, cfg


def snapshot(path, launcher):
    raw, cfg = read_config(path)
    apps = cfg.get("desktop_apps", {})
    if any(k.casefold() == ALIAS.casefold() and k != ALIAS for k in apps):
        raise ValueError("Conflicting app name")
    old = apps.get(ALIAS)
    if ALIAS in apps and old != str(launcher):
        if (
            not isinstance(old, str)
            or Path(old).name != "NabuPilot.exe"
            or Path(old).parent.parent != launcher.parent.parent
            or not re.fullmatch(r"\d+\.\d+\.\d+(?:-beta\.\d+)?", Path(old).parent.name)
        ):
            raise ValueError("Another application already owns this name")
    return raw, cfg


def replace_checked(path, before, after):
    if len(after) > LIMIT:
        raise ValueError("Profile too large")
    with tempfile.NamedTemporaryFile(
        dir=path.parent, delete=False, prefix=".pilot-", suffix=".tmp"
    ) as tmp:
        temp = Path(tmp.name)
        try:
            tmp.write(after)
            tmp.flush()
            os.fsync(tmp.fileno())
        except Exception:
            tmp.close()
            temp.unlink(missing_ok=True)
            raise
    try:
        if not _plain(path) or path.read_bytes() != before:
            raise ValueError("Settings changed. Reopen the dialog.")
        if os.name == "nt":
            from ctypes import wintypes

            # Preserve the enrolled profile's Windows access control list.
            swap = ctypes.WinDLL("kernel32", use_last_error=True).ReplaceFileW
            swap.argtypes = [
                wintypes.LPCWSTR,
                wintypes.LPCWSTR,
                wintypes.LPCWSTR,
                wintypes.DWORD,
                ctypes.c_void_p,
                ctypes.c_void_p,
            ]
            swap.restype = wintypes.BOOL
            if not swap(str(path), str(temp), None, 0, None, None):
                raise ctypes.WinError(ctypes.get_last_error())
        else:
            os.replace(temp, path)
    finally:
        temp.unlink(missing_ok=True)


def update(path, expected, launcher, enable):
    if (
        launcher.name != "NabuPilot.exe"
        or not launcher.is_absolute()
        or str(launcher).startswith("\\\\")
    ):
        raise ValueError("Unexpected Pilot path")
    before, cfg = snapshot(path, launcher)
    if before != expected:
        raise ValueError("The selected profile changed")
    if enable:
        if not _plain(launcher):
            raise ValueError("Incomplete installation")
        cfg.setdefault("desktop_apps", {})[ALIAS] = str(launcher)
    else:
        if cfg.get("desktop_apps", {}).get(ALIAS) != str(launcher):
            raise ValueError("This version does not own the grant")
        del cfg["desktop_apps"][ALIAS]
        if not cfg["desktop_apps"]:
            del cfg["desktop_apps"]
    after = (
        json.dumps(cfg, indent=2, ensure_ascii=False, allow_nan=False) + "\n"
    ).encode("utf8")
    replace_checked(path, before, after)
    if read_config(path)[0] != after:
        raise ValueError("Settings changed while verifying the update")


def update_drawing(path, expected, enable):
    update_permission(path, expected, "allow_screen_draw", enable)


def update_permission(path, expected, key, enable):
    if key not in {"allow_desktop_control", "allow_screen_draw"}:
        raise ValueError("Unrecognized local permission")
    before, cfg = read_config(path)
    if before != expected or type(enable) is not bool:
        raise ValueError("Profile changed")
    if (
        any(k.casefold() == key and k != key for k in cfg)
        or type(cfg.get(key, False)) is not bool
    ):
        raise ValueError("Ambiguous permission")
    cfg[key] = enable
    after = (
        json.dumps(cfg, indent=2, ensure_ascii=False, allow_nan=False) + "\n"
    ).encode("utf8")
    replace_checked(path, before, after)
    if read_config(path)[0] != after:
        raise ValueError("Could not verify local permission")


def profiles():
    roots = [
        Path(os.environ[k]) / "NabuCommander"
        for k in ("APPDATA", "LOCALAPPDATA")
        if os.environ.get(k)
    ]
    paths = []
    for base in roots:
        paths.extend((base / "agent-central.json", base / "agent.json"))
        extras = base / "profiles"
        if extras.is_dir() and extras.resolve() == extras.absolute():
            paths.extend(
                p / "agent-central.json"
                for p in extras.iterdir()
                if re.fullmatch(r"[a-f0-9-]{36}", p.name)
            )
    return list(dict.fromkeys(paths))


def restart_standard_agent(path):
    """Only restart the exact running per-user task from install-windows.ps1."""
    base = Path(os.environ["LOCALAPPDATA"]) / "NabuCommander"
    if (
        path != base / "agent.json"
        or not (base / "nabu-commander.exe").is_file()
        or not _plain(base / "nabu-commander.exe")
    ):
        return False
    script = r"""
    $ErrorActionPreference='Stop'
    $task=Get-ScheduledTask -TaskPath '\' -TaskName 'Nabu Desktop Commander (User)' -ErrorAction Stop
    $identity=[System.Security.Principal.WindowsIdentity]::GetCurrent()
    $root=Join-Path $env:LOCALAPPDATA 'NabuCommander'
    $expected=Join-Path $root 'nabu-commander.exe'
    $argsExpected='agent --config "'+(Join-Path $root 'agent.json')+'"'
    if ($task.State -ne 'Running' -or $task.Actions.Count -ne 1 -or
        $task.Actions[0].Execute -ne $expected -or $task.Actions[0].Arguments -ne $argsExpected -or
        $task.Principal.RunLevel -ne 'Limited' -or $task.Principal.LogonType -ne 'Interactive' -or
        ($task.Principal.UserId -ne $identity.Name -and $task.Principal.UserId -ne $identity.User.Value)) {exit 2}
    Stop-ScheduledTask -InputObject $task
    Start-ScheduledTask -InputObject $task
    Start-Sleep -Seconds 2
    if ((Get-ScheduledTask -TaskPath '\' -TaskName $task.TaskName).State -ne 'Running') {exit 3}
    """
    shell = (
        Path(os.environ["SystemRoot"])
        / "System32/WindowsPowerShell/v1.0/powershell.exe"
    )
    try:
        result = subprocess.run(
            [str(shell), "-NoProfile", "-NonInteractive", "-Command", script],
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            creationflags=subprocess.CREATE_NO_WINDOW,
            timeout=25,
        )
        return result.returncode == 0
    except (OSError, subprocess.TimeoutExpired):
        return False
