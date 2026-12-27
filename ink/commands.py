"""Finite, local drawing language. Nothing here opens or controls another app."""

from dataclasses import dataclass, replace
import re
import unicodedata

COLORS = dict(
    red="#ff505f",
    blue="#299aff",
    green="#12dfaf",
    yellow="#ffcb36",
    purple="#af81ff",
    white="#ffffff",
    orange="#ff9238",
    pink="#ff78c7",
    teal="#22c4dc",
    black="#151520",
    brown="#965c3d",
    gray="#9da6ba",
)
COLOR_WORDS = dict(
    red="قرمز سرخ",
    blue="آبی ابی",
    green="سبز",
    yellow="زرد طلایی",
    purple="بنفش",
    white="سفید",
    orange="نارنجی",
    pink="صورتی",
    teal="فیروزه cyan",
    black="سیاه مشکی",
    brown="قهوه",
    gray="خاکستری طوسی توسی grey",
)
SHAPES = dict(
    circle="دایره دایر حلقه",
    box="مربع کادر مستطیل قاب چهارگوش",
    arrow="فلش فِلش پیکان تیر",
    line="خط زیرخط",
    heart="قلب دل",
    star="ستاره",
    house="خانه خونه",
    sun="خورشید آفتاب",
    flower="گل",
    tree="درخت",
    smile="لبخند خنده صورت شکلک",
    alien="فضایی فرازمینی",
)
QUICK_COLORS = ("red", "blue", "green", "yellow", "purple", "white")
WIRE_COLOR = "(" + "|".join(COLORS) + ")"
REMOTE = re.compile(
    r"(circle|box|arrow|line|heart|star|house|sun|flower|tree|smile|alien) "
    + WIRE_COLOR
    + r" (1000|0|[1-9][0-9]{0,2}) "
    r"(1000|0|[1-9][0-9]{0,2}) (small|medium|large)(?: " + WIRE_COLOR + r")?"
)
SIZES = {"small": 0.09, "medium": 0.18, "large": 0.31}


@dataclass(frozen=True)
class Command:
    kind: str
    color: str = ""
    x: float = 0.5
    y: float = 0.5
    size: str = "medium"
    cursor: bool = False
    target: str = ""
    paint: str = ""
    many: bool = False
    opacity: int = 0
    fill_color: str = ""
    relative: bool = False
    ordinal: int = 0
    origin: str = ""
    gradient: bool = False
    part: str = ""


def remote(text):
    if text == "clear":
        return Command("clear")
    match = REMOTE.fullmatch(text)
    if match:
        shape, color, x, y, size, fill = match.groups()
        if fill and shape in ("line", "arrow"):
            return None
        return Command(
            shape, color, int(x) / 1000, int(y) / 1000, size, fill_color=fill or ""
        )


def normalize(text):
    text = (
        unicodedata.normalize("NFKC", text)
        .lower()
        .translate(str.maketrans("يكۀةآ", "یکهها"))
    )
    return " ".join(
        re.findall(r"[a-z]+|[اأء-غف-ی]+", re.sub("[\u064b-\u065fـ]", "", text))
    )


PAINT_WORDS = set(
    "رنگش رنگشو پرش پرشون رنگشون داخلش توش داخلشو توشو دورش دورشو رنگامیزی رنگشونم پرشونم fill recolor recolour unfill paint repaint outline توخالی توپر filled solid hollow".split()
)
EDIT_VERBS = set(
    "کن بکن کنید بده عوض بردار پاک امیزی بزن بمال بریز بذار بزار بشه بکنش تغییر کنش".split()
)
REFERENCE = set(
    "شکل شکلش شکلو اینو این اون اونو همشو همشون داخلش توش داخلشو توشو رنگش رنگشو پرش پرشون رنگشون همه دورش دورشو حاشیه shape it them this that all drawing stroke".split()
)
CONTOUR = set(
    "دور حاشیه حاشیش حاشیهش دورش دورشو لبه کادرش outline border stroke".split()
)
NEW = set("بکش بکشید رسم بساز بکشیم draw create add".split())
LAST = set("اخرین اخری قبلی last latest previous".split())
NEGATED = set(
    "نکش نکن نمیخوام نمیخواهم نه نذار don not نکنید نکشید نزن نریز نگذار نمی نباشه نکنش نشه نخواه never no".split()
)


