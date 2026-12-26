"""Offline Persian recognition. The microphone exists only inside run()."""

import json
import queue
import threading
import time
from pathlib import Path
from PySide6.QtCore import QThread, Signal
from commands import grammar, parse

MODEL = Path(__file__).resolve().parent / "vosk-model-small-fa-0.42"


def recognizer(model, rate):
    from vosk import KaldiRecognizer

    return KaldiRecognizer(model, rate, json.dumps(grammar(), ensure_ascii=False))


def hear(decoder, pcm):
    if decoder.AcceptWaveform(pcm):
        return json.loads(decoder.Result()).get("text", "").strip()
    return ""


class Voice(QThread):
    phrase = Signal(str)
    partial = Signal(str)
    status = Signal(str)
    error = Signal(str)
    active = Signal()

    def __init__(self, parent):
        super().__init__(parent)
        self.stop_requested = threading.Event()
        self.model = None
        self.engine = "vosk"
        self.loaded = ""
        self.fallback = ""
        self.asr = None

    def start_session(self):
        if not self.isRunning():
            self.stop_requested.clear()
            self.start()

    def stop(self):
        self.stop_requested.set()

    def run(self):
        if self.engine == "vosk" and not MODEL.joinpath("am/final.mdl").exists():
            self.error.emit("مدل فارسی پیدا نشد. راه‌انداز را دوباره اجرا کن.")
            return
        try:
            import sounddevice as sd
            import vosk
            import speech

            if self.engine != "vosk":
                if self.loaded != self.engine:
                    self.loaded = ""
                    self.asr = None
                    try:
                        self.asr = speech.load(self.engine)
                    except Exception:
                        if not self.fallback or self.engine != "tinyasr":
                            raise
                        self.status.emit("انتقال به Whisper…")
                        self.engine = self.fallback
                        self.asr = speech.load(self.engine)
                    self.loaded = self.engine
                self.asr.begin()
            elif self.model is None:
                self.status.emit("آماده‌سازی گفتار فارسی…")
                vosk.SetLogLevel(-1)
                self.model = vosk.Model(str(MODEL))
            if self.stop_requested.is_set():
                return
            dev = sd.query_devices(kind="input")
            rate = int(dev["default_samplerate"])
            if rate < 16000:
                self.error.emit("میکروفون با نرخ ۱۶ کیلوهرتز یا بیشتر انتخاب کن.")
                return
            decoder = recognizer(self.model, rate) if self.engine == "vosk" else None
            chunks = queue.Queue(maxsize=12)

            def receive(data, frames, clock, status):
                if not self.stop_requested.is_set():
                    try:
                        chunks.put_nowait(bytes(data))
                    except queue.Full:
                        pass

            if self.stop_requested.is_set():
                return
            with sd.RawInputStream(
                dtype="int16", channels=1, samplerate=rate, blocksize=rate // 10, callback=receive
            ):
                self.active.emit()
                end = time.monotonic() + 60
                while not self.stop_requested.is_set() and time.monotonic() < end:
                    try:
                        pcm = chunks.get(timeout=0.12)
                    except queue.Empty:
                        continue
                    if decoder is not None:
                        text = hear(decoder, pcm)
                    else:
                        text = self.asr.push(speech.resample(pcm, rate), self.partial.emit)
                        text = text.strip(" .؟!،؛:,")
                    if not text or self.stop_requested.is_set():
                        continue
                    self.phrase.emit(text)
                    command = parse(text)
                    if command and command.kind == "stop":
                        break
        except (ImportError, OSError):
            self.error.emit("موتور صدا در دسترس نیست. راه‌انداز را بررسی کن.")
        except Exception:
            self.error.emit("میکروفون یا مدل آماده نیست. مجوز صدا را بررسی کن.")
        finally:
            if self.asr is not None:
                self.asr.close()
