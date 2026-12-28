"""Offline checks for gateway compatibility and the Pilot startup path."""

import hashlib
from pathlib import Path
import platform
import sys
import tempfile
import unittest
from unittest.mock import patch

from session_access import link_report, next_probe
import start


class LinkReportTests(unittest.TestCase):
    def test_legacy_agent_does_not_imply_access(self):
        self.assertEqual(link_report({"linked": True, "online": True}, "a"),
                         ("online", "a", None))

    def test_checks_are_independent_of_online(self):
        for enabled in (False, True):
            state = dict(linked=True, online=True, diagnostic=enabled)
            self.assertEqual(link_report(state, "a"), ("online", "a", enabled))
        for invalid in ("true", {}, 1, 0):
            self.assertIsNone(link_report(dict(linked=True, online=True, diagnostic=invalid), "a")[2])

    def test_unlinked_and_stale_clear_previous_status(self):
        for linked, online, state in ((False, True, "unlinked"), (True, False, "offline")):
            report = link_report(dict(linked=linked, online=online, diagnostic=True), "a")
            self.assertEqual(report, (state, "a", None))

    def test_malformed_gateway_data_cannot_claim_a_connection(self):
        for state in (None, [], {}, dict(linked=1, online=True),
                      dict(linked=True, online="false"), dict(linked=True)):
            with self.assertRaises(ValueError):
                link_report(state, "a")

    def test_no_probe_during_verification_or_another_probe(self):
        self.assertEqual(next_probe(1, pairing=False, busy=True), (1, False))
        self.assertEqual(next_probe(1, pairing=True, busy=False), (1, False))

    def test_first_probe_then_heartbeat_cadence(self):
        count = 2
        moments = []
        for second in range(1, 33):
            count, due = next_probe(count, pairing=False, busy=False)
            if due:
                moments.append(second)
        self.assertEqual(moments, [2, 17, 32])


class StartTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.python = self.root / ".venv" / ("Scripts/python.exe" if start.os.name == "nt" else "bin/python")
        self.python.parent.mkdir(parents=True)
        self.python.touch()
        self.requirements = b"test requirements"
        (self.root / "requirements.txt").write_bytes(self.requirements)
        stamp = hashlib.sha256(self.requirements).hexdigest() + platform.machine()
        (self.root / ".venv/ink-version").write_text(stamp)

    def test_warm_start_avoids_model_install_and_network(self):
        with (patch.object(start, "ROOT", self.root), patch.object(sys, "argv", ["start.py"]),
              patch.object(sys, "platform", "darwin"),
              patch.object(start, "prepare_model") as model, patch.object(start, "build_helper") as helper,
              patch.object(start.subprocess, "run") as run):
            self.assertEqual(start.setup(), self.python)
            helper.assert_called_once()
            model.assert_not_called()
            run.assert_not_called()

    def test_explicit_setup_still_retries_model_preparation(self):
        with (patch.object(start, "ROOT", self.root),
              patch.object(sys, "argv", ["start.py", "--setup-only"]),
              patch.object(sys, "platform", "darwin"),
              patch.object(start, "prepare_model") as model, patch.object(start, "build_helper"),
              patch.object(start.subprocess, "run") as run):
            self.assertEqual(start.setup(), self.python)
            model.assert_called_once()
            run.assert_called_once()
