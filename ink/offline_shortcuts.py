"""Bounded Persian wake-word fallback for short accessibility phrases.
Open text and song titles always come from the primary decoder.
"""

import json
import re

SHORTCUTS = {
    "نور کمتر",
    "نور بیشتر",
    "نور عادی",
    "نور صفحه رو کم کن",
    "نور صفحه رو زیاد کن",
    "نور رو زیاد کن",
    "نور رو کم کن",
    "صدا رو کم کن",
    "صدا رو زیاد کن",
    "میوت کن",
    "صدا رو قطع کن",
    "صدا رو وصل کن",
    "بی صدا کن",
    "قطع صدا",
    "کاهش صدا",
    "افزایش صدا",
    "وصل صدا",
    "گزینه یک",
    "گزینه دو",
    "گزینه سه",
    "گزینه چهار",
    "گزینه پنج",
    "توقف",
    "گوش نده",
    "قطع اتصال نابو",
    "مجوزها",
    "موزیک رو قطع کن",
    "لغو انتخاب",
    "فهرست آهنگ ها",
}
# Competing decoys help Vosk reject negatives, drawing and talk.
IGNORE = {
    "میوت نکن",
    "نور صفحه رو کم نکن",
    "نور صفحه رو زیاد نکن",
    "صدا رو قطع نکن",
    "صدا رو وصل نکن",
    "صدا رو زیاد نکن",
    "صدا رو کم نکن",
    "بی صدا نکن",
    "موزیک رو قطع نکن",
    "آهنگ رو پخش کن",
    "آهنگ رو پخش نکن",
    "کلیک کن",
    "کلیک نکن",
    "دایره قرمز بکش",
    "ستاره بکش",
    "یه خورشید بکش",
    "روشن",
    "خاموش",
    "صفحه را ببند",
    "نکن",
    "بس کن",
    "پخش کن",
    "نابو",
    "راهنما",
    "لغو",
}
GRAMMAR = json.dumps(
    ["نابو " + s for s in sorted(SHORTCUTS | IGNORE)]
    + ["نه", "نکن", "صدا", "نابو", "[unk]"],
    ensure_ascii=False,
)


def detect(model, pcm, primary):
    import vosk

    if re.search(
        r"(?:^|\s)(?:نه|نکن|نکنید|نکش|نمیخوام|نمی‌خوام|نذار|نریز|نیست|نگیر|نزن|نمی)(?:\s|$)",
        primary,
    ):
        return ""
    rec = vosk.KaldiRecognizer(model, 16000, GRAMMAR)
    rec.SetWords(True)
    rec.AcceptWaveform(pcm + bytes(8000))
    result = json.loads(rec.FinalResult())
    text = result.get("text", "")
    words = result.get("result", [])
    if (
        not text.startswith("نابو ")
        or text[5:] not in SHORTCUTS
        or len(words) < 2
        or words[0]["conf"] < 0.92
        or words[0]["start"] > 0.8
        or min(w["conf"] for w in words) < 0.60
    ):
        return ""
    return text
