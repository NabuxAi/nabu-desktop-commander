"""The alias and deployment grant must remain local to a reviewed session."""
import os
import unittest
from unittest.mock import patch

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
from PySide6.QtWidgets import QApplication
import cloud_panel

app = QApplication.instance() or QApplication([])


class SSHPanelTest(unittest.TestCase):
    def setUp(self):
        self.panel = cloud_panel.Cloud()
        self.addCleanup(self.panel.deleteLater)
        self.addCleanup(self.panel.close)

    def test_opt_in_resets_on_target_change_and_stop(self):
        panel = self.panel
        self.assertNotIn("ssh_host", panel.grant("pc"))
        panel.ssh.setChecked(True)
        panel.ssh_host.setText("stage")
        self.assertFalse(panel.grant("pc")["ssh_deploy"])
        panel.ssh_deploy.setChecked(True)
        self.assertTrue(panel.grant("pc")["ssh_deploy"])
        panel.ssh_host.setText("production")
        self.assertFalse(panel.grant("pc")["ssh_deploy"])
        self.assertEqual(panel.grant("pc")["ssh_host"], "production")
        panel.ssh_deploy.setChecked(True)
        panel.stop()
        self.assertNotIn("ssh_host", panel.grant("pc"))
        self.assertFalse(panel.ssh_deploy.isChecked())
        self.assertEqual(panel.ssh_host.text(), "")

    def test_invalid_alias_and_concurrent_session_do_not_launch(self):
        panel = self.panel
        panel.launch = True
        panel.ssh.setChecked(True)
        with patch("cloud_panel.run_local") as launch, patch("cloud_panel.QMessageBox.question") as question:
            for bad in ("", "-host", "user@host", "host name", "dev;echo"):
                panel.ssh_host.setText(bad)
                panel.checked(("offline", "pc"))
            panel.ssh_host.setText("stage")
            panel.checked(("online", "pc"))
            launch.assert_not_called()
            question.assert_not_called()
