"""Short Windows microphone-ready earcon. No external assets or network."""

from functools import lru_cache
from io import BytesIO
import math
import struct
import sys
import wave

import desktop_locale as loc

WINDOWS = sys.platform == "win32"


def enabled():
    return WINDOWS and loc.prefs().value("micReadySound", True, type=bool)


@lru_cache(maxsize=1)
def sound():
    """Return a soft rising, single chirp as a 16-bit mono WAV."""
    rate = 44100
    n = round(rate * 0.18)
    pcm = bytearray(n * 2)
    for i in range(n):
        t = i / rate
        x = i / (n - 1)
        attack = math.sin(math.pi * 0.5 * min(1, t / 0.009)) ** 2
        decay = math.cos(x * math.pi / 2) ** 2
        # A single continuous sweep, with a quieter second harmonic.
        phase = math.tau * (1050 * t - 410 * 0.043 * (1 - math.exp(-t / 0.043)))
        sample = 10700 * attack * decay * (math.sin(phase) + 0.10 * math.sin(2 * phase))
        struct.pack_into("<h", pcm, i * 2, round(sample))
    buffer = BytesIO()
    with wave.open(buffer, "wb") as stream:
        stream.setparams((1, 2, rate, n, "NONE", "not compressed"))
        stream.writeframes(pcm)
    return buffer.getvalue()


def play():
    """Only called on the voice worker, never on the UI or PortAudio callback."""
    try:
        import winsound
    except ImportError:
        return False
    try:
        winsound.PlaySound(sound(), winsound.SND_MEMORY | winsound.SND_NODEFAULT)
        return True
    except (RuntimeError, OSError):
        try:
            winsound.MessageBeep(winsound.MB_OK)
            return True
        except (RuntimeError, OSError):
            # No usable output must not break working speech recognition.
            return False