def paint_intent(t):
    words = set(t.split())
    return bool(
        words & PAINT_WORDS
        or (words & {"رنگ", "رنگی", "پر", "داخل"} and words & EDIT_VERBS)
        or (
            words & {"color", "colour", "make", "change"}
            and words
            & {
                "the",
                "it",
                "last",
                "all",
                "this",
                "that",
                "inside",
                "border",
                "stroke",
                "them",
                "my",
                "each",
            }
        )
    )


def paint_request(t, words, target, color, cursor, x, y):
    """Resolve edits separately from drawing. False means this is not an edit."""
    latest = bool(words & LAST)
    many = bool(words & set("همه همشو تمام همگی همشون all each every both".split()))
    reference = bool(
        latest
        or cursor
        or any(words & keys for keys in ORDINALS.values())
        or words & (REFERENCE | PRONOUN)
        or aliases(words, PARTS)
        or aliases(words, ART)
    )
    implicit = (
        color
        and (target or reference)
        and (
            latest
            or words
            & (
                EDIT_VERBS
                | {
                    "make",
                    "turn",
                    "change",
                    "paint",
                    "colour",
                    "color",
                    "fill",
                    "border",
                    "stroke",
                }
            )
        )
    )
    erase = bool(
        words & {"توخالی", "unfill", "hollow"}
        or re.search(r"\bبی رنگ\b", t)
        or (
            words
            & set(
                "رنگ داخل داخلش داخلشو توش توشو رنگشو رنگش fill filling color".split()
            )
            and words & set("پاک حذف بردار خالی remove clear erase".split())
        )
    )
    if words & NEW:
        return False
    if (
        target
        and words & {"filled", "solid", "توپر", "hollow", "توخالی"}
        and not (
            latest
            or words & EDIT_VERBS
            or words
            & {
                "make",
                "turn",
                "change",
                "fill",
                "color",
                "colour",
                "paint",
                "رنگ",
                "دورش",
                "داخلش",
            }
        )
    ):
        return False
    if not (paint_intent(t) or implicit or erase):
        return None if latest else False
    if (
        words & {"قلم", "مداد", "pen", "brush"}
        and not target
        and not latest
        and not erase
    ):
        return Command("color", color) if color else None
    if (
        not target
        and not reference
        and t
        not in {
            "رنگ کن",
            "پر کن",
            "رنگ بزن",
            "fill",
            "unfill",
            "رنگ رو پاک کن",
            "رنگ را پاک کن",
        }
    ):
        return None
    mode = "erase" if erase else "stroke" if words & CONTOUR else "fill"
    return Command(
        "paint",
        color,
        x,
        y,
        cursor=cursor,
        target=target,
        paint=mode,
        many=many,
        opacity=coverage(words),
    )


def coverage(words):
    if words & {"شفاف", "نیمه", "transparent", "translucent", "lightly"}:
        return 45
    if words & {"مات", "solid", "توپر", "کامل", "کاملا"}:
        return 100
    return 0


