import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
import test_compact
from PySide6.QtWidgets import QMessageBox
from PySide6.QtCore import Qt
import desktop_locale as loc
import accessibility as access
from media_inbox import decode, MediaInbox
from pilot_modes import wake_command


class AccessTests(unittest.TestCase):
    setUp = test_compact.DesktopTest.setUp
    dispose = test_compact.DesktopTest.dispose

    def test_persian_settings_and_stop(self):
        with patch.object(loc, "LANG", "fa"):
            view = access.Access(self.r)
            self.assertEqual(view.layoutDirection(), Qt.RightToLeft)
            self.assertFalse(view.hands.isChecked())
            self.assertFalse(self.r.panel.cloud.media.isChecked())
            view.hands.setChecked(True)
            view.auto.setChecked(True)
            view.save()
            self.assertTrue(access.enabled())
            self.assertTrue(self.h.auto_start())
            self.assertTrue(access.begin(self.h))
            self.assertTrue(self.h.media.active())
            self.assertFalse(self.b.session.armed())
            with patch.object(QMessageBox, "question") as ask:
                self.h.dispatch(wake_command("نابو نور کمتر"), spoken=True)
                self.assertEqual(self.h.media.level, 85)
                self.h.dispatch(wake_command("نابو توقف"), spoken=True)
                self.assertFalse(self.h.standby)
                self.assertFalse(self.h.media.active())
                self.assertFalse(self.h.auto_start())
                ask.assert_not_called()
            view.deleteLater()

    def test_choices(self):
        media = self.h.media
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            files = [root / "one.mp3", root / "two.mp3"]
            self.prefs.setValue("handsFreeLocal", True)
            self.assertTrue(access.begin(self.h))
            media.select(root, "find", files)
            self.assertTrue(media.selection)
            with patch.object(media, "select") as choose:
                self.h.dispatch(wake_command("نابو گزینه دو"), spoken=True)
                choose.assert_called_once_with(root, "play", files[1:])
                self.assertIsNone(media.selection)

    def test_cloud_scope(self):
        for bad in (
            "open folder",
            "play ../track",
            "play http://test",
            "volume 81",
            "brightness 0",
            "mic",
            "type",
            "exec",
            "play a;b",
        ):
            self.assertIsNone(decode(bad))
        self.assertEqual(decode("play باران"), ("play", "باران"))
        with tempfile.TemporaryDirectory() as d:
            root = Path(d) / "media"
            bridge = MediaInbox(self.h, self.h.media.online, root)
            nonce = bridge.enable()
            file = root / (nonce + "-" + "0" * 32 + ".media")
            file.write_text("brightness 65")
            bridge.poll()
            self.assertTrue(file.with_suffix(".ok").exists())
            self.assertEqual(self.h.media.level, 65)
            file.write_text("brightness 90")
            with patch("pilot_modes.interactive", return_value=False):
                bridge.poll()
            self.assertFalse(bridge.nonce)
            self.assertEqual(self.h.media.level, 65)
            self.assertFalse(bridge.marker.exists())

    def test_panel_media_review(self):
        c = self.r.panel.cloud
        c.path = Path("test.json")
        c.launch = True
        c.media.setChecked(True)
        with (
            tempfile.TemporaryDirectory() as d,
            patch("cloud_panel.run_local") as launch,
        ):
            c.media_bridge = MediaInbox(c, self.h.media.online, Path(d) / "media")
            c.checked(("online", "test"))
            launch.assert_not_called()
            with patch.object(QMessageBox, "exec", return_value=QMessageBox.No):
                c.checked(("offline", "test"))
                launch.assert_not_called()
            with patch.object(QMessageBox, "exec", return_value=QMessageBox.Yes):
                c.checked(("offline", "test"))
                selected = launch.call_args.args[-1]
                self.assertTrue(c.media_bridge.owns())
                self.assertEqual(selected["media"], c.media_bridge.nonce)
                self.assertNotIn("allow_exec", selected)
                c.stop()
                self.assertFalse(c.media_bridge.marker.exists())
