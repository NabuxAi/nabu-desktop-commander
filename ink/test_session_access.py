"""Session and build policy tests run without Qt, device access, or network access."""

import runpy
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

from session_access import SessionSelection, cloud_choices


class Box:
    def __init__(self, checked=False, hidden=False):
        self.checked, self.hidden = checked, hidden

    def isChecked(self):
        return self.checked

    def isHidden(self):
        return self.hidden

    def setChecked(self, value):
        self.checked = value


class SelectionTests(unittest.TestCase):
    def panel(self, windows=False):
        return SimpleNamespace(
            web=Box(True), checks=Box(), draw=Box(), media=Box(),
            media_receiver=lambda *_: None,
            brightness=Box() if windows else None,
            display_off=Box() if windows else None,
            downloads=Box() if windows else None,
            ssh=Box(), ssh_deploy=Box(), future_permission=Box(),
        )

    def test_restore_without_saving_or_expanding(self):
        for windows in (False, True):
            panel = self.panel(windows)
            state = SessionSelection()
            enabled = [b for b in cloud_choices(panel) if b is not None]
            self.assertEqual(len(enabled), 7 if windows else 4)
            initial = [b.isChecked() for b in enabled]
            state.select(cloud_choices(panel))
            self.assertTrue(all(b.isChecked() for b in enabled))
            self.assertFalse(any(b.isChecked() for b in (
                panel.ssh, panel.ssh_deploy, panel.future_permission)))
            state.select((panel.ssh_deploy,))
            self.assertFalse(panel.ssh_deploy.isChecked())
            panel.web.setChecked(False)
            state.restore()
            state.restore()
            self.assertFalse(state.active)
            self.assertEqual([b.isChecked() for b in enabled], initial)

    def test_unavailable_media_is_never_selected(self):
        for hidden in (True, False):
            panel = self.panel()
            panel.media.hidden = hidden
            if not hidden:
                panel.media_receiver = None
            SessionSelection().select(cloud_choices(panel))
            self.assertFalse(panel.media.isChecked())

    def test_never_grant_on_construction(self):
        self.assertFalse(SessionSelection().active)
        self.assertFalse(self.panel().checks.isChecked())

    def test_separate_devices(self):
        one, two = self.panel(True), self.panel()
        selection = SessionSelection()
        selection.select(cloud_choices(one))
        self.assertFalse(two.draw.isChecked())
        self.assertTrue(one.downloads.isChecked())
        selection.restore()
        self.assertFalse(one.downloads.isChecked())


class PrivateBuildTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        base = Path(__file__).resolve().parents[1] / "scripts" / "package-pilot-base.py"
        cls.module = runpy.run_path(str(base))

    def test_origin_is_one_https_site(self):
        validate = self.module["windows_origin"]
        self.assertEqual(validate("https://my-site.chatgpt.site"), "https://my-site.chatgpt.site")
        for value in ("", "http://demo.chatgpt.site", "https://example.org",
                      "https://a.chatgpt.site:443", "https://a.chatgpt.site/path",
                      "https://a.chatgpt.site -X main.version=other",
                      "https://a.chatgpt.site\n", "https://user@a.chatgpt.site"):
            with self.subTest(value=value), self.assertRaises(ValueError):
                validate(value)

    def test_site_only_in_private_windows_core(self):
        native = self.module["native"]
        site = "https://my-site.chatgpt.site"
        with patch("subprocess.run") as run:
            native(Path("."), "windows", "amd64", "a", ".")
            self.assertNotIn("accessOrigin", " ".join(run.call_args.args[0]))
            native(Path("."), "windows", "amd64", "a", ".", site)
            self.assertIn("main.accessOrigin=" + site, " ".join(run.call_args.args[0]))
            with self.assertRaises(ValueError):
                native(Path("."), "darwin", "arm64", "a", ".", site)
            with self.assertRaises(ValueError):
                native(Path("."), "windows", "amd64", "a", "./cmd/chrome-pilot", site)
            self.assertEqual(run.call_count, 2)