PARTS = {
    "sky": "اسمان اسمون sky",
    "water": "دریاچه اب دریا lake water",
    "mountain": "کوه کوهستان کوهها mountains mountain",
    "roof": "سقف شیروانی roof",
    "window": "پنجره پنجرهها windows window",
    "wing": "بال بالها wings wing",
    "petal": "گلبرگ گلبرگها petals petal",
    "leaf": "برگ برگها leaves leaf",
    "body": "بدنه body hull",
    "dome": "گنبد شیشه dome",
    "beam": "پرتو نور beam",
    "planet": "سیاره planet",
    "forest": "جنگل forest",
}
ART = {
    "alpine": "منظره طبیعت غروب کلبه کوهستان دریاچه landscape sunset scenery alpine",
    "saucer": "بشقاب سفینه فضاپیما فضا ufo spaceship saucer",
    "garden": "پروانه باغچه باغ butterfly garden",
}
ORDINALS = {
    1: {"اول", "اولین", "اولی", "first"},
    2: {"دوم", "دومی", "دومین", "second"},
    3: {"سوم", "سومی", "سومین", "third"},
}
PRONOUN = set(
    "سمتش طرفش بهش براش روش همون خودش خودشون اون اونو اینو توش داخلش توشو داخلشو دورش دورشو رنگش رنگشو پرش رنگشون قبلیش it this that there its".split()
)
GRADIENT = {"طیفی", "گرادیان", "گرادینت", "گرادیانی", "gradient", "shaded", "براق"}


def aliases(words, table):
    return [
        key
        for key, names in table.items()
        if key in words or words.intersection(normalize(names).split())
    ]


def contextual(t, words, colors, shapes):
    """Read the object and its modifiers before testing ordinary shape names."""
    art = aliases(words, ART)
    parts = aliases(words, PARTS)
    vivid = words & {
        "حرفه",
        "زیبا",
        "واقعی",
        "کارتونی",
        "هنری",
        "پیشرفته",
        "حرفهای",
        "professional",
        "detailed",
        "illustration",
        "صحنه",
        "تابلو",
    }
    if (
        words
        & {
            "باغ",
            "جنگل",
            "کوه",
            "کوهستان",
            "دریاچه",
            "کلبه",
            "منظره",
            "غروب",
            "مناظر",
            "mountains",
        }
        and "garden" not in art
    ):
        art = ["alpine"]
    if not art and vivid:
        if "alien" in shapes:
            art = ["saucer"]
        elif "flower" in shapes:
            art = ["garden"]
        elif set(shapes) & {"house", "sun", "tree"}:
            art = ["alpine"]
        elif not shapes and words & {"نقاشی", "تصویر", "illustration", "painting"}:
            art = ["alpine"]
    ordinal = next((i for i, keys in ORDINALS.items() if words & keys), 0)
    target = ""
    part = ""
    color = colors[0] if len(colors) == 1 else ""
    relative = bool(words & PRONOUN and not words & LAST)
    pointing = "arrow" in shapes and bool(
        words
        & {
            "سمتش",
            "طرفش",
            "بهش",
            "براش",
            "روش",
            "toward",
            "towards",
            "pointing",
            "to",
            "at",
            "به",
            "طرف",
            "روبه",
            "فلشمو",
            "بالاش",
            "اون",
            "همون",
            "it",
            "اونجا",
        }
        or ("سمت" in words and not words & {"چپ", "راست", "بالا", "پایین"})
    )
    if "point" in words and ("at" in words or "to" in words):
        pointing = True
    if pointing and words & {"چپ", "left"} and words & {"راست", "right"}:
        return None
    if pointing and not (paint_intent(t) and not words & NEW):
        rest = [k for k in shapes if k != "arrow"]
        origin = ""
        if "از" in words or "from" in words:
            bits = re.split(r"\s+(?:به|تا|to|towards|toward)\s+", t, maxsplit=1)
            if len(bits) == 2:
                src = aliases(set(bits[0].split()), SHAPES)
                src = [n for n in src if n != "arrow"]
                if len(src) == 1:
                    origin = src[0]
                rest = [
                    n for n in aliases(set(bits[1].split()), SHAPES) if n != "arrow"
                ]
        if len(rest) > 1 or len(colors) > 1:
            return None
        target = rest[0] if rest else (art[0] if art and not parts else "")
        if parts:
            part = parts[0]
        if not (
            target
            or part
            or relative
            or ordinal
            or words & (LAST | REFERENCE | {"سمتش", "طرفش", "خودش", "بالاش"})
        ):
            return False
        side_x = (
            0.2 if words & {"چپ", "left"} else 0.8 if words & {"راست", "right"} else 0.5
        )
        side_y = (
            0.2
            if words & {"بالا", "top"}
            else 0.8
            if words & {"پایین", "bottom"}
            else 0.5
        )
        return Command(
            "point",
            color,
            side_x,
            side_y,
            target=target,
            part=part,
            relative=not (target or part or ordinal or words & LAST),
            ordinal=ordinal,
            origin=origin,
        )
    if words & {"انتخاب", "select", "نشونم", "highlight"} and not words & NEW:
        if len(shapes) == 1 or parts or art or ordinal:
            return Command(
                "focus",
                x=0.2
                if words & {"چپ", "left"}
                else 0.8
                if words & {"راست", "right"}
                else 0.5,
                y=0.2
                if words & {"بالا", "top"}
                else 0.8
                if words & {"پایین", "bottom"}
                else 0.5,
                target=shapes[0] if shapes else art[0] if art else "",
                part=parts[0] if parts else "",
                ordinal=ordinal,
            )
    if (
        art
        and not (paint_intent(t) or words & EDIT_VERBS or words & LAST)
        and (
            words & NEW or vivid or words & {"نقاشی", "illustration"} or len(words) <= 2
        )
    ):
        return Command(
            "art",
            color,
            target=art[0],
            size="small"
            if words & {"small", "کوچک", "کوچیک"}
            else "large"
            if words & {"بزرگ", "large", "big"}
            else "medium",
            x=0.2
            if words & {"چپ", "left"}
            else 0.8
            if words & {"راست", "right"}
            else 0.5,
        )
    return False


