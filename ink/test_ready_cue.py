"""No real microphone, system volume changes or sound output in the test suite."""

from io import BytesIO
import sys
import struct
import unittest
from unittest.mock import patch, MagicMock
import wave
import ready_cue
from voice import Voice


class ReadySoundTests(unittest.TestCase):
    def test_chirp(self):
        with wave.open(BytesIO(ready_cue.sound()), "rb") as audio:
            self.assertEqual(audio.getsampwidth(), 2)
            self.assertEqual(audio.getnchannels(), 1)
            n = audio.getnframes()
            self.assertAlmostEqual(n / audio.getframerate(), 0.18)
            samples = struct.unpack("<%dh" % n, audio.readframes(n))
            self.assertEqual((samples[0], samples[-1]), (0, 0))
            self.assertTrue(6000 < max(map(abs, samples)) < 12500)

    def test_windows_output(self):
        driver = MagicMock(SND_MEMORY=4, SND_NODEFAULT=2, MB_OK=0)
        with patch.dict(sys.modules, {"winsound": driver}):
            self.assertTrue(ready_cue.play())
            driver.PlaySound.assert_called_once_with(ready_cue.sound(), 6)
            driver.PlaySound.side_effect = RuntimeError()
            self.assertTrue(ready_cue.play())
            driver.MessageBeep.assert_called_once_with(0)
            driver.MessageBeep.side_effect = RuntimeError()
            self.assertFalse(ready_cue.play())

    def simulate(self, scenario):
        events = []
        v = Voice(None)
        v.engine = "whisper-tiny"
        capture = []
        asr = MagicMock(processing=False)

        def push(pcm, *args):
            capture.append(pcm)
            v.stop()
            return ""

        asr.push.side_effect = push
        sd = MagicMock()
        sd.query_devices.return_value = {"default_samplerate": 16000}

        class Stream:
            def __init__(self, **kw):
                sd.callback = kw["callback"]

            def __enter__(self):
                events.append("opened")
                if scenario == "denied":
                    raise OSError()
                sd.callback(b"", 0, None, 0)
                sd.callback(b"\x01" * 3200, 1600, None, 1)
                if scenario == "stopped":
                    v.stop()
                events.append("valid")
                sd.callback(b"\x02" * 3200, 1600, None, 0)
                return self

            def __exit__(self, *args):
                events.append("closed")

        sd.RawInputStream = Stream

        def play():
            events.append("sound")
            sd.callback(b"\x03" * 3200, 1600, None, 0)
            if scenario == "failure":
                return False
            if scenario == "stop_in_cue":
                v.stop()
            return True

        def active():
            events.append("ready")
            if scenario == "cancel":
                v.stop()

        v.active.connect(active)
        v.error.connect(lambda msg: events.append("error"))
        with (
            patch.dict(sys.modules, {"sounddevice": sd}),
            patch("speech.load", return_value=asr),
            patch.object(ready_cue, "enabled", return_value=scenario != "off"),
            patch.object(ready_cue, "play", side_effect=play),
        ):
            if scenario == "normal":
                import queue

                std_queue = queue.Queue

                class DelayedStream(std_queue):
                    sent = False

                    def get(self, block=True, timeout=None):
                        if block and events[-1:] == ["sound"] and not self.sent:
                            self.sent = True
                            sd.callback(b"\x04" * 3200, 1600, None, 0)
                        return super().get(block, timeout)

                with patch("voice.queue.Queue", DelayedStream):
                    v.run()
            else:
                v.run()
        return events, capture

    def test_once_after_first_good_buffer_with_no_loopback(self):
        events, capture = self.simulate("normal")
        self.assertEqual(events, ["opened", "valid", "ready", "sound", "closed"])
        self.assertEqual(capture, [b"\x04" * 3200])

    def test_cancel_and_denial_are_silent(self):
        for state in ("denied", "stopped", "cancel"):
            events, capture = self.simulate(state)
            self.assertNotIn("sound", events)
            self.assertFalse(capture)
            if state == "denied":
                self.assertIn("error", events)
                self.assertNotIn("ready", events)
        self.assertFalse(self.simulate("stop_in_cue")[1])

    def test_muting_or_missing_speakers_keeps_asr_working(self):
        for state in ("off", "failure"):
            events, capture = self.simulate(state)
            self.assertEqual(events.count("sound"), int(state == "failure"))
            self.assertEqual(capture, [b"\x02" * 3200])
