"""Test Windows check boundaries without invoking the host PowerShell."""

import os

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
import unittest
from unittest.mock import patch, MagicMock
from PySide6.QtWidgets import QApplication
from PySide6.QtTest import QTest
import windows_checks as w
from pilot_ui import simple_task

APP = QApplication.instance() or QApplication([])


class WindowsTests(unittest.TestCase):
    def setUp(self):
        self.grant = w.Approval()
        self.call = dict(
            jsonrpc="2.0",
            method="tools/call",
            id=10,
            params=dict(name="windows_check", arguments={"check": "local_time"}),
        )

    def test_invalid(self):
        with patch.object(w, "review") as review:
            for args in [
                None,
                [],
                {"check": {}},
                {"check": "local_time", "command": "echo test"},
                {"check": "local_time\n"},
                {"check": "ls"},
                {"check": "local_time;echo test"},
                {"check": "local_time", "url": "https://example.org"},
            ]:
                self.call["params"]["arguments"] = args
                self.assertEqual(
                    w.rpc(self.call, self.grant, False)["error"]["code"], -32602
                )
            review.assert_not_called()

    def test_result(self):
        with patch.object(w, "review", side_effect=(None, "2026-12-27 10:00:00")):
            self.assertTrue(w.rpc(self.call, self.grant, False)["result"]["isError"])
            self.assertEqual(
                w.rpc(self.call, self.grant, False)["result"]["content"][0]["text"],
                "local_time = 2026-12-27 10:00:00",
            )
            self.call.pop("id")
            self.assertIsNone(w.rpc(self.call, self.grant, False))

    def test_ui(self):
        d = w.Review("powershell_version", self.grant)
        d.show()
        self.addCleanup(d.close)
        with patch.object(w, "execute", return_value="5.1.0.0") as launch:
            self.assertEqual(d.code.toPlainText(), w.CHECKS["powershell_version"][2])
            launch.assert_not_called()
            d.repeat.setChecked(True)
            d.run.click()
            launch.assert_called_once_with("powershell_version")
            self.assertIsNone(d.shared)
            self.assertFalse(self.grant.active("powershell_version"))
            self.assertFalse(d.run.isEnabled())
            QTest.qWait(900)
            d.run.click()
            self.assertEqual(d.shared, "5.1.0.0")
            self.assertTrue(self.grant.active("powershell_version"))
            self.assertFalse(self.grant.active("os_64_bit"))
            for i in range(10):
                again = w.Review("powershell_version", self.grant)
                self.assertTrue(again.auto)
                again.show()
                again.next()
                self.assertEqual(again.shared, "5.1.0.0")
            self.assertFalse(self.grant.active("powershell_version"))

    def test_cancel(self):
        self.grant.allow("windows_version")
        self.assertFalse(self.grant.active("windows_version"))
        self.grant.allow("local_time")
        d = w.Review("local_time", self.grant, True)
        d.show()
        with patch.object(w, "execute") as launch:
            d.stop.click()
            d.next()
            self.assertIsNone(d.shared)
            self.assertFalse(self.grant.active("local_time"))
            launch.assert_not_called()
        self.grant.allow("local_time")
        self.grant.until -= 601
        self.assertFalse(self.grant.active("local_time"))

    def test_process(self):
        fake = MagicMock()

        def directory(out, limit):
            out.value = "C:/Windows/System32"
            return len(out.value)

        fake.kernel32.GetSystemDirectoryW = directory
        with (
            patch("ctypes.windll", fake, create=True),
            patch.object(w.sys, "platform", "win32"),
            patch.object(w.subprocess, "CREATE_NO_WINDOW", 0, create=True),
            patch.object(w.subprocess, "run") as run,
        ):
            for key, sample in zip(
                w.CHECKS,
                ["5.1.40.11", "10.0.22000.0", "2026-12-27 07:00:00", "219", "True"],
            ):
                run.return_value.stdout = sample.encode("ascii") + b"\r\n"
                self.assertEqual(w.execute(key), sample)
                args, opts = run.call_args
                self.assertFalse(opts["shell"])
                self.assertEqual(args[0][-1], w.CHECKS[key][2])
                self.assertIn("-NoProfile", args[0])
                self.assertLess(opts["timeout"], 10)
            run.return_value.stdout = b"arbitrary metadata\n"
            with self.assertRaises(ValueError):
                w.execute("local_time")
            with self.assertRaises(KeyError):
                w.execute("other")

    def test_coordinates(self):
        for phrase in [
            "کلیک کن روی ۲۵٪ ۷۰٪",
            "click at 25%, 70%",
            "کلیک روی ۲۵ درصد ۷۰ درصد",
        ]:
            action = simple_task(phrase, [0, 0])
            self.assertEqual((action["x"], action["y"]), (250, 700))
        for phrase in ["کلیک کن ۲۵", "click at 155% 12%", "click 89%"]:
            self.assertIsNone(simple_task(phrase, [0, 0]))
        self.assertEqual(simple_task("type click 25%", [0, 0])["text"], "click 25%")
