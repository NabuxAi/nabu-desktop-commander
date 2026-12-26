from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch
import json
import os
import unittest
import launch_settings as ui
import pilot_access as access


class LaunchGrantTests(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.path = self.root / "agent-central.json"
        self.launcher = self.root / "NabuPilot" / "0.7.0-beta.6" / "NabuPilot.exe"
        self.launcher.parent.mkdir(parents=True)
        self.launcher.write_bytes(b"stub")
        self.data = {
            "server": access.ORIGIN,
            "token": "x" * 48,
            "device_id": "device12345",
            "allow_desktop_navigation": True,
            "desktop_apps": {"Calculator": "calc.exe"},
            "allow_exec": False,
            "allow_remote_audio": False,
            "file_root": "",
            "extra": [1, 2, 3],
        }
        self.save()

    def save(self):
        self.path.write_text(json.dumps(self.data), encoding="utf8")
        return self.path.read_bytes()

    def test_drawing_and_local_control_are_independent(self):
        raw = self.path.read_bytes()
        access.update_drawing(self.path, raw, True)
        current, cfg = access.read_config(self.path)
        self.assertEqual(cfg, dict(self.data, allow_screen_draw=True))
        with self.assertRaises(ValueError):
            access.update_permission(self.path, raw, "allow_desktop_control", True)
        with self.assertRaises(ValueError):
            access.update_permission(self.path, current, "allow_exec", True)
        access.update_permission(self.path, current, "allow_desktop_control", True)
        access.update_drawing(self.path, self.path.read_bytes(), False)
        self.assertEqual(
            access.read_config(self.path)[1],
            dict(self.data, allow_screen_draw=False, allow_desktop_control=True),
        )

    def test_grant_is_narrow_and_reversible(self):
        raw = self.path.read_bytes()
        access.update(self.path, raw, self.launcher, True)
        granted, cfg = access.read_config(self.path)
        self.assertEqual(cfg["desktop_apps"].pop("Nabu Pilot"), str(self.launcher))
        self.assertEqual(cfg, self.data)
        access.update(self.path, granted, self.launcher, False)
        self.assertEqual(access.read_config(self.path)[1], self.data)
        self.assertFalse(list(self.root.glob("*.tmp")))

    def test_first_app_on_web_only_device(self):
        self.data.pop("desktop_apps")
        access.update(self.path, self.save(), self.launcher, True)
        raw, cfg = access.read_config(self.path)
        self.assertEqual(cfg["desktop_apps"], {"Nabu Pilot": str(self.launcher)})
        access.update(self.path, raw, self.launcher, False)
        self.assertEqual(access.read_config(self.path)[1], self.data)

    def test_disabled_navigation_and_conflicts_do_not_change(self):
        for changes in [
            {"server": "https://wrong.invalid"},
            {"allow_desktop_navigation": False},
            {"desktop_apps": {"Nabu Pilot": "different.exe"}},
            {"desktop_apps": {"nabu pilot": "different.exe"}},
            {"token": ""},
            {"desktop_apps": []},
            {"Desktop_Apps": {}},
        ]:
            base = self.data.copy()
            self.data.update(changes)
            raw = self.save()
            with self.assertRaises(ValueError):
                access.update(self.path, raw, self.launcher, True)
            self.assertEqual(self.path.read_bytes(), raw)
            self.data = base

    def test_stale_or_linked_profile_is_untouched(self):
        before = self.path.read_bytes()
        self.data["extra"] = [4]
        current = self.save()
        with self.assertRaises(ValueError):
            access.update(self.path, before, self.launcher, True)
        os.link(self.path, self.root / "link")
        with self.assertRaises(ValueError):
            access.update(self.path, current, self.launcher, True)
        self.assertEqual(self.path.read_bytes(), current)

    def test_missing_launcher_or_wrong_program_rejected(self):
        self.launcher.unlink()
        with self.assertRaises(OSError):
            access.update(self.path, self.path.read_bytes(), self.launcher, True)
        with self.assertRaises(ValueError):
            access.update(
                self.path, self.path.read_bytes(), self.root / "other.exe", True
            )

    def test_declining_changes_nothing(self):
        with (
            patch("launch_settings.sys.platform", "win32"),
            patch.object(ui, "destination", return_value=self.launcher.parent),
            patch.object(
                ui, "__file__", str(self.launcher.parent / "launch_settings.py")
            ),
            patch.object(ui, "verify", return_value={"files": {"NabuPilot.exe": 1}}),
            patch.object(access, "profiles", return_value=[self.path]),
            patch.object(ui, "status", return_value=("online", self.data["device_id"])),
            patch.object(ui, "ask", return_value=False) as ask,
            patch.object(access, "update") as update,
        ):
            ui.manage()
            ask.assert_called_once()
            self.assertNotIn(self.data["token"], ask.call_args.args[0])
            update.assert_not_called()

    def test_nonstandard_task_never_restarted(self):
        with (
            patch.dict(os.environ, {"LOCALAPPDATA": str(self.root)}),
            patch.object(access.subprocess, "run") as run,
        ):
            self.assertFalse(access.restart_standard_agent(self.path))
            run.assert_not_called()
