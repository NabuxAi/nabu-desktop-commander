"""Offline native TinyASR multilingual C API. Only decode a bounded utterance at a time."""

import ctypes as c
import gzip
import json
import os
from pathlib import Path
import weakref

import numpy as np
import models
from commands import normalize, parse, SHAPES
from speech import Whisper

ASSETS = Path(__file__).resolve().parent / "tiny-fa"
DLL_SHA = "4e076212104a52c1ba5c46bfb1e9cb85017bff344c95f3dce76a80a50c73b162"
BIAS = "دایره ستاره مستطیل مربع فلش پیکان مثلث خط قلب خورشید گل درخت خانه لبخند آدم فضایی قرمز آبی سبز سفید زرد بنفش راست چپ بالا پایین بکش پاک کن برگرد توقف نشانگر ماوس ماشین حساب نابو"


def choose(text, constrained):
    """A second opinion may only add reversible marks. Never infer an OS action."""
    negative = {
        "نکش",
        "نکن",
        "نمیخوام",
        "نمیخواهم",
        "نه",
        "نذار",
        "نمی",
        "نزن",
        "نرو",
        "نکنید",
        "نکشید",
    }
    if set(normalize(text + " " + constrained).split()) & negative:
        return ""
    primary = parse(text)
    hint = parse(constrained)
    if primary and primary.kind == "stop":
        return text
    if (
        text.lower().startswith(
            (
                "chrome ",
                "کروم ",
                "گوگل کروم ",
                "تایپ کن ",
                "بنویس ",
                "type ",
                "اجرا کن ",
                "کنترل کن ",
                "open ",
            )
        )
        or "باز کن" in text
        or "کلیک" in text
        or "اسکرول" in text
    ):
        return text
    if primary and primary.kind == "alien":
        return text
    if hint and hint.kind in SHAPES and "[unk]" not in constrained:
        if (
            not primary
            or primary.kind == "color"
            or (primary.kind == hint.kind and not primary.color)
        ):
            return constrained
    return text


def bind(path):
    dll = c.CDLL(str(path))
    p, s, n, u, f = c.c_void_p, c.c_char_p, c.c_size_t, c.c_uint32, c.c_float

    def api(name, result, *args):
        func = getattr(dll, "tinyasr_" + name)
        func.restype = result
        func.argtypes = args

    api("load", p, s, n, s, n, s, n)
    api("set_threads", None, p, u)
    api("free", None, p)
    api("file_new", p, p, s, u, s, n)
    api("file_set_context", None, p, s, s, s, f)
    api("file_push", None, p, p, n)
    api("file_finish", None, p)
    api("file_next", s, p)
    api("file_free", None, p)
    return dll


class TinyWindows(Whisper):
    language = "fa"

    def __init__(self, folder=ASSETS, code=None):
        from tiny_languages import CHOICE, path_for, PACKS
        import desktop_locale as loc

        self.code = code or loc.tiny_code() or "fa"
        name = CHOICE[self.code]
        path = folder / "tinyasr.dll"
        if models.digest(path) != DLL_SHA:
            raise ValueError("Unexpected TinyASR runtime")
        self.dll = bind(path)
        args = []
        for file, row in (
            (path_for(name, folder), PACKS[name]),
            (folder / "silero_vad.onnx.gz", models.packages("tinyasr")[1]),
        ):
            if (
                file.stat().st_size != row["size"]
                or models.digest(file) != row["sha256"]
            ):
                raise ValueError("Unexpected TinyASR weights")
            data = gzip.decompress(file.read_bytes())
            args.extend([data, len(data)])
        self.err = c.create_string_buffer(512)
        self.handle = self.dll.tinyasr_load(*args, self.err, len(self.err))
        if not self.handle:
            raise RuntimeError(self.err.value.decode(errors="replace"))
        weakref.finalize(self, self.dll.tinyasr_free, self.handle)
        self.dll.tinyasr_set_threads(self.handle, min(4, os.cpu_count() or 2))
        self.grammar = None
        import voice

        if self.code == "fa" and (voice.MODEL / "am/final.mdl").is_file():
            try:
                import vosk

                vosk.SetLogLevel(-1)
                self.grammar = vosk.Model(str(voice.MODEL))
            except (ImportError, RuntimeError, OSError):
                pass

    def decode(self, wav):
        dll = self.dll
        stream = dll.tinyasr_file_new(
            self.handle, self.code.encode(), 3, self.err, len(self.err)
        )
        if not stream:
            raise RuntimeError(self.err.value.decode(errors="replace"))
        try:
            if self.code == "fa":
                dll.tinyasr_file_set_context(stream, None, BIAS.encode(), None, 1.5)
            wav = np.ascontiguousarray(wav, dtype=np.float32)
            dll.tinyasr_file_push(stream, wav.ctypes.data, wav.size)
            dll.tinyasr_file_finish(stream)
            words = []
            while raw := dll.tinyasr_file_next(stream):
                words.extend(json.loads(raw))
            return "".join(
                ("" if w.get("join") else " ") + w["text"] for w in words
            ).strip(" .؟!،؛:,")
        finally:
            dll.tinyasr_file_free(stream)

    def transcribe(self, wav):
        # Bounded gain helps a quiet headset. Keep the samples in memory only.
        peak = float(np.max(np.abs(wav)))
        if peak < 0.012:
            return ""
        wav = wav * min(5.0, 0.9 / peak)
        text = self.decode(wav)
        if self.grammar is None or len(wav) > 16000 * 7:
            return text
        import voice

        waiting = getattr(self, "wake", None) is not None and self.wake.is_set()
        rec = voice.recognizer(self.grammar, 16000, wake=waiting)
        rec.AcceptWaveform((wav * 32767).astype("<i2").tobytes())
        hint = json.loads(rec.FinalResult()).get("text", "").strip()
        from pilot_modes import WAKE

        prefix = WAKE.match(text)
        hint_prefix = WAKE.match(hint)
        if hint_prefix:
            hint = hint[hint_prefix.end() :].strip()
        if (
            waiting
            and hint_prefix
            and hint in {"اسکرول بالا", "اسکرول پایین", "برو بالا", "برو پایین"}
        ):
            if not set(normalize(text).split()) & {
                "نه",
                "نکن",
                "نرو",
                "نمی",
                "نزن",
                "کلیک",
                "تایپ",
            }:
                return "نابو " + hint
        if waiting and hint_prefix and not prefix:
            # Only a positive shape may be rescued by the constrained recognizer.
            mark = parse(hint)
            if (
                mark
                and mark.kind in SHAPES
                and choose(text, hint) == hint
                and "[unk]" not in hint
            ):
                return "نابو " + hint
        if prefix:
            body = text[prefix.end() :].strip()
            if not body:
                return ""
            result = choose(body, hint)
            return "نابو " + result if result else ""
        return choose(text, hint)
