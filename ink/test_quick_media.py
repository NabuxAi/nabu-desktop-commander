"""Platform-independent audio and desktop tests. No real microphone or output device."""

import json
import os
import sys
import tempfile
import threading
import unittest
import wave
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
from PySide6.QtCore import Qt
from PySide6.QtWidgets import QApplication, QMessageBox
from PySide6.QtTest import QTest
import voice_hud as m
import test_compact


class MediaTests(unittest.TestCase):
    def test_voice(self):
        for text, expected in [
            ("نور صفحه رو کم کن", ("dim", None)),
            ("میوت کن", ("mute", None)),
            ("صدا ۴۰ درصد", ("volume", 40)),
            ("volume down", ("volume_down", None)),
            ("نور صفحه ۶۵٪", ("brightness", 65)),
            ("السطوع ٥٠", ("brightness", 50)),
            ("mute", ("mute", None)),
            ("unmute", ("unmute", None)),
            ("play song Morning Light", ("play", "morning light")),
            ("آهنگ باران رو پیدا کن و پخش کن", ("play", "باران")),
            ("آهنگ باران رو پیدا کن", ("find", "باران")),
            ("موزیک رو قطع کن", ("stop_music", None)),
            ("میکروفون خاموش", None),
            ("mute this browser tab", None),
            ("mute microphone", None),
            ("play https://invalid.example", None),
            ("یک ستاره بکش", None),
        ]:
            self.assertEqual(m.media_request(text), expected, text)

    def test_catalog(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            a = root / "سارا"
            a.mkdir()
            for name in (
                "باران.mp3",
                "باران ۲.wav",
                "باران.exe",
                ".باران.wav",
                "Sky-Blue.flac",
            ):
                (a / name).touch()
            self.assertEqual(m.local_tracks(root, "باران"), [a / "باران.mp3"])
            self.assertEqual(m.local_tracks(root, "blue sky"), [a / "Sky-Blue.flac"])
            self.assertEqual(m.local_tracks(root, "سارا باران ۲"), [a / "باران ۲.wav"])
            self.assertEqual(m.local_tracks(root, "unknown"), [])

    def test_audio_drivers(self):
        with patch.object(m.subprocess, "run") as run:
            with patch.object(sys, "platform", "darwin"):
                run.return_value = SimpleNamespace(stdout=b"42,true\n")
                self.assertEqual(m.adjust_audio("mute", None), (42, True))
                self.assertIn("set volume output muted true", run.call_args.args[0])
                with self.assertRaises(OSError):
                    m.adjust_audio("unmute", None)
            with (
                patch.object(sys, "platform", "win32"),
                patch.dict(os.environ, SystemRoot="C:/Windows"),
            ):
                run.return_value = SimpleNamespace(
                    stdout=b"Volume: 41%; muted: False\r\n"
                )
                self.assertEqual(m.adjust_audio("volume", 41), (41, False))
                self.assertEqual(
                    json.loads(run.call_args.kwargs["input"])["volume"], 41
                )
                self.assertEqual(run.call_args.args[0][-1], m.WINDOWS_AUDIO)
                with self.assertRaises(ValueError):
                    m.adjust_audio("volume", 110)
                with self.assertRaises(ValueError):
                    m.adjust_audio("other", None)
            self.assertEqual(run.call_count, 3)

    def test_audio_decoding(self):
        with (
            tempfile.TemporaryDirectory() as d,
            patch("sounddevice.RawOutputStream") as output,
        ):
            song = Path(d) / "quiet.wav"
            with wave.open(str(song), "wb") as handle:
                handle.setparams((1, 2, 16000, 0, "NONE", "NONE"))
                handle.writeframes(bytes(16000))
            events = []
            m.stream_track(
                song,
                threading.Event(),
                threading.Event(),
                lambda: events.append("started"),
            )
            self.assertEqual(events, ["started"])
            self.assertGreater(output.return_value.__enter__().write.call_count, 0)


class QuickTests(unittest.TestCase):
    setUp = test_compact.DesktopTest.setUp
    dispose = test_compact.DesktopTest.dispose

    def test_menu_consent_and_screen(self):
        self.assertFalse(self.h.media.active())
        for windows in (True, False):
            with patch("ready_cue.WINDOWS", windows):
                menu = self.h.make_menu()
                action = next(a for a in menu.actions() if a.text().startswith("YOLO+"))
                self.assertTrue(any("Brightness" in a.text() for a in menu.actions()))
                with patch.object(QMessageBox, "question", return_value=QMessageBox.No):
                    action.trigger()
                self.assertFalse(self.h.media.active())
                menu.deleteLater()
        with patch.object(QMessageBox, "question", return_value=QMessageBox.Yes) as ask:
            self.h.media.enable(True)
            self.assertTrue(self.h.media.active())
            self.h.dispatch("نور صفحه رو کم کن", spoken=True)
            self.assertEqual(self.h.media.level, 85)
            self.assertEqual(len(self.h.media.shades), len(QApplication.screens()))
            for layer in self.h.media.shades:
                self.assertTrue(layer.windowFlags() & Qt.WindowTransparentForInput)
            self.h.dispatch("brightness 0", spoken=True)
            self.assertEqual(self.h.media.level, 20)
            self.h.dispatch("reset brightness", spoken=True)
            self.assertFalse(self.h.media.shades)
            self.assertEqual(ask.call_count, 1)
            self.assertFalse(self.b.session.armed())
            self.h.stop()
            self.assertFalse(self.h.media.active())

    def test_local_play_pause_and_stop(self):
        with tempfile.TemporaryDirectory() as d:
            track = Path(d) / "باران.wav"
            track.touch()
            self.prefs.setValue("musicFolder", d)
            done = threading.Event()

            def stream(path, stop, paused, started):
                started()
                if stop.wait(3):
                    done.set()

            with patch.object(m, "stream_track", side_effect=stream) as play:
                self.h.dispatch("آهنگ باران رو پخش کن")
                QTest.qWait(550)
                self.assertEqual(self.h.media.playing, track)
                self.assertEqual(play.call_count, 1)
                self.h.dispatch("pause music")
                self.assertTrue(self.h.media.pause_flag.is_set())
                self.h.dispatch("resume music")
                self.assertFalse(self.h.media.pause_flag.is_set())
                self.h.dispatch("stop music")
                self.assertTrue(done.wait(1))
                self.assertIsNone(self.h.media.playing)
