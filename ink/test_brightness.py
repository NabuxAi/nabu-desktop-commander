"""Panel tests run without a display server, a monitor or hardware writes."""
import json
import os
import unittest
from unittest.mock import patch

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
from PySide6.QtCore import QProcess
from PySide6.QtWidgets import QApplication
import cloud_panel as panel

app = QApplication.instance() or QApplication([])


class BrightnessTest(unittest.TestCase):
    def setUp(self):
        mock = patch.object(QProcess, "start")
        self.launch = mock.start()
        self.addCleanup(mock.stop)
        self.dialog = panel.MonitorBrightness(None)
        self.addCleanup(self.dialog.deleteLater)
        self.addCleanup(self.dialog.close)
        self.assertEqual(self.launch.call_args.args[-1], ["brightness", "status"])

    def result(self, rows, status=0):
        with patch.object(QProcess, "readAllStandardOutput", return_value=json.dumps(rows).encode()):
            self.dialog.finished(status)

    def test_pair_minimum_link_and_independent_sliders(self):
        d = self.dialog
        self.result([dict(monitor=1, percent=60, verified=True), dict(monitor=2, percent=20, verified=True)])
        self.assertEqual(d.rows[1][0].value(), 60)
        d.rows[2][1].setValue(47)
        d.rows[2][2].click()
        self.assertEqual(self.launch.call_args.args[-1], ["brightness", "2", "47"])
        self.result([dict(monitor=2, percent=47, verified=True)])
        self.assertEqual(d.rows[1][0].value(), 60)
        d.link.setChecked(True)
        d.rows[1][2].click()
        self.assertEqual(self.launch.call_args.args[-1], ["brightness", "both", "60"])
        self.result([dict(monitor=i, percent=60, verified=True) for i in (1, 2)])
        d.minimum.click()
        self.assertEqual(self.launch.call_args.args[-1], ["brightness", "both", "0"])
        self.result([dict(monitor=i, percent=0, verified=True) for i in (1, 2)])
        self.assertEqual([row[0].value() for row in d.rows.values()], [0, 0])

    def test_failed_monitor_does_not_block_the_other(self):
        d = self.dialog
        self.result([dict(monitor=1, percent=0, verified=True), dict(monitor=2, verified=False)], 1)
        self.assertTrue(d.rows[1][2].isEnabled())
        self.assertFalse(d.rows[2][2].isEnabled())
        self.assertFalse(d.minimum.isEnabled())
        self.assertFalse(d.link.isEnabled())
        self.assertIn("DDC/CI", d.message.text())
        d.refresh.click()
        self.assertEqual(self.launch.call_args.args[-1], ["brightness", "status"])
        self.result([])
        self.assertFalse(d.rows[1][2].isEnabled())

    def test_remote_session_requires_explicit_opt_in(self):
        with patch.object(panel.sys, "platform", "win32"):
            c = panel.Cloud()
        self.addCleanup(c.deleteLater)
        self.assertNotIn("brightness", c.grant("pc"))
        c.web.setChecked(False)
        c.brightness.setChecked(True)
        self.assertTrue(c.grant("pc")["brightness"])
        self.assertFalse(c.grant("pc")["navigate"])
        c.stop()
        self.assertNotIn("brightness", c.grant("pc"))

    def test_standby_is_independent_from_ddc_and_requires_verification(self):
        self.result([], 1)
        d = self.dialog
        self.assertTrue(d.power_off.isEnabled())
        d.power_off.click()
        self.assertEqual(self.launch.call_args.args[-1], ["display_off", "both"])
        self.result(dict(sent=True, active_targets=2, session_off=False))
        failure = d.message.text()
        d.power_off.click()
        self.result(dict(sent=True, active_targets=2, session_off=True))
        self.assertNotEqual(failure, d.message.text())

    def test_standby_session_does_not_grant_brightness_or_input(self):
        with patch.object(panel.sys, "platform", "win32"):
            c = panel.Cloud()
        self.addCleanup(c.deleteLater)
        self.assertNotIn("display_off", c.grant("pc"))
        c.web.setChecked(False)
        c.display_off.setChecked(True)
        self.assertTrue(c.grant("pc")["display_off"])
        self.assertNotIn("brightness", c.grant("pc"))
        self.assertFalse(c.grant("pc")["navigate"])
        c.stop()
        self.assertNotIn("display_off", c.grant("pc"))
