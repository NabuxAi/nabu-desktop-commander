"""Exercise the real controls without connecting to any device."""

import os
import unittest
from unittest.mock import patch

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
from PySide6.QtWidgets import QApplication, QMessageBox
import cloud_panel

app = QApplication.instance() or QApplication([])


class CloudPresetTests(unittest.TestCase):
    def panel(self, platform):
        with patch.object(cloud_panel.sys, "platform", platform):
            widget = cloud_panel.Cloud()
        self.addCleanup(widget.deleteLater)
        self.addCleanup(widget.stop)
        widget.launch = True
        widget.path = "local-test.json"
        return widget

    def test_mac_no_windows_or_ssh_grant(self):
        panel = self.panel("darwin")
        panel.web.setChecked(False)
        panel.preset.click()
        expected = dict(device="mac", apps={}, folder="", models=[],
                        navigate=True, checks=True, draw=True)
        self.assertEqual(panel.grant("mac"), expected)
        self.assertIsNone(panel.proc)
        panel.preset.click()
        self.assertFalse(panel.web.isChecked())
        self.assertFalse(panel.draw.isChecked())

    def test_windows_review_only_and_cancel(self):
        panel = self.panel("win32")
        panel.checks.setChecked(False)
        with patch("cloud_panel.run_local") as launch, patch.object(
            QMessageBox, "exec", return_value=QMessageBox.No
        ) as review:
            panel.preset.click()
            panel.checked(("online", "pc"))
            review.assert_not_called()
            self.assertTrue(panel.grant("pc")["downloads"])
            panel.checked(("offline", "pc"))
            review.assert_called_once()
            launch.assert_not_called()
        self.assertFalse(panel.selection.active)
        self.assertFalse(panel.checks.isChecked())
        self.assertNotIn("downloads", panel.grant("pc"))

    def test_custom_grants_stop_and_reload(self):
        panel = self.panel("win32")
        panel.preset.click()
        panel.display_off.setChecked(False)
        with patch("cloud_panel.run_local") as launch, patch.object(
            QMessageBox, "exec", return_value=QMessageBox.Yes
        ):
            panel.checked(("offline", "pc"))
            args, grant = launch.call_args.args
            self.assertEqual(args[-1], "--panel")
            self.assertEqual(set(grant), {"device", "apps", "folder", "models", "draw",
                                          "navigate", "checks", "brightness", "downloads"})
            panel.toggle_preset()
            self.assertTrue(panel.selection.active)
            panel.stop()
            self.assertFalse(panel.selection.active)
            self.assertFalse(panel.draw.isChecked())
            self.assertNotIn("downloads", panel.grant("pc"))
            launch.assert_called_once()
