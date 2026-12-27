"""Local multilingual recognition. The microphone exists only inside run()."""

import desktop_locale as loc
import ready_cue
from desktop_locale import tr
import json
import queue
import threading
import time
from pathlib import Path
from PySide6.QtCore import QThread, Signal
from commands import grammar, parse

MODEL = Path(__file__).resolve().parent / "vosk-model-small-fa-0.42"


def recognizer(model, rate, apps=None, wake=False):
    from vosk import KaldiRecognizer

    if apps is None:
        words=grammar()
    else:
        from commands import context_grammar, paint_grammar
        words=list(dict.fromkeys(context_grammar()+paint_grammar()))
    if wake:
        from commands import SHAPES

        words += ["نابو", "نابو یه", "نابو یک", "نابو بالا", "نابو پایین", "نابو توقف"]
        words += ["نابو " + v.split()[0] for v in SHAPES.values()]
        words += [
            "نابو اسکرول پایین",
            "نابو اسکرول بالا",
            "نابو برو پایین",
            "نابو برو بالا",
            "نابو کلیک کن",
            "نابو اینجا کلیک کن",
            "نابو کلیک نکن",
            "نابو اسکرول نکن",
        ]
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
        self.continuous = threading.Event()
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
        lang = loc.speech_language()
        engine = loc.engine(self.engine)
        if engine == "vosk" and not MODEL.joinpath("am/final.mdl").exists():
            self.error.emit(tr("مدل فارسی پیدا نشد. راه\u200cانداز را دوباره اجرا کن."))
            return
        try:
            import numpy as np
            import sounddevice as sd
            import speech

            if engine != "vosk":
                if self.loaded != engine or (
                    engine == "tinyasr"
                    and getattr(self.asr, "code", "fa") != (loc.tiny_code() or "fa")
                ):
                    self.loaded = ""
                    self.asr = None
                    try:
                        self.asr = speech.load(engine)
                    except Exception:
                        if not self.fallback or engine != "tinyasr":
                            raise
                        self.status.emit(tr("انتقال به Whisper…"))
                        engine = self.fallback
                        self.engine = engine
                        self.asr = speech.load(engine)
                    self.loaded = engine
                self.asr.language = lang
                self.asr.wake = self.continuous
                self.asr.use_shortcuts=loc.prefs().value("handsFreeLocal",False,type=bool)
                self.asr.begin()
            elif self.model is None:
                import vosk

                self.status.emit(tr("آماده\u200cسازی گفتار فارسی…"))
                vosk.SetLogLevel(-1)
                self.model = vosk.Model(str(MODEL))
            if self.stop_requested.is_set():
                return
            dev = sd.query_devices(kind="input")
            rate = int(dev["default_samplerate"])
            if rate < 16000:
                self.error.emit(tr("میکروفون با نرخ ۱۶ کیلوهرتز یا بیشتر انتخاب کن."))
                return
            decoder = (
                recognizer(self.model, rate, self.app_names)
                if engine == "vosk"
                else None
            )
            chunks = queue.Queue(maxsize=12)
            playing = threading.Event()
            play_cue = ready_cue.enabled()

            def receive(data, frames, clock, status):
                if (
                    not self.stop_requested.is_set()
                    and not playing.is_set()
                    and frames > 0
                    and len(data) == frames * 2
                    and not status
                ):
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
                # Opening an input stream can succeed before any valid data arrives.
                first = True
                deadline = time.monotonic() + 4
                # The wake-word setting changes filtering, never the session duration.
                while not self.stop_requested.is_set():
                    try:
                        pcm = chunks.get(timeout=0.12)
                    except queue.Empty:
                        if (
                            time.monotonic() >= deadline
                            and not self.stop_requested.is_set()
                        ):
                            raise OSError("Microphone stopped supplying audio")
                        continue
                    if self.stop_requested.is_set():
                        return
                    deadline = time.monotonic() + 4
                    if first:
                        first = False
                        self.active.emit()
                        if play_cue and not self.stop_requested.is_set():
                            # Drop the cue and any pre-cue speech, never feed it to ASR.
                            playing.set()
                            try:
                                played = ready_cue.play()
                                if played:
                                    while True:
                                        try:
                                            chunks.get_nowait()
                                        except queue.Empty:
                                            break
                            finally:
                                playing.clear()
                            if played:
                                continue
                        if self.stop_requested.is_set():
                            return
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
                            text = self.asr.push(
                                speech.resample(pcm, rate),
                                self.partial.emit,
                                self.decoding.emit,
                            )
                        finally:
                            if getattr(self.asr, "processing", False):
                                self.asr.processing = False
                                self.decoding.emit(False)
                        text = text.strip(" .؟!،؛:,")
                    if not text or self.stop_requested.is_set():
                        continue
                    self.phrase.emit(text)
                    command = parse(text)
                    if command and command.kind == "stop":
                        break
        except (ImportError, OSError):
            self.error.emit(tr("موتور صدا در دسترس نیست. راه\u200cانداز را بررسی کن."))
        except Exception:
            self.error.emit(tr("میکروفون یا مدل آماده نیست. مجوز صدا را بررسی کن."))
        finally:
            if self.asr is not None:
                self.asr.close()
