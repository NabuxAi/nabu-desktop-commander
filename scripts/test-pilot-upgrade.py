"""Exercise a real Pilot restart with a local release fixture. No publishing or device access."""

import argparse
import hashlib
import json
import os
import platform
import runpy
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from types import SimpleNamespace

TARGET = "0.7.0-beta.16"
BASE = "0.7.0-beta.15"


def child(args):
    # Only the isolated temp install is on the import path.
    root = Path.cwd()
    sys.path.insert(0, str(root))
    import desktop_locale as loc
    import pilot_updates as u
    from PySide6.QtCore import QSettings, QTimer
    from PySide6.QtWidgets import QApplication, QPlainTextEdit

    assert u.ROOT == root and u.VERSION == BASE
    # Keep all settings in the disposable profile, including on Windows and macOS.
    loc.prefs = lambda: QSettings(str(root.parent / "profile.ini"), QSettings.IniFormat)
    if args.simulate:
        assert sys.platform == "linux"
        loc.DESKTOP = True
        u.sys = SimpleNamespace(platform=args.simulate, path=sys.path)
        u.destination = lambda: root
    assert u.destination().resolve() == root
    patch = args.package.read_bytes()
    digest = hashlib.sha256(patch).hexdigest()
    asset = u.ASSET_ROOT + "pilot-v" + TARGET + "/" + u.filename(TARGET)
    requests = []

    def fixture(url, limit):
        requests.append(url)
        if url == u.INDEX:
            return json.dumps(
                [
                    {
                        "tag_name": "pilot-v" + TARGET,
                        "draft": False,
                        "immutable": True,
                        "assets": [
                            {
                                "name": u.filename(TARGET),
                                "size": len(patch),
                                "browser_download_url": asset,
                                "digest": "sha256:" + digest,
                                "state": "uploaded",
                            }
                        ],
                    }
                ]
            ).encode()
        assert url == asset and limit == len(patch)
        return patch

    u.fetch = fixture
    old_exec = QApplication.exec
    results = root.parent / "observed.json"

    def event_loop():
        ctl = next(
            w.ctl
            for w in QApplication.topLevelWidgets()
            if w.__class__.__name__ == "Panel"
        )
        assert ctl.updater and u.store and not ctl.bar.mic.isChecked()
        assert not ctl.bar.voice.isRunning()
        mode = args.phase
        if mode in ("stage", "restored"):
            assert (
                u.version() == BASE and ".zip" not in sys.modules["resident"].__file__
            )
        else:
            assert u.version() == TARGET and ".zip" in sys.modules["resident"].__file__
            assert hasattr(ctl, "update_report_text")
            assert ctl.update_report_label() in [
                a.text() for a in ctl.hud.make_menu().actions()
            ]
        if mode == "trial":
            assert json.loads(ctl.update_report_text())["status"] == "trial"
        if mode == "restored":
            assert u.store.state["restored"] and u.store.floor == u.number(TARGET)

        def inspect():
            try:
                report = {"phase": mode, "version": u.version()}
                if mode == "stage":
                    assert requests == [u.INDEX, asset]
                    assert u.store.state["pending"]["sha256"] == digest
                    assert not u.store.state.get("current")
                if mode in ("trial", "confirmed"):
                    details = json.loads(ctl.update_report_text())
                    assert (
                        details["status"] == "confirmed" and details["sha256"] == digest
                    )
                    assert details["base"] == BASE and details["running"] == TARGET
                    assert details["automatic_checks"] is True
                    assert details["last_check_result"] == "ok"
                    assert details["last_check_utc"].endswith("+00:00")
                    report["state"] = details["status"]
                    report["sha256"] = digest
                    if mode == "confirmed":
                        observed = []

                        def inspect_dialog():
                            dialog = QApplication.activeModalWidget()
                            if dialog:
                                observed.append(
                                    dialog.findChild(QPlainTextEdit).toPlainText()
                                )
                                dialog.close()

                        QTimer.singleShot(200, inspect_dialog)
                        ctl.update_report()
                        assert json.loads(observed[0]) == details
                        u.store.rollback()
                results.write_text(json.dumps(report), encoding="utf-8")
            finally:
                ctl.quit()

        # Leave the normal 15 s automatic check and 5 s health timer intact.
        delay = {"stage": 19000, "trial": 7000}.get(mode, 400)
        QTimer.singleShot(delay, inspect)
        return old_exec()

    QApplication.exec = staticmethod(event_loop)
    runpy.run_path(str(root / "nabu_ink.py"), run_name="__main__")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", type=Path)
    parser.add_argument("--package", type=Path, required=True)
    parser.add_argument("--simulate", choices=["darwin", "win32"])
    parser.add_argument("--phase", choices=["stage", "trial", "confirmed", "restored"])
    args = parser.parse_args()
    if args.phase:
        child(args)
        return
    if not args.base or not args.base.is_dir():
        parser.error(
            "Pass the beta 15 ink source folder or a verified, unpacked beta 15 bundle"
        )
    target = args.simulate or sys.platform
    if target not in ("darwin", "win32"):
        parser.error("Run on Windows or macOS. Use --simulate for a Linux model.")
    with tempfile.TemporaryDirectory() as tmp:
        home = Path(tmp).resolve()
        env = {
            **os.environ,
            "HOME": str(home),
            "USERPROFILE": str(home),
            "LOCALAPPDATA": str(home),
            "XDG_CONFIG_HOME": str(home),
            "QT_QPA_PLATFORM": "offscreen",
            "PYTHONDONTWRITEBYTECODE": "1",
        }
        for name in ("PYTHONPATH", "NABU_INK_AGENT_CONFIG"):
            env.pop(name, None)
        dest = (
            (home if target == "win32" else home / "Library/Application Support")
            / "NabuPilot"
            / BASE
        )
        source = args.base.resolve()
        if (source / "bundle.json").is_file():
            sys.path.insert(0, str(source))
            from install_panel import copy_bundle

            copy_bundle(source, dest)
        else:
            dest.mkdir(parents=True)
            for file in source.iterdir():
                if file.is_file() and file.suffix in {
                    ".py",
                    ".ttf",
                    ".json",
                    ".txt",
                    ".svg",
                }:
                    shutil.copy2(file, dest / file.name)
            (dest / "bundle.json").write_text(
                json.dumps({"version": BASE, "fixture": True})
            )
        print(
            "Runner",
            platform.system(),
            platform.machine(),
            "simulated platform",
            args.simulate,
            "release source: offline fixture",
            flush=True,
        )
        for mode in ("stage", "trial", "confirmed", "restored"):
            result = dest.parent / "observed.json"
            result.unlink(missing_ok=True)
            cmd = [
                sys.executable,
                str(Path(__file__).resolve()),
                "--package",
                str(args.package.resolve()),
                "--phase",
                mode,
            ]
            if args.simulate:
                cmd.extend(["--simulate", args.simulate])
            subprocess.run(cmd, cwd=dest, env=env, timeout=50, check=True)
            observation = json.loads(result.read_text("utf-8"))
            assert observation["phase"] == mode
            print(json.dumps(observation), flush=True)


if __name__ == "__main__":
    main()