def parse(text):
    t = normalize(text)
    t = re.sub(
        r"\b(سبز|قرمز|ابی|صورتی|نارنجی|بنفش|زرد|فیروزه|مشکی|سفید|سیاه)\s?ش\b",
        r"\1 رنگش",
        t,
    )
    t = (
        t.replace("به سمت ش", "به سمتش")
        .replace("فلشو", "فلش")
        .replace("به طرف ش", "به طرفش")
    )
    t = re.sub(
        r"\b(ستاره|دایره|مربع|مثلث|خانه|خونه|فلش|قلب|درخت|خورشید|گل|کادر|مستطیل|شکل|خط)(?:هاشون|های|ها|هارو|رو|ی)\b",
        r"\1",
        t,
    )
    t = re.sub(
        r"\b(circles|stars|arrows|lines|hearts|houses|suns|flowers|trees|smiles|aliens|squares|rectangles|shapes)\b",
        lambda m: m[1][:-1],
        t,
    )
    t = re.sub(r"\b(boxes|square|rectangle)\b", "box", t)
    t = re.sub(r"\b(قهوه|فیروزه)ای\b", r"\1", t)
    t = re.sub(r"\bتو (پر|خالی)\b", r"تو\1", t)
    t = (
        t.replace("هر دو", "همه")
        .replace("رنگشون کن", "همه رو رنگ کن")
        .replace("پرشون کن", "همه رو پر کن")
    )
    words = set(t.split())
    # normalize() turns a Persian half-space into a word separator.
    if re.search(r"\bنمی ?خواه?م\b", t) or words & NEGATED:
        return None
    if t in ("گوش نده", "دیگه گوش نده", "میکروفون خاموش", "بس کن", "stop", "توقف"):
        return Command("stop")
    if t in (
        "پاک کن",
        "همه رو پاک کن",
        "همه را پاک کن",
        "صفحه رو پاک کن",
        "پاکسازی",
        "پاک سازی",
        "پاک کردن صفحه",
        "همشو پاک کن",
        "پاکش کن",
        "پاک کن همه رو",
        "clear",
        "clear all",
    ):
        return Command("clear")
    if t in ("برگرد", "برگردون", "قبلی", "اخری رو پاک کن", "یکی برگرد", "undo"):
        return Command("undo")
    if t in ("دوباره", "redo"):
        return Command("redo")
    if t in ("قلم", "مداد", "قلم روشن", "نقاشی", "pen"):
        return Command("pen")
    if t in ("موس", "ماوس", "قلم خاموش", "پایان نقاشی", "pointer"):
        return Command("pointer")

    colors, shapes = aliases(words, COLOR_WORDS), aliases(words, SHAPES)
    special = contextual(t, words, colors, shapes)
    if special is not False:
        return special
    parts = aliases(words, PARTS)
    art = aliases(words, ART)
    if len(parts) > 1 and not words & NEW:
        return None
    if len(colors) > 1 or len(shapes) > 1:
        return None
    cursor = bool(words & {"موس", "ماوس", "نشانگر", "اینجا", "cursor", "here"})
    if (not shapes or shapes == ["line"]) and cursor and "دور" in words:
        shapes = ["circle"]
    left, right = words & {"چپ", "left"}, words & {"راست", "right"}
    up, down = words & {"بالا", "بالای", "top"}, words & {"پایین", "پایینش", "bottom"}
    if (left and right) or (up and down):
        return None
    target = shapes[0] if shapes else ""
    color = colors[0] if colors else ""
    x = 0.2 if left else 0.8 if right else 0.5
    y = 0.2 if up else 0.8 if down else 0.5
    edit = paint_request(t, words, target, color, cursor, x, y)
    if edit is not False:
        if edit is None:
            return None
        part = parts[0] if parts else ""
        return replace(
            edit,
            ordinal=next((i for i, keys in ORDINALS.items() if words & keys), 0),
            relative=bool(
                not (target or part or words & LAST or art) and words & PRONOUN
            ),
            gradient=bool(words & GRADIENT),
            part=part,
            target=target or (art[0] if art and not part else ""),
        )
    if parts or art:
        if color and words & EDIT_VERBS:
            return Command(
                "paint",
                color,
                paint="fill",
                part=parts[0] if parts else "",
                target=art[0] if art and not parts else "",
                gradient=bool(words & GRADIENT),
            )
        if art or not target:
            return None
    filled = bool(
        words & GRADIENT
        or words & {"حرفه", "professional"}
        or words & {"filled", "solid", "توپر"}
        or (words & NEW and words & {"fill", "پر", "رنگی", "filled"})
    )
    if not shapes:
        if colors and (
            len(words) == 1 or words & {"رنگ", "قلم", "color", "colour", "pen"}
        ):
            return Command("color", color)
        return None
    size = (
        "large"
        if words & {"بزرگ", "گنده", "بزرگه", "large", "big"}
        else ("small" if words & {"کوچک", "کوچیک", "ریز", "small"} else "medium")
    )
    return Command(
        shapes[0],
        colors[0] if colors else "",
        0.2 if left else 0.8 if right else 0.5,
        0.2 if up else 0.8 if down else 0.5,
        size,
        cursor,
        paint="fill" if filled else "",
        opacity=coverage(words),
        gradient=bool(words & GRADIENT or words & {"حرفه", "professional"}),
    )


