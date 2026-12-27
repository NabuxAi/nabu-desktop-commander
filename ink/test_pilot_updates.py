import io
import json
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest.mock import patch
from urllib.request import Request

import pilot_updates as u


def make_package(version, extra=None, runtime=None):
    blob = io.BytesIO()
    with zipfile.ZipFile(blob, "w", zipfile.ZIP_DEFLATED) as out:
        for name in u.MODULES:
            out.writestr(name, b"# test\n")
        out.writestr(
            "pilot.json",
            json.dumps(
                {
                    "app": "NabuPilot",
                    "version": version,
                    "runtime": runtime or u.compatibility(u.ROOT),
                }
            ),
        )
        if extra:
            out.writestr(extra, "unexpected")
    data = blob.getvalue()
    return {"version": version, "size": len(data), "sha256": u.digest(data)}, data


def release(ref):
    v = ref["version"]
    asset = {
        "name": u.filename(v),
        "size": ref["size"],
        "state": "uploaded",
        "browser_download_url": u.ASSET_ROOT + "pilot-v" + v + "/" + u.filename(v),
        "digest": "sha256:" + ref["sha256"],
    }
    return {
        "tag_name": "pilot-v" + v,
        "draft": False,
        "immutable": True,
        "assets": [asset],
    }


class UpdateTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        for name in u.FROZEN:
            (self.root / name).write_bytes((u.ROOT / name).read_bytes())
        self.store = u.Store(self.root)
        self.base = u.number(u.VERSION)
        self.next_version = f"0.7.0-beta.{self.base + 1}"
        self.one = make_package(self.next_version)
        self.two = make_package(f"0.7.0-beta.{self.base + 2}")

    def boot(self):
        self.store = u.Store(self.root)
        self.store.choose()
        self.store.clean()
        return self.store.running

    def test_select_numeric_newest_only_on_pilot_channel(self):
        releases = [
            release(self.one[0]),
            {"tag_name": "v1.0.0", "draft": False},
            {**release(self.two[0]), "draft": True},
        ]
        self.assertEqual(u.select(releases, self.base), self.one[0])
        self.assertIsNone(u.select(releases, self.base + 1))
        self.assertGreater(u.number("0.7.0-beta.100"), u.number("0.7.0-beta.99"))
        for version in (
            "1.0.0",
            "0.7.0-beta.010",
            "0.7.0-beta.12/../",
            "0.7.0-beta.12\n",
        ):
            self.assertLess(u.number(version), 0)

    def test_index_and_payload_are_both_checked(self):
        ref, data = self.one
        index = json.dumps([release(ref)]).encode()
        with patch.object(u, "fetch", side_effect=[index, data]) as fetch:
            self.assertEqual(u.download(self.base), self.one)
            self.assertEqual(fetch.call_count, 2)
        for bad in (data[:-1], data[:-1] + b"!"):
            with (
                patch.object(u, "fetch", side_effect=[index, bad]),
                self.assertRaises(u.InvalidUpdate),
            ):
                u.download(self.base)

    def test_untrusted_metadata_rejected(self):
        ref = self.one[0]
        for name, value in (
            ("size", u.MAX_BYTES + 1),
            ("browser_download_url", "https://example.org"),
            ("digest", None),
            ("state", "open"),
        ):
            row = release(ref)
            row["assets"][0][name] = value
            with self.assertRaises(u.InvalidUpdate):
                u.select([row], self.base)
        with self.assertRaises(u.InvalidUpdate):
            u.select([{**release(ref), "immutable": False}], 11)

    def test_redirect_restrictions(self):
        handler = u.ReleaseRedirect()
        asset = release(self.one[0])["assets"][0]["browser_download_url"]
        good = "https://release-assets.githubusercontent.com/asset"
        for src, dest in (
            (u.INDEX, good),
            (asset, "http://release-assets.githubusercontent.com/asset"),
            (asset, "https://release-assets.githubusercontent.com.evil.example/asset"),
            (asset, "https://example.org"),
        ):
            with self.assertRaises(u.InvalidUpdate):
                handler.redirect_request(Request(src), None, 302, "", {}, dest)
        self.assertEqual(
            handler.redirect_request(Request(asset), None, 302, "", {}, good).full_url,
            good,
        )

    def test_unexpected_files_and_incompatible_runtime(self):
        for extra in ("../file", "start.py", "nabu_ink.pyc", "sub/path", "NABU_INK.PY"):
            with self.assertRaises(u.InvalidUpdate):
                self.store.stage(*make_package(self.next_version, extra=extra))
        with self.assertRaises(u.InvalidUpdate):
            self.store.stage(*make_package(self.next_version, runtime="wrong"))
        self.assertEqual(self.boot(), u.VERSION)

    def test_deferred_trial_and_restore(self):
        self.store.stage(*self.one)
        self.assertEqual(self.store.running, u.VERSION)
        self.assertEqual(self.boot(), self.one[0]["version"])
        self.store.healthy()
        self.store.stage(*self.two)
        self.assertEqual(self.boot(), self.two[0]["version"])
        self.store.healthy()
        self.store.rollback()
        self.assertEqual(self.boot(), self.one[0]["version"])
        self.assertTrue(self.store.state["restored"])
        self.assertEqual(self.store.floor, self.base + 2)
        with self.assertRaises(u.InvalidUpdate):
            self.store.stage(*self.two)

    def test_interrupted_trial_restores_previous(self):
        self.store.stage(*self.one)
        self.boot()
        self.store.healthy()
        self.store.stage(*self.two)
        self.boot()
        self.assertEqual(self.boot(), self.one[0]["version"])
        self.assertEqual(self.store.floor, self.base + 2)
        self.assertFalse(self.store.package(self.two[0]).exists())

    def test_first_launch_failure_and_corruption(self):
        self.store.stage(*self.one)
        self.boot()
        self.assertEqual(self.boot(), u.VERSION)
        self.store.stage(*self.two)
        self.store.package(self.two[0]).write_bytes(b"partial")
        self.assertEqual(self.boot(), u.VERSION)
        self.assertTrue(self.store.state["restored"])

    def test_no_execution_on_interrupted_state_write(self):
        with (
            patch.object(self.store, "save", side_effect=OSError("disk full")),
            self.assertRaises(OSError),
        ):
            self.store.stage(*self.one)
        self.assertEqual(self.boot(), u.VERSION)
        self.assertEqual(list(self.store.folder.glob("*.zip")), [])

    def test_hourly_checks_failure_backoff_and_skip(self):
        self.assertTrue(self.store.due(1))
        self.store.save(checked=5)
        self.assertFalse(self.store.due(5 + u.CHECK_INTERVAL - 1))
        self.assertTrue(self.store.due(5 + u.CHECK_INTERVAL))
        self.store.save(error="offline")
        self.assertFalse(self.store.due(5 + u.RETRY_INTERVAL - 1))
        self.assertTrue(self.store.due(5 + u.RETRY_INTERVAL))
        self.store.save(enabled=False)
        self.assertFalse(self.store.due(999999))
        self.store.stage(*self.one)
        self.store.discard()
        self.assertEqual(self.boot(), u.VERSION)
        self.assertEqual(self.store.floor, self.base + 1)


if __name__ == "__main__":
    unittest.main()
