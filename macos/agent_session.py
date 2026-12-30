"""Identify a matching per-user Nabu agent and disconnect only that session."""
import argparse
import ctypes
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import stat
import subprocess
import sys
import time

HOME = Path.home()
ROOT = HOME / "Library/Application Support/NabuCommander"
LABELS = ("com.nabuxai.desktop-commander", "com.nabuxai.nabucommander.central-agent")
BASES = ("nabu-commander", "nabu-darwin-arm64", "nabu-darwin-amd64",
         "nabu-commander-darwin-arm64", "nabu-commander-darwin-amd64")
PS = ("/opt/homebrew/bin/pwsh", "/usr/local/bin/pwsh", "/usr/local/microsoft/powershell/7/pwsh")
ENV = dict(os.environ, **{"LC_ALL": "C", "PATH": "/usr/bin:/bin:/usr/sbin:/sbin"})


def call(*args):
    return subprocess.run(args, capture_output=True, text=True, errors="replace", env=ENV, timeout=5)


def enrollment(path):
    if path.name not in ("agent.json", "agent-central.json") or path.resolve() != path:
        return None
    if path.parent != ROOT and not (path.parent.parent == ROOT / "profiles" and
                                   re.fullmatch(r"[0-9a-f-]{36}", path.parent.name)):
        return None
    try:
        st = path.lstat()
        if not stat.S_ISREG(st.st_mode) or st.st_uid != os.getuid() or st.st_size > 131072:
            return None
        data = json.loads(path.read_text(encoding="utf-8-sig"))
        if (isinstance(data, dict) and data.get("server") == "https://link.nabuxai.com"
                and re.fullmatch("[0-9a-f]{24}", str(data.get("device_id", "")))):
            return data["device_id"]
    except (OSError, ValueError):
        pass
    return None


def executable(pid):
    buf = ctypes.create_string_buffer(4096)
    lib = ctypes.CDLL("/usr/lib/libproc.dylib")
    return os.fsdecode(buf.value) if lib.proc_pidpath(pid, buf, len(buf)) > 0 else ""


def service(label):
    key = "gui/{}/{}".format(os.getuid(), label)
    proc = call("/bin/launchctl", "print", key)
    if proc.returncode:
        return None
    found = re.search(r"(?m)^\s*pid = (\d+)\s*$", proc.stdout)
    return int(found.group(1)) if found else None


def login_services_unloaded():
    for label in LABELS:
        result = call("/bin/launchctl", "print", "gui/{}/{}".format(os.getuid(), label))
        if result.returncode == 0 or "Could not find service" not in result.stderr:
            return False
    return True


def classify(exe, args, profile):
    name = Path(exe).name
    if name not in BASES or not args.startswith(exe + " "):
        return None
    tail = args[len(exe)+1:]
    account = "default" if profile.parent == ROOT else profile.parent.name
    expected = ("agent --config " + str(profile),)
    if profile.name == "agent-central.json":
        expected += ("connect --profile " + account,)
        if account == "default":
            expected += ("connect",)
    for prefix in expected:
        options = tail[len(prefix):]
        if prefix.startswith("connect") and options.startswith(" --chrome"):
            options = options[len(" --chrome"):]
        if not tail.startswith(prefix):
            continue
        if options == " --panel" and prefix.startswith("agent"):
            return "Pilot"
        if options.startswith(" --checks-stdin"):
            options = options[len(" --checks-stdin"):]
        if options.startswith(" --studio-stdin"):
            options = options[len(" --studio-stdin"):]
        if options.startswith(" --folder-stdin"):
            options = options[len(" --folder-stdin"):]
        if not options or re.fullmatch(r" --ssh-host [a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}(?: --ssh-deploy)?", options):
            return "Commander"
    return None


def inventory(profile):
    device = enrollment(profile)
    if not device:
        return []
    services = {pid: lab for lab in LABELS if (pid := service(lab))}
    pids = set(services)
    # Some macOS versions shorten the kernel name. Always verify the full
    # executable with proc_pidpath before reading its arguments.
    for name in sorted({s[:n] for s in BASES for n in (15, 16, len(s))}):
        pids.update(int(n) for n in call("/usr/bin/pgrep", "-U", str(os.getuid()), "-x", name).stdout.split()
                    if n.isdigit())
    records = []
    for pid in sorted(pids):
        if pid <= 1:
            continue
        exe = executable(pid)
        if Path(exe).name not in BASES:
            continue
        owner = call("/bin/ps", "-p", str(pid), "-o", "uid=").stdout.strip()
        started = call("/bin/ps", "-p", str(pid), "-o", "lstart=").stdout.strip()
        if owner != str(os.getuid()) or not started:
            continue
        args = call("/bin/ps", "-ww", "-p", str(pid), "-o", "command=").stdout.strip()
        kind = classify(exe, args, profile)
        if not kind:
            continue
        label = services.get(pid, "foreground")
        source = ("Login agent " + label) if label != "foreground" else kind + " session"
        fp = hashlib.sha256(json.dumps([pid, started, exe, args, label, device]).encode()).hexdigest()
        records.append(dict(pid=pid, source=source, path=exe, label=label, key=fp, started=started))
    return records


def disconnect(profile, key):
    current = inventory(profile)
    if len(current) != 1 or current[0]["key"] != key:
        raise RuntimeError("Session changed. Check its source again.")
    item = current[0]
    pid, label = item["pid"], item["label"]
    pwsh = next((s for s in PS if os.access(s, os.X_OK)), None)
    if pwsh:
        script = Path(__file__).with_name("Disconnect-Nabu.ps1")
        proc = call(pwsh, "-NoLogo", "-NoProfile", "-NonInteractive", "-File", str(script),
                    "-TargetPid", str(pid), "-JobLabel", label, "-StartedAt", item["started"])
        if proc.returncode:
            raise RuntimeError("PowerShell could not verify or disconnect this session.")
    elif label == "foreground":
        os.kill(pid, signal.SIGINT)
    else:
        if service(label) != pid:
            raise RuntimeError("Login agent changed. Refresh first.")
        if call("/bin/launchctl", "bootout", "gui/{}/{}".format(os.getuid(), label)).returncode:
            raise RuntimeError("macOS did not disconnect this login agent.")
    for _ in range(24):
        if not call("/bin/ps", "-p", str(pid), "-o", "pid=").stdout.strip() and (
                label == "foreground" or service(label) is None):
            return "PowerShell" if pwsh else "macOS"
        time.sleep(0.25)
    raise RuntimeError("Agent exit has not been confirmed. Check again.")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("profile", type=Path)
    parser.add_argument("--stop")
    args = parser.parse_args()
    if sys.platform != "darwin" or os.getuid() == 0:
        raise RuntimeError("Run as the signed-in Mac user.")
    if args.stop:
        print(json.dumps({"stopped": disconnect(args.profile, args.stop)}))
    else:
        agents = inventory(args.profile)
        unloaded = bool(enrollment(args.profile)) and not agents and login_services_unloaded()
        print(json.dumps({"agents": agents, "unloaded": unloaded}))


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, subprocess.TimeoutExpired):
        print("Unable to verify this local session. Check the connection again.", file=sys.stderr)
        sys.exit(1)