def vocabulary():
    # The small Persian model can use a limited recognition graph.
    return sorted(
        set(
            normalize(
                " ".join(
                    [
                        *(COLOR_WORDS[key] for key in QUICK_COLORS),
                        *SHAPES.values(),
                        "بالا بالای پایین چپ راست سمت وسط مرکز گوشه صفحه دور موس ماوس نشانگر اینجا",
                        "یه یک برام لطفا من روی بکش بزار بذار رسم کن بکن بده بکشید نقاشی",
                        "بزرگ بزرگه کوچیک کوچک گنده ریز پاک پاکش همه همشو اخرین اخری یکی",
                        "برگرد برگردون دوباره مداد قلم روشن خاموش رنگ پایان توقف دیگه گوش نده",
                        "میکروفون بس نکش نکن نه نذار نمیخوام",
                    ]
                )
            ).split()
        )
        | {"آبی", "آفتاب", "آخری", "[unk]"}
    )


def grammar():
    phrases = [
        "یک آدم فضایی بکش",
        "آدم فضایی",
        "پاک کن",
        "همه رو پاک کن",
        "همه را پاک کن",
        "صفحه رو پاک کن",
        "پاکسازی",
        "پاک سازی",
        "پاک کردن صفحه",
        "همشو پاک کن",
        "برگرد",
        "قلم روشن",
        "قلم خاموش",
        "گوش نده",
        "میکروفون خاموش",
        "دور موس",
        "دور ماوس",
        "بالا سمت راست",
        "بالا سمت چپ",
        "پایین سمت چپ",
        "پایین سمت راست",
        "خط بکش",
    ]
    for shape in SHAPES.values():
        name = shape.split()[0]
        phrases.extend([name + " بکش", "یک " + name, "یه " + name])
        for key in QUICK_COLORS:
            color = COLOR_WORDS[key]
            phrases.append(name + " " + color.split()[0])
    return vocabulary() + phrases


