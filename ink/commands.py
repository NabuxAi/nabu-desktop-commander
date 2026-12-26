"""Finite, local drawing language. Nothing here opens or controls another app."""

from dataclasses import dataclass
import re
import unicodedata

COLORS = dict(
    red="#ff505f", blue="#299aff", green="#12dfaf", yellow="#ffcb36", purple="#af81ff", white="#ffffff"
)
COLOR_WORDS = dict(
    red="قرمز سرخ", blue="آبی ابی", green="سبز", yellow="زرد طلایی", purple="بنفش", white="سفید"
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
REMOTE = re.compile(
    r"(circle|box|arrow|line|heart|star|house|sun|flower|tree|smile|alien) "
    r"(red|blue|green|yellow|purple|white) (1000|0|[1-9][0-9]{0,2}) "
    r"(1000|0|[1-9][0-9]{0,2}) (small|medium|large)"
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


def remote(text):
    if text == "clear":
        return Command("clear")
    match = REMOTE.fullmatch(text)
    if match:
        shape, color, x, y, size = match.groups()
        return Command(shape, color, int(x) / 1000, int(y) / 1000, size)


def normalize(text):
    text = unicodedata.normalize("NFKC", text).lower().translate(str.maketrans("يكۀةآ", "یکهها"))
    return " ".join(re.findall(r"[a-z]+|[اأء-غف-ی]+", re.sub("[\u064b-\u065fـ]", "", text)))


def parse(text):
    t = normalize(text)
    words = set(t.split())
    if words.intersection({"نکش", "نکن", "نمیخوام", "نمیخواهم", "نه", "نذار", "don", "not"}):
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

    def find(table):
        return [
            key
            for key, names in table.items()
            if key in words or words.intersection(normalize(names).split())
        ]

    colors, shapes = find(COLOR_WORDS), find(SHAPES)
    if len(colors) > 1 or len(shapes) > 1:
        return None
    cursor = bool(words & {"موس", "ماوس", "نشانگر", "اینجا", "cursor", "here"})
    if (not shapes or shapes == ["line"]) and cursor and "دور" in words:
        shapes = ["circle"]
    if not shapes:
        if colors and (len(words) == 1 or words & {"رنگ", "قلم", "color"}):
            return Command("color", colors[0])
        return None
    left, right = words & {"چپ", "left"}, words & {"راست", "right"}
    up, down = words & {"بالا", "بالای", "top"}, words & {"پایین", "پایینش", "bottom"}
    if (left and right) or (up and down):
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
    )


def vocabulary():
    # The small Persian model can use a limited recognition graph.
    return sorted(
        set(
            normalize(
                " ".join(
                    [
                        *COLOR_WORDS.values(),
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
        for color in COLOR_WORDS.values():
            phrases.append(name + " " + color.split()[0])
    return vocabulary() + phrases
