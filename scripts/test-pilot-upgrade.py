"""Run a real app restart against an isolated, offline Pilot release fixture."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
from types import SimpleNamespace


def instrument():
    """Imported only by a disposable copy of the desktop entry point."""
    import desktop_locale as loc
    import pilot_updates as u
    from PySide6.QtCore import QSettings, QTimer
    from PySide6.QtWidgets import QApplication

    home = Path(os.environ["NABU_TEST_HOME"])
    sim = os.environ["NABU_TEST_PLATFORM"]
    root = Path.cwd()
    assert u.ROOT == root and home in root.parents
    loc.prefs = lambda: QSettings(str(home / "test.ini"), QSettings.IniFormat)
    loc.DESKTOP = True
    u.sys = SimpleNamespace(platform=sim, path=sys.path, executable=sys.executable)
    u.destination = lambda: root
    payload = (home / "patch.zip").read_bytes()
    target = os.environ["NABU_TEST_VERSION"]
    name = u.filename(target)
    url = u.ASSET_ROOT + "pilot-v" + target + "/" + name
    requests = []

    def fetch(address, limit):
        requests.append(address)
        if address == u.INDEX:
            row = dict(
                tag_name="pilot-v" + target,
                draft=False,
                immutable=True,
                assets=[
                    dict(
                        name=name,
                        size=len(payload),
                        digest="sha256:" + u.digest(payload),
                        browser_download_url=url,
                        state="uploaded",
                    )
                ],
            )
            return json.dumps([row]).encode()
        assert address == url and limit == len(payload)
        return payload

    u.fetch = fetch
    original = QApplication.exec

    def event_loop():
        ctl = next(
            w.ctl
            for w in QApplication.topLevelWidgets()
            if w.__class__.__name__ == "Panel"
        )
        assert (
            ctl.updater
            and not ctl.bar.mic.isChecked()
            and not ctl.bar.voice.isRunning()
        )
        assert not QApplication.activeModalWidget()
        state = u.store.state
        if "--after-update" in sys.argv:
            assert ".zip" in sys.modules["resident"].__file__
            assert u.version() == target and state["trial"]["version"] == target

            def confirm():
                try:
                    assert u.store.state["current"]["sha256"] == u.digest(payload)
                    assert not u.store.state["trial"]
                    report = json.loads(ctl.update_report_text())
                    assert report["base"] == u.VERSION and report["running"] == target
                    assert report["status"] == "confirmed" and report["last_check_utc"]
                    assert not ctl.bar.mic.isChecked() and not ctl.bar.voice.isRunning()
                    u.store.rollback()
                    (home / "confirmed").write_text(str(os.getpid()))
                finally:
                    ctl.quit()

            QTimer.singleShot(6100, confirm)
        elif "--restore-test" in sys.argv:
            assert (
                u.version() == u.VERSION
                and state["restored"]
                and u.store.floor == u.number(target)
            )
            (home / "restored").touch()
            QTimer.singleShot(100, ctl.quit)
        else:
            assert u.version() == u.VERSION
            (home / "original").write_text(str(os.getpid()))

            # Keep the actual scheduling, background worker and restart path intact.
            def record():
                if u.store.restart and requests == [u.INDEX, url]:
                    (home / "scheduled").touch()

            ctl.app.aboutToQuit.connect(record)
            QTimer.singleShot(48000, ctl.quit)
        return original()

    QApplication.exec = staticmethod(event_loop)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("package", type=Path)
    parser.add_argument("--platform", choices=["darwin", "win32"], required=True)
    args = parser.parse_args()
    src = Path(__file__).resolve().parents[1] / "ink"
    with tempfile.TemporaryDirectory() as tmp:
        home = Path(tmp).resolve()
        dest = home / "Pilot"
        dest.mkdir()
        for src_file in src.iterdir():
            if src_file.is_file() and src_file.suffix in {
                ".py",
                ".ttf",
                ".svg",
                ".json",
                ".txt",
            }:
                shutil.copy2(src_file, dest / src_file.name)
        sys.path.insert(0, str(src))
        import pilot_updates as u
        import zipfile

        with zipfile.ZipFile(args.package) as archive:
            target = json.loads(archive.read("pilot.json"))["version"]
        shutil.copy2(args.package, home / "patch.zip")
        (dest / "bundle.json").write_text(json.dumps({"version": u.VERSION}))
        shutil.copy2(Path(__file__), dest / "fixture.py")
        entry = dest / "nabu_ink.py"
        entry.write_bytes(
            b"import fixture\nfixture.instrument()\n" + entry.read_bytes()
        )
        env = dict(
            os.environ,
            HOME=str(home),
            USERPROFILE=str(home),
            LOCALAPPDATA=str(home),
            XDG_CONFIG_HOME=str(home),
            QT_QPA_PLATFORM="offscreen",
            NABU_TEST_VERSION=target,
            NABU_TEST_PLATFORM=args.platform,
            NABU_TEST_HOME=str(home),
        )
        env.pop("NABU_INK_AGENT_CONFIG", None)
        cmd = [sys.executable, "-E", "-s", str(entry)]
        subprocess.run(cmd, cwd=dest, env=env, check=True, timeout=55)
        assert (home / "scheduled").exists(), "No automatic restart"
        for _ in range(200):
            if (home / "confirmed").exists() and not (
                dest / ".pilot-updates/desktop.lock"
            ).exists():
                break
            time.sleep(0.1)
        assert (home / "confirmed").read_text() != (home / "original").read_text()
        subprocess.run(
            cmd + ["--restore-test"], cwd=dest, env=env, check=True, timeout=15
        )
        assert (home / "restored").exists()
        print(
            args.platform,
            u.VERSION,
            "->",
            target,
            "->",
            u.VERSION,
            "offline restart and rollback OK",
        )


if __name__ == "__main__":
    main()
