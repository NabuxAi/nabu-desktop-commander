"""Offline native messaging, transport and MCP integration tests."""

import json
import os
from pathlib import Path
import subprocess
import struct
import sys
import tempfile
import unittest
from unittest.mock import patch
import chrome_link as bridge


def isolated_environment(tmp):
    # Darwin's TMPDIR may start with /var, a symlink to /private/var.
    # Both child processes must use the canonical home. Keep private_root()
    # strict for real sessions, including links below the user's home.
    home = str(Path(tmp).resolve(strict=True))
    return dict(os.environ, HOME=home, USERPROFILE=home)


class ChromeLinkTest(unittest.TestCase):
    def test_validation(self):
        for args in (
            {"op": "eval"},
            {"op": "click", "ref": "button"},
            {"op": "fill", "ref": "a" * 16, "text": "a\nb"},
            {"op": "new_tab", "text": "file:///tmp"},
            {"op": "new_tab", "text": "https://a:b@example.com"},
            {"op": "closure", "url": "a"},
        ):
            with self.assertRaises(ValueError):
                bridge.validate(args)
        self.assertEqual(
            bridge.voice_command("کروم، پیدا کن نابو"), {"op": "find", "text": "نابو"}
        )
        self.assertEqual(bridge.voice_command("chrome scroll down"), {"op": "down"})
        self.assertIsNone(bridge.voice_command("click delete"))
        self.assertEqual(
            bridge.validate({"op": "click", "ref": "f" * 16})["op"], "click"
        )

    def test_multiple_tabs(self):
        self.assertEqual(
            bridge.voice_command("کروم برو به تب ۳"),
            {"op": "activate_tab", "position": 3},
        )
        self.assertEqual(bridge.voice_command("کروم تب بعدی"), {"op": "next_tab"})
        self.assertEqual(bridge.voice_command("chrome mute tab"), {"op": "mute_tab"})
        for args in [
            {"op": "list_tabs", "offset": 90},
            {"op": "controls", "tabId": 15},
            {"op": "activate_tab", "position": 3},
            {"op": "move_tab", "windowId": 7, "position": 1, "tabId": 2},
            {"op": "fill", "tabId": 9, "ref": "f" * 16, "text": "ok"},
        ]:
            self.assertEqual(bridge.validate(args), args)
        for args in [
            {"op": "list_tabs", "tabId": 13},
            {"op": "next_tab", "tabId": 3},
            {"op": "close_tab", "tabId": False},
            {"op": "controls", "tabId": -1},
            {"op": "move_tab"},
            {"op": "activate_tab", "position": 2, "tabId": 5},
            {"op": "activate_tab"},
            {"op": "find", "text": "hi", "windowId": 13},
        ]:
            with self.assertRaises(ValueError):
                bridge.validate(args)

    @unittest.skipIf(os.name == "nt", "Unix temporary directory aliases")
    def test_home_alias_preserves_private_directory_checks(self):
        with tempfile.TemporaryDirectory() as tmp:
            actual = Path(tmp).resolve() / "test home"
            actual.mkdir(mode=0o700)
            alias = actual.parent / "alias"
            alias.symlink_to(actual, target_is_directory=True)
            env = isolated_environment(alias)
            self.assertEqual(env["HOME"], str(actual))
            self.assertEqual(env["USERPROFILE"], str(actual))
            target = actual.parent / "elsewhere"
            target.mkdir(mode=0o700)
            root = Path(env["HOME"]) / ".nabu-pilot-chrome"
            root.symlink_to(target, target_is_directory=True)
            with patch.object(bridge, "ROOT", root), self.assertRaises(OSError):
                bridge.private_root()
            self.assertEqual(list(target.iterdir()), [])

    def test_native_pipe_to_local_stdio(self):
        with tempfile.TemporaryDirectory() as tmp:
            env = isolated_environment(tmp)
            args = [
                sys.executable,
                "-E",
                "-s",
                "-u",
                str(Path(bridge.__file__).resolve()),
            ]
            pipe = dict(
                env=env,
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
            )
            with (
                subprocess.Popen(args + ["--native"], **pipe) as host,
                subprocess.Popen(args + ["--mcp"], **pipe) as mcp,
            ):

                def send(data):
                    raw = json.dumps(data).encode()
                    host.stdin.write(struct.pack("<I", len(raw)) + raw)
                    host.stdin.flush()

                def read():
                    header = host.stdout.read(4)
                    if len(header) != 4:
                        code = host.wait(timeout=4)
                        error = host.stderr.read().decode("utf-8", "replace").strip()
                        self.fail(f"Chrome native host exited ({code}) before a full header. "
                                  + (error.splitlines()[-1][:240] if error else "No diagnostic."))
                    return json.loads(host.stdout.read(struct.unpack("<I", header)[0]))

                try:
                    send({"hello": 1})
                    self.assertTrue(read()["ready"])
                    for i, op in enumerate(
                        (
                            "down",
                            "back",
                            "list_tabs",
                            "mute_tab",
                            "controls",
                            "activate_tab",
                        )
                    ):
                        params = {"op": op}
                        if i >= 3:
                            params["tabId"] = 91
                        query = dict(
                            jsonrpc="2.0",
                            method="tools/call",
                            params={"name": "chrome_pilot", "arguments": params},
                            id=i,
                        )
                        mcp.stdin.write(json.dumps(query).encode() + b"\n")
                        mcp.stdin.flush()
                        req = read()
                        self.assertEqual(req["args"], params)
                        send(
                            {
                                "id": req["id"],
                                "ok": i == 0,
                                "data": {"y": 350} if i == 0 else None,
                            }
                        )
                        resp = json.loads(mcp.stdout.readline())
                        self.assertEqual(resp["result"]["isError"], bool(i))
                    host.stdin.close()
                    self.assertEqual(host.wait(timeout=4), 0)
                    mcp.stdin.close()
                    self.assertEqual(mcp.wait(timeout=4), 0)
                    self.assertFalse(list((Path(tmp) / ".nabu-pilot-chrome").iterdir()))
                finally:
                    for p in (host, mcp):
                        if p.poll() is None:
                            p.kill()
