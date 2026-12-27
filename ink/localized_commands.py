"""Map common local commands to the existing bounded drawing and Pilot actions."""

import re
import unicodedata

KEYS = "stop|clear|undo|open calculator|click|scroll up|scroll down|circle|arrow|box|star|heart|red|blue|green|yellow|purple|white|top|bottom|left|right".split(
    "|"
)
TERMS = {
    "ar": "توقف|امسح الكل|تراجع|افتح الحاسبة|انقر|مرر للأعلى|مرر للأسفل|دائرة|سهم|مربع|نجمة|قلب|أحمر/حمراء|أزرق/زرقاء|أخضر/خضراء|أصفر/صفراء|بنفسجي/بنفسجية|أبيض/بيضاء|أعلى/فوق|أسفل/تحت|يسار|يمين",
    "es": "detente|borrar todo|deshacer|abre la calculadora|haz clic|desplázate arriba|desplázate abajo|círculo|flecha|cuadrado|estrella|corazón|rojo/roja|azul|verde|amarillo/amarilla|morado/morada|blanco/blanca|arriba|abajo|izquierda|derecha",
    "de": "stopp|alles löschen|rückgängig|öffne den taschenrechner|klicken|nach oben scrollen|nach unten scrollen|kreis|pfeil|quadrat|stern|herz|rot/roten/roter/rotes|blau/blauen/blauer/blaues|grün/grünen/grüner/grünes|gelb/gelben/gelber/gelbes|lila|weiß/weißen/weißer/weißes|oben|unten|links|rechts",
    "fr": "arrête|tout effacer|annuler|ouvre la calculatrice|clique|défile vers le haut|défile vers le bas|cercle|flèche|carré|étoile|cœur|rouge|bleu/bleue|vert/verte|jaune|violet/violette|blanc/blanche|haut|bas|gauche|droite",
    "tr": "dur|hepsini sil|geri al|hesap makinesini aç|tıkla|yukarı kaydır|aşağı kaydır|daire|ok|kare|yıldız|kalp|kırmızı|mavi|yeşil|sarı|mor|beyaz|üst/üstte|alt/altta|sol/solda|sağ/sağda",
    "pt": "parar|limpar tudo|desfazer|abrir calculadora|clique|rolar para cima|rolar para baixo|círculo|seta|quadrado|estrela|coração|vermelho/vermelha|azul|verde|amarelo/amarela|roxo/roxa|branco/branca|cima|baixo|esquerda|direita",
    "it": "fermati|cancella tutto|annulla|apri la calcolatrice|clicca|scorri su|scorri giù|cerchio|freccia|quadrato|stella|cuore|rosso/rossa|blu|verde|giallo/gialla|viola|bianco/bianca|alto|basso|sinistra|destra",
    "ru": "стоп|очистить всё|отменить|открой калькулятор|нажми|прокрути вверх|прокрути вниз|круг|стрелка/стрелку|квадрат|звезда/звезду|сердце|красный/красную/красное|синий/синюю/синее|зелёный/зелёную/зелёное|жёлтый/жёлтую/жёлтое|фиолетовый/фиолетовую/фиолетовое|белый/белую/белое|сверху|снизу|слева|справа",
    "zh": "停止|清空|撤销|打开计算器|点击|向上滚动|向下滚动|圆形/圆圈/圆|箭头|方框/正方形|星星/五角星|爱心|红|蓝|绿|黄|紫|白|上|下|左|右",
    "ja": "停止|すべて消す|元に戻す|電卓を開いて|クリック|上にスクロール|下にスクロール|円/丸|矢印|四角|星|ハート|赤|青|緑|黄|紫|白|上|下|左|右",
    "ko": "정지|모두 지우기|실행 취소|계산기 열기|클릭|위로 스크롤|아래로 스크롤|원|화살표|사각형|별|하트|빨간/빨강|파란/파랑|초록|노란|보라|흰|위|아래|왼쪽|오른쪽",
    "hi": "रुको|सब मिटाओ|पूर्ववत करें|कैलकुलेटर खोलो|क्लिक करो|ऊपर स्क्रॉल करो|नीचे स्क्रॉल करो|गोला/वृत्त|तीर|वर्ग|तारा|दिल|लाल|नीला/नीली|हरा/हरी|पीला/पीली|बैंगनी|सफेद|ऊपर|नीचे|बाएँ/बाएं|दाएँ/दाएं",
}
NEGATIVE = {
    "en": "not|don't|don’t|never|no",
    "fa": r"نکن|نکش|نمی[\s\u200c]*خواه?م|نه|نذار|نزن",
    "ar": "لا|ليس",
    "de": "nicht|kein|keine|keinen",
    "es": "no",
    "pt": "não",
    "fr": "pas|ne",
    "ru": "не",
    "it": "non",
    "hi": "नहीं|मत",
    "tr": "çizme|açma",
    "zh": "不要|别",
    "ja": "ないで",
    "ko": "하지 마|마세요",
}


def clean(text):
    return " ".join(
        unicodedata.normalize("NFKC", text)
        .casefold()
        .strip(" .?!,؟!،؛:。！？।")
        .split()
    )


def adapt(text, lang):
    raw = text.strip(" .?!,؟!،؛:。！？।")
    t = clean(raw)
    if t.startswith(("type ", "تایپ کن ", "بنویس ")):
        return raw
    if lang in ("zh", "ja", "ko"):
        if any(x in t for x in NEGATIVE[lang].split("|")):
            return ""
    elif re.search(r"(?<!\w)(" + NEGATIVE.get(lang, "not") + r")(?!\w)", t):
        return ""
    if lang in ("en", "fa"):
        if t in ("stop listening", "microphone off", "mute microphone"):
            return "stop"
        if t in ("open the calculator", "launch calculator"):
            return "open calculator"
        if t in ("clear the screen", "clear all drawings", "clear the board"):
            return "clear"
        if t in ("click here", "left click"):
            return "click"
        return raw
    if lang == "ar":
        t = re.sub(r"[\u064b-\u065fـ]", "", t)
    terms = TERMS.get(lang, "").split("|")
    if len(terms) != len(KEYS):
        return raw
    for i in range(7):
        if t in terms[i].split("/"):
            return KEYS[i]
    if lang == "ar":
        t = re.sub(r"(?<!\w)ال", "", t)

    def hit(word):
        if lang in ("zh", "ja", "ko"):
            return word in t
        return re.search(r"(?<!\w)" + re.escape(word) + r"(?!\w)", t) is not None

    found = [
        KEYS[i] for i in range(7, len(KEYS)) if any(hit(w) for w in terms[i].split("/"))
    ]
    if sum(x in KEYS[7:12] for x in found) == 1:
        return " ".join(found)
    return raw
