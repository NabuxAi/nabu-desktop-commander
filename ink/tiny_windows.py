"""Offline native TinyASR multilingual C API. Only decode a bounded utterance at a time."""

import ctypes as c
import gzip
import json
import os
from pathlib import Path
import weakref

import numpy as np
import models
from commands import (
    normalize,
    parse,
    SHAPES,
    paint_intent,
    paint_grammar,
    context_grammar,
    NEGATED,
    LAST,
)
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
    if paint_intent(normalize(text)) or (primary and primary.kind == "paint"):
        return text
    if hint and hint.kind == "paint" and "[unk]" not in constrained:
        if (not primary or primary.kind == hint.target) and not set(
            normalize(text).split()
        ) & {"بکش", "رسم", "بساز"}:
            return constrained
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


def refine_paint(text, ordinary, candidate):
    # A constrained decode is only a hint for a reversible local edit.
    # Require a corroborated edit cue and agreement about the shape.
    heard = normalize(text + " " + ordinary).split()
    words = set(heard)
    if words & (
        NEGATED
        | {
            "بکش",
            "بکشید",
            "رسم",
            "تایپ",
            "کلیک",
            "باز",
            "پاکسازی",
            "کروم",
            "اسکرول",
            "توقف",
        }
    ):
        return ordinary
    if "[unk]" in candidate or set(normalize(candidate).split()) & NEGATED:
        return ordinary
    base = parse(text)
    if base and base.kind not in SHAPES:
        return ordinary
    proposed = normalize(candidate)
    tokens = proposed.split()
    # In casual Persian Vosk sometimes emits a second object marker after «رنگ».
    if len(tokens) >= 4 and tokens[-2:] == ["رنگ", "رو"] and words & LAST:
        candidate = candidate.rsplit(" ", 1)[0] + " کن"
    edit = parse(candidate)
    if not edit or edit.kind != "paint" or not edit.target:
        return ordinary
    if not (set(tokens) & words & (LAST | {"داخل", "دور", "رنگ"})):
        return ordinary
    corroborated = False
    for transcript in (text, ordinary):
        known = parse(transcript)
        if known and known.kind in SHAPES and known.kind != edit.target:
            return ordinary
        for n in SHAPES[edit.target].split():
            if normalize(n) in normalize(transcript).split():
                corroborated = True
    if not corroborated:
        return ordinary
    return candidate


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


class ContextDecoder(Whisper):
    """Use the same bounded utterances and contextual Persian hints on both desktops."""

    def load_grammar(self):
        self.grammar = None
        import voice

        if self.code == "fa" and (voice.MODEL / "am/final.mdl").is_file():
            try:
                import vosk

                vosk.SetLogLevel(-1)
                self.grammar = vosk.Model(str(voice.MODEL))
            except (ImportError, RuntimeError, OSError):
                pass

    def transcribe(self, wav):
        # Bounded gain helps a quiet headset. Keep the samples in memory only.
        peak = float(np.max(np.abs(wav)))
        if peak < 0.012:
            return ""
        wav = wav * min(5.0, 0.9 / peak)
        text = self.decode(wav)
        # Never allow the constrained drawing grammar to replace a media command.
        from pilot_modes import wake_command
        from voice_hud import media_request,phrase
        clean=wake_command(text) or text
        if media_request(clean) or phrase(clean) in {"stop","توقف","مجوزها","گزینه یک","گزینه دو","گزینه سه","قطع اتصال نابو"}:
            return text
        if self.grammar is None or len(wav) > 16000 * 7:
            return text
        import voice

        waiting = getattr(self, "wake", None) is not None and self.wake.is_set()
        if waiting and getattr(self, "use_shortcuts",False):
            from offline_shortcuts import detect
            matched = detect(self.grammar,(wav * 32767).astype("<i2").tobytes(),text)
            if matched:
                return matched
        rec = voice.recognizer(self.grammar, 16000, wake=waiting)
        pcm = (wav * 32767).astype("<i2").tobytes()
        rec.AcceptWaveform(pcm)
        hint = json.loads(rec.FinalResult()).get("text", "").strip()
        from pilot_modes import WAKE

        prefix = WAKE.match(text)
        hint_prefix = WAKE.match(hint)
        if hint_prefix:
            hint = hint[hint_prefix.end() :].strip()
        primary = parse(text)
        ordinary = parse(hint)
        heard = set(normalize(text + " " + hint).split())
        # Context decoding can only propose reversible arrows or local illustrations.
        if (
            (not primary or primary.kind == "arrow")
            and (not ordinary or ordinary.kind in SHAPES)
            and not heard
            & (
                NEGATED
                | {
                    "پاک",
                    "برگرد",
                    "کروم",
                    "تایپ",
                    "کلیک",
                    "بنویس",
                    "باز",
                    "اجرا",
                    "اسکرول",
                    "توقف",
                    "رنگ",
                    "کنترل",
                    "ببند",
                    "chrome",
                    "type",
                    "open",
                }
            )
        ):
            import vosk

            context = vosk.KaldiRecognizer(
                self.grammar, 16000, json.dumps(context_grammar(), ensure_ascii=False)
            )
            context.AcceptWaveform(pcm)
            candidate = json.loads(context.FinalResult()).get("text", "").strip()
            wake_context = WAKE.match(candidate)
            if wake_context:
                candidate = candidate[wake_context.end() :].strip()
            result = parse(candidate)
            if (
                result
                and result.kind in ("point", "art")
                and "[unk]" not in candidate
                and "بکش" in candidate
                and (not waiting or prefix or hint_prefix)
            ):
                if result.kind == "art" or set(normalize(candidate).split()) & {
                    "سمتش",
                    "طرفش",
                    "بهش",
                    "به",
                }:
                    return ("نابو " if prefix or hint_prefix else "") + candidate
        # Do not let the richer editing vocabulary compete with short draw phrases.
        if set(normalize(text + " " + hint).split()) & (
            LAST | {"داخل", "دور", "رنگ"}
        ) and not paint_intent(normalize(text)):
            import vosk

            paint = vosk.KaldiRecognizer(
                self.grammar, 16000, json.dumps(paint_grammar(), ensure_ascii=False)
            )
            paint.AcceptWaveform(pcm)
            candidate = json.loads(paint.FinalResult()).get("text", "").strip()
            paint_wake = WAKE.match(candidate)
            if paint_wake:
                candidate = candidate[paint_wake.end() :].strip()
            if not waiting or prefix or hint_prefix:
                hint = refine_paint(text, hint, candidate)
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
                and (mark.kind in SHAPES or mark.kind == "paint")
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


class TinyWindows(ContextDecoder):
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
        self.load_grammar()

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


class TinyPersian(ContextDecoder):
    """Use the public Python binding on Mac. Keep PCM in memory."""

    def __init__(self, engine):
        self.code = "fa"
        self.engine = engine
        self.load_grammar()

    def decode(self, wav):
        from tinyasr import Commit
        from speech import words

        pcm = (wav * 32767).astype("<i2").tobytes()
        result = []
        with self.engine.stream(language=self.code) as stream:
            for i in range(0, len(pcm), 16000):
                for event in stream.push(pcm[i : i + 16000]):
                    if isinstance(event, Commit):
                        result.append(words(event.words))
            for event in stream.finish():
                if isinstance(event, Commit):
                    result.append(words(event.words))
        return " ".join(result).strip(" .؟!،؛:,")
