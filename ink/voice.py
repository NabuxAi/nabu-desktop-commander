"""Local multilingual recognition. The microphone exists only inside run()."""

import desktop_locale as loc
from desktop_locale import tr
import json
import queue
import threading
import time
from pathlib import Path
from PySide6.QtCore import QThread, Signal
from commands import grammar, parse

MODEL = Path(__file__).resolve().parent / "vosk-model-small-fa-0.42"


def recognizer(model, rate, apps=None):
    from vosk import KaldiRecognizer

    words = grammar()
    if apps is not None:
        from commands import normalize

        words.extend(
            [
                "ماشین حساب رو باز کن",
                "ماشین حساب باز کن",
                "سایت نابو باز کن",
                "پنل رو باز کن",
                "کروم رو باز کن",
                "تلگرام رو باز کن",
                "فایرفاکس را باز کن",
                "سافاری رو باز کن",
                "نوت پد رو باز کن",
                "باز نکن",
                "کلیک کن",
                "اینجا کلیک کن",
                "دوبار کلیک کن",
                "اینتر بزن",
                "تب",
                "برو بالا",
                "برو پایین",
                "راهنما",
            ]
        )
        words.extend(normalize(name) + " رو باز کن" for name in apps if normalize(name))
    return KaldiRecognizer(model, rate, json.dumps(words, ensure_ascii=False))


def hear(decoder, pcm):
    if decoder.AcceptWaveform(pcm):
        return json.loads(decoder.Result()).get("text", "").strip()
    return ""


class Voice(QThread):
    level = Signal(float)
    decoding = Signal(bool)
    phrase = Signal(str)
    partial = Signal(str)
    status = Signal(str)
    error = Signal(str)
    active = Signal()

    def __init__(self, parent):
        super().__init__(parent)
        self.stop_requested = threading.Event()
        self.model = None
        self.app_names = None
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
        lang=loc.LANG
        engine = loc.engine(self.engine)
        if engine == "vosk" and not MODEL.joinpath("am/final.mdl").exists():
            self.error.emit(tr('مدل فارسی پیدا نشد. راه\u200cانداز را دوباره اجرا کن.'))
            return
        try:
            import numpy as np
            import sounddevice as sd
            import speech

            if engine != "vosk":
                if self.loaded != engine:
                    self.loaded = ""
                    self.asr = None
                    try:
                        self.asr = speech.load(engine)
                    except Exception:
                        if not self.fallback or engine != "tinyasr":
                            raise
                        self.status.emit(tr('انتقال به Whisper…'))
                        engine = self.fallback
                        self.engine = engine
                        self.asr = speech.load(engine)
                    self.loaded = engine
                self.asr.language=lang
                self.asr.begin()
            elif self.model is None:
                import vosk
                self.status.emit(tr('آماده\u200cسازی گفتار فارسی…'))
                vosk.SetLogLevel(-1)
                self.model = vosk.Model(str(MODEL))
            if self.stop_requested.is_set():
                return
            dev = sd.query_devices(kind="input")
            rate = int(dev["default_samplerate"])
            if rate < 16000:
                self.error.emit(tr('میکروفون با نرخ ۱۶ کیلوهرتز یا بیشتر انتخاب کن.'))
                return
            decoder = (
                recognizer(self.model, rate, self.app_names)
                if engine == "vosk"
                else None
            )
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
                dtype="int16",
                channels=1,
                samplerate=rate,
                blocksize=rate // 10,
                callback=receive,
            ):
                self.active.emit()
                end = time.monotonic() + 60
                while not self.stop_requested.is_set() and time.monotonic() < end:
                    try:
                        pcm = chunks.get(timeout=0.12)
                    except queue.Empty:
                        continue
                    samples = np.frombuffer(pcm, dtype="<i2").astype("float32")
                    if len(samples):
                        self.level.emit(
                            min(
                                1.0, float(np.sqrt(np.mean(samples * samples))) / 6000.0
                            )
                        )
                    if decoder is not None:
                        text = hear(decoder, pcm)
                        if not text:
                            part = (
                                json.loads(decoder.PartialResult())
                                .get("partial", "")
                                .strip()
                            )
                            if part:
                                self.partial.emit(part)
                    else:
                        try:
                            text = self.asr.push(speech.resample(pcm, rate), self.partial.emit, self.decoding.emit)
                        finally:
                            if getattr(self.asr,"processing",False):
                                self.asr.processing=False
                                self.decoding.emit(False)
                        text = text.strip(" .؟!،؛:,")
                    if not text or self.stop_requested.is_set():
                        continue
                    self.phrase.emit(text)
                    command = parse(text)
                    if command and command.kind == "stop":
                        break
        except (ImportError, OSError):
            self.error.emit(tr('موتور صدا در دسترس نیست. راه\u200cانداز را بررسی کن.'))
        except Exception:
            self.error.emit(tr('میکروفون یا مدل آماده نیست. مجوز صدا را بررسی کن.'))
        finally:
            if self.asr is not None:
                self.asr.close()
