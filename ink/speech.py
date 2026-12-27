"""Streaming multilingual ASR. No model network access and no audio files."""

from collections import deque
import os
import sys
import numpy as np
import models


def resample(block, rate):
    a = np.frombuffer(block, dtype="<i2")
    if rate == 16000 or not len(a):
        return block
    size = round(len(a) * 16000 / rate)
    return np.interp(np.arange(size) * rate / 16000, np.arange(len(a)), a).astype("<i2").tobytes()


def words(parts):
    return "".join(("" if item.join else " ") + item.text for item in parts).strip()


class Tiny:
    def __init__(self, name):
        import tinyasr

        files = models.model_files(name)
        import desktop_locale as loc
        self.code=loc.tiny_code() or "fa"
        path=files[0]
        if models.language_picker():
            from tiny_languages import path_for,CHOICE,present
            name=CHOICE[self.code]
            if not present(name) or not models.present(models.packages(name="tinyasr")[1]):raise ValueError("TinyASR files need repair")
            path=path_for(name)
        self.engine = tinyasr.Model(
            path, vad=files[1], offline=True, threads=min(4, os.cpu_count() or 2)
        )
        self.stream = None

    def begin(self):
        self.stream = self.engine.stream(language=self.code)
        self.stream.__enter__()

    def push(self, audio, partial, decoding=None):
        from tinyasr import Partial, Commit

        result = []
        for event in self.stream.push(audio):
            if isinstance(event, Partial):
                partial(words(event.open + event.tail))
            elif isinstance(event, Commit):
                result.append(words(event.words))
        return " ".join(result)

    def close(self):
        if self.stream is not None:
            self.stream.__exit__(None, None, None)
            self.stream = None


class Whisper:
    def __init__(self, name):
        from faster_whisper import WhisperModel

        folder = models.model_files(name)[0].parent
        self.model = WhisperModel(
            str(folder),
            device="cpu",
            compute_type="int8",
            local_files_only=True,
            cpu_threads=min(6, os.cpu_count() or 2),
        )

    def begin(self):
        self.preroll = deque(maxlen=3)
        self.frames = []
        self.silent = 0

    def push(self, audio, partial, decoding=None):
        # The microphone supplies 100 ms chunks. Keep a short pre-roll, tolerate
        # brief pauses and cap an utterance so the mic cannot build up a backlog.
        a = np.frombuffer(audio, dtype="<i2").astype(np.float32) / 32768.0
        speaking = float(np.mean(a * a)) > 0.000035
        if not self.frames:
            self.preroll.append(a)
            if speaking:
                self.frames = list(self.preroll)
                self.preroll.clear()
            return ""
        self.frames.append(a)
        self.silent = 0 if speaking else self.silent + 1
        if self.silent < 6 and len(self.frames) < 120:
            return ""
        wav = np.concatenate(self.frames)
        self.begin()
        if len(wav) < 12000:
            return ""
        if decoding:
            self.processing=True
            decoding(True)
        return self.transcribe(wav)

    def transcribe(self,wav):
        segments, _ = self.model.transcribe(
            wav,
            language=getattr(self,"language","fa"),
            beam_size=2,
            temperature=0,
            condition_on_previous_text=False,
            max_new_tokens=96,
        )
        return " ".join(s.text.strip() for s in segments if getattr(s,"no_speech_prob",0)<0.7).strip()

    def close(self):
        self.begin()


def load(name):
    if name=="tinyasr" and sys.platform=="win32":
        from tiny_windows import TinyWindows
        return TinyWindows()
    if name != "tinyasr":return Whisper(name)
    tiny = Tiny(name)
    if tiny.code == "fa" and sys.platform == "darwin":
        from tiny_windows import TinyPersian
        return TinyPersian(tiny.engine)
    return tiny
