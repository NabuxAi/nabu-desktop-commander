"""Offline fixtures only. Do not touch a live session, the user's macOS account or Chrome."""
from pathlib import Path
import base64
import hashlib
import json
import os
import signal
import shlex
import sys
import tempfile
import unittest
from unittest.mock import patch
import zipfile

REPO = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(REPO / "macos"))
import agent_session as agent
import setup_chrome as chrome


class Session(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve() / "Application Support/NabuCommander"
        self.root.mkdir(parents=True)
        self.profile = self.root / "agent-central.json"
        self.profile.write_text(json.dumps(dict(device_id="f"*24, server="https://link.nabuxai.com")))
        self.exe = str(self.root / "nabu-commander")
        self.cmd = self.exe + " agent --config " + str(self.profile)
        self.target = dict(key="abc", pid=42, label=agent.LABELS[0], started="date")
        for m in (patch.object(agent,"ROOT",self.root), patch.object(agent,"PS",()),
                  patch.object(agent,"call"), patch("agent_session.os.kill")):
            m.start()
            self.addCleanup(m.stop)
        agent.call.return_value.stdout = ""
        agent.call.return_value.returncode = 0

    def test_profile_is_local_and_bound_to_nabu(self):
        self.assertEqual(agent.enrollment(self.profile), "f"*24)
        self.profile.write_text(json.dumps(dict(device_id="f"*24, server="https://other.example")))
        self.assertIsNone(agent.enrollment(self.profile))
        self.profile.unlink()
        self.profile.symlink_to(self.root / "other.json")
        self.assertIsNone(agent.enrollment(self.profile))

    def test_sources_with_spaces(self):
        self.assertEqual(agent.classify(self.exe,self.cmd,self.profile),"Commander")
        self.assertEqual(agent.classify(self.exe,self.cmd+" --panel",self.profile),"Pilot")
        self.assertEqual(agent.classify(self.exe,self.exe+" connect --profile default --chrome", self.profile),"Commander")

    def test_navigation_grant_is_private_and_scoped_to_matching_agent(self):
        connect = self.exe + " connect --profile default --chrome"
        for cmd in (self.cmd, connect):
            for suffix in ("", " --ssh-host local", " --ssh-host local --ssh-deploy"):
                self.assertEqual(agent.classify(self.exe, cmd+" --folder-stdin"+suffix, self.profile), "Commander")
            for suffix in (" --panel", " --folder-stdin", " /a/private/path", "-other"):
                self.assertIsNone(agent.classify(self.exe, cmd+" --folder-stdin"+suffix, self.profile))
        other = self.exe + " connect --profile other --folder-stdin"
        self.assertIsNone(agent.classify(self.exe, other, self.profile))

    def test_studio_selection_never_appears_in_command_line(self):
        for suffix in ("", " --studio-stdin", " --folder-stdin", " --studio-stdin --folder-stdin --ssh-host example"):
            self.assertEqual(agent.classify(self.exe, self.cmd+" --checks-stdin"+suffix, self.profile), "Commander")
        for suffix in (" --checks-stdin", " --panel", " --studio-stdin --checks-stdin", " --exec"):
            self.assertIsNone(agent.classify(self.exe, self.cmd+" --checks-stdin"+suffix, self.profile))
        for suffix in ("", " --folder-stdin", " --folder-stdin --ssh-host example"):
            self.assertEqual(agent.classify(self.exe, self.cmd+" --studio-stdin"+suffix, self.profile), "Commander")
        for suffix in (" --studio-stdin", " --panel", " https://example.com/"):
            self.assertIsNone(agent.classify(self.exe, self.cmd+" --studio-stdin"+suffix, self.profile))

    def test_dormant_plist_requires_both_services_confirmed_absent(self):
        for status, problem, absent in [(0, "", False), (1, "unknown", False), (113, "Could not find service", True)]:
            agent.call.return_value.returncode = status
            agent.call.return_value.stderr = problem
            self.assertEqual(agent.login_services_unloaded(), absent)

    def test_other_profiles_and_processes_rejected(self):
        for suffix in [".bak"," --other", " --config xxx", " && abc"]:
            self.assertIsNone(agent.classify(self.exe,self.cmd+suffix,self.profile))
        self.assertIsNone(agent.classify(self.exe,self.exe+" connect --profile other",self.profile))
        self.assertIsNone(agent.classify("/bin/bash",self.cmd,self.profile))

    def test_inventory_joins_job_and_process_once_without_disclosing_credentials(self):
        def reply(*argv):
            if argv[0] == "/bin/launchctl":
                return type("Result", (), dict(returncode=0, stdout="  pid = 42\n" if argv[-1].endswith(agent.LABELS[0]) else ""))()
            if argv[0] == "/usr/bin/pgrep":
                return type("Result", (), dict(stdout="42\n43\n"))()
            self.assertNotIn("43", argv)
            return type("Result", (), dict(stdout={"uid=": str(os.getuid()), "lstart=": "today", "command=": self.cmd}[argv[-1]]))()
        agent.call.side_effect=reply
        with patch.object(agent, "executable", side_effect=lambda pid: self.exe if pid==42 else "/bin/sleep"):
            matches=agent.inventory(self.profile)
        self.assertEqual(len(matches),1)
        self.assertEqual(matches[0]["label"],agent.LABELS[0])
        self.assertEqual(matches[0]["path"],self.exe)
        self.assertNotIn("f"*24,json.dumps(matches))
        self.assertNotIn("--config",json.dumps(matches))

    def test_legacy_and_named_enrollments_do_not_overlap(self):
        legacy=self.root/"agent.json"
        self.assertEqual(agent.classify(self.exe,self.exe+" agent --config "+str(legacy),legacy),"Commander")
        self.assertIsNone(agent.classify(self.exe,self.exe+" connect --profile default",legacy))
        account="12345678-1234-1234-1234-123456789abc"
        named=self.root/"profiles"/account/"agent-central.json"
        self.assertEqual(agent.classify(self.exe,self.exe+" connect --profile "+account,named),"Commander")
        self.assertIsNone(agent.classify(self.exe,self.cmd,named))

    def test_no_guessing_when_process_is_missing_changed_or_ambiguous(self):
        for agents in ([],[self.target,self.target],[dict(self.target,key="different")]):
            with patch.object(agent,"inventory",return_value=agents),self.assertRaises(RuntimeError):
                agent.disconnect(self.profile,"abc")
        agent.call.assert_not_called()
        os.kill.assert_not_called()

    def test_replaced_launch_agent_cannot_be_unloaded(self):
        with patch.object(agent,"inventory",return_value=[self.target]),patch.object(agent,"service",return_value=99),self.assertRaises(RuntimeError):
            agent.disconnect(self.profile,"abc")
        agent.call.assert_not_called()

    def test_native_bootout_only_targets_verified_gui_label(self):
        with patch.object(agent,"inventory",return_value=[self.target]),patch.object(agent,"service",side_effect=[42,None]):
            self.assertEqual(agent.disconnect(self.profile,"abc"),"macOS")
        agent.call.assert_any_call("/bin/launchctl","bootout",f"gui/{os.getuid()}/{agent.LABELS[0]}")
        os.kill.assert_not_called()

    def test_powershell_receives_only_selected_pid_and_service(self):
        with patch.object(agent,"inventory",return_value=[self.target]),patch.object(agent,"service",return_value=None),patch.object(agent,"PS",("/test/pwsh",)),patch.object(os,"access",return_value=True):
            self.assertEqual(agent.disconnect(self.profile,"abc"),"PowerShell")
        args=agent.call.call_args_list[0].args
        self.assertIn("-NoProfile",args)
        self.assertEqual(args[-6:],("-TargetPid","42","-JobLabel",agent.LABELS[0],"-StartedAt","date"))
        self.assertFalse(any("agent-central" in s for s in args))
        os.kill.assert_not_called()

    def test_powershell_denial_does_not_fall_through(self):
        agent.call.return_value.returncode=3
        with patch.object(agent,"inventory",return_value=[self.target]),patch.object(agent,"PS",("/test/pwsh",)),patch.object(os,"access",return_value=True),self.assertRaises(RuntimeError):
            agent.disconnect(self.profile,"abc")
        self.assertEqual(agent.call.call_count,1)
        os.kill.assert_not_called()

    def test_foreground_gets_interrupt_only(self):
        with patch.object(agent,"inventory",return_value=[dict(self.target,label="foreground")]):
            self.assertEqual(agent.disconnect(self.profile,"abc"),"macOS")
        os.kill.assert_called_once_with(42,signal.SIGINT)

    def test_exit_timeout_never_forces_termination(self):
        agent.call.return_value.stdout="42"
        with patch.object(agent,"inventory",return_value=[dict(self.target,label="foreground")]),patch("agent_session.time.sleep"),self.assertRaises(RuntimeError):
            agent.disconnect(self.profile,"abc")
        os.kill.assert_called_once_with(42,signal.SIGINT)


class ChromeSetup(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root=Path(tmp.name).resolve()
        self.path=self.root/chrome.ZIP_NAME

    def pack(self, extra=None):
        with zipfile.ZipFile(self.path,"w",zipfile.ZIP_DEFLATED) as z:
            for name in sorted(set(chrome.FROZEN)|set(chrome.PINNED)):
                file=REPO/"chrome/extension"/name[7:] if name.startswith("Chrome/") else REPO/"ink"/name
                z.write(file,"Pilot/"+name)
            if extra:
                z.writestr(extra,"bad")
        (self.root/"SHA256SUMS").write_text(chrome.digest(self.path)+"  "+self.path.name+"\n")

    def test_runtime_and_extension_match(self):
        self.pack()
        chrome.validate_archive(self.path)
        manifest=json.loads((REPO/"chrome/extension/manifest.json").read_text())
        extension_id=hashlib.sha256(base64.b64decode(manifest['key'])).hexdigest()[:32].translate(str.maketrans('0123456789abcdef','abcdefghijklmnop'))
        self.assertEqual(extension_id,chrome.EXTENSION)
        self.assertIn("nativeMessaging",manifest["permissions"])

    def test_tampered_zip(self):
        self.pack()
        with self.path.open("ab") as stream:
            stream.write(b"changed")
        with self.assertRaises(chrome.SetupError):
            chrome.validate_archive(self.path)

    def test_outside_folder_and_duplicate_ignored(self):
        for bad in ("Pilot/../bad","Pilot/./bad","Pilot/CHROME/manifest.json","other/a"):
            self.pack(bad)
            with self.assertRaises(chrome.SetupError):
                chrome.validate_archive(self.path)


class ChromeProtocol(unittest.TestCase):
    def test_native_protocol_in_clean_temporary_home(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        wrapper = Path(tmp.name).resolve() / "test-host"
        argv = [sys.executable, "-I", str(REPO / "ink/chrome_link.py"), "--native"]
        wrapper.write_text("#!/bin/sh\nexec " + shlex.join(argv) + "\n")
        wrapper.chmod(0o700)
        chrome.check_host(wrapper)


if __name__ == "__main__":
    unittest.main()