def paint_grammar():
    # Keep this grammar independent so short drawing requests retain their priors.
    forms = [
        "داخلش رو رنگ کن",
        "رنگش کن",
        "رنگشو پاک کن",
        "پرش کن",
        "رنگ بزن",
        "پر کن",
        "رنگ نکن",
        "همه رو رنگ کن",
        "رنگش رو عوض کن",
        "داخلش رو خالی کن",
        "نابو",
        "نه",
        "نکن",
        "بکش",
        "نکش",
        "[unk]",
    ]
    for name in ["شکل"] + [s.split()[0] for s in SHAPES.values()]:
        forms.extend(
            [
                "آخرین " + name + " رو رنگ کن",
                name + " رو رنگ کن",
                "داخل " + name + " رو رنگ کن",
                "فقط دور " + name + " رو رنگ کن",
                "همه " + name + " ها رو رنگ کن",
            ]
        )
    for value in COLOR_WORDS.values():
        color = value.split()[0]
        forms.extend(
            [
                color + " کن",
                "رو " + color + " کن",
                "رو " + color + " رنگ کن",
                "داخلش رو " + color + " کن",
            ]
        )
    forms.extend(
        [
            "داخلش رو",
            "رنگش",
            "آخری",
            "رنگ کن",
            "آخری رو رنگ کن",
            "رو رنگ نکن",
            "رو پاک کن",
        ]
    )
    return forms


def context_grammar():
    return grammar() + [
        "حالا فلش بکش به سمتش",
        "یه فلش بکش به سمتش",
        "حالا یک فلش بکش به سمتش",
        "به سمتش فلش بکش",
        "نابو فلش بکش به سمتش",
        "به سمتش",
        "به سمت",
        "طرفش",
        "بهش",
        "به طرف",
        "ستاره",
        "آخری",
        "فلش بکش سمتش",
        "پیکان بکش به سمتش",
        "یک منظره بکش",
        "یه منظره بکش",
        "منظره بکش",
        "پروانه بکش",
        "سفینه بکش",
        "آسمون رو بنفش کن",
        "کوهستان بکش",
        "نقاشی حرفه ای بکش",
        "کلبه بکش",
        "یه پروانه بکش",
        "یه سفینه بکش",
        "یه دایره قرمز بکش",
        "یه ستاره قرمز بکش",
        "فلش آبی",
        "یه فلش آبی بکش",
        "فلش بکش",
        "پیکان بکش",
        "سمت راست",
        "سمت چپ",
        "[unk]",
        "نه",
        "نکش",
        "نکن",
    ]
