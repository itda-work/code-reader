"""Guess the Hangul fallback font of a screenshot by template matching.

Renders common syllables with each candidate font (FreeType via Pillow) at the
given pixel size and finds the best normalised cross-correlation inside the
Hangul rows of the image. Higher mean score = closer shape.

Usage: hangul_font_guess.py IMAGE X0 X1 BASELINE0 LINE_PITCH ROWS [SIZE_PX]
"""
import json
import os
import sys
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw, ImageFont

sys.path.insert(0, str(Path(__file__).parent))
from measure_lib import load_ink  # noqa: E402

SYLLABLES = "다이는한의가에고서을를지하기"
HOME = os.path.expanduser("~")
CANDIDATES = {
    "Apple SD Gothic Neo": ("/System/Library/Fonts/AppleSDGothicNeo.ttc", 0),
    "AppleGothic": ("/System/Library/Fonts/Supplemental/AppleGothic.ttf", 0),
    "AppleMyungjo": ("/System/Library/Fonts/Supplemental/AppleMyungjo.ttf", 0),
    "Pretendard": (f"{HOME}/Library/Fonts/Pretendard-Regular.otf", 0),
    "D2Coding": (f"{HOME}/Library/Fonts/D2Coding-Ver1.3.3-20260725.ttc", 0),
}


def render(font, ch, size):
    im = Image.new("L", (size * 2, size * 2), 0)
    ImageDraw.Draw(im).text((size // 2, size // 2), ch, font=font, fill=255)
    a = np.asarray(im, dtype=np.float64) / 255
    ys, xs = np.where(a > 0.05)
    return a[ys.min():ys.max() + 1, xs.min():xs.max() + 1]


def ncc_max(strip, tpl):
    th, tw = tpl.shape
    t = (tpl - tpl.mean()) / (tpl.std() + 1e-9)
    best = -1
    H, W = strip.shape
    for y in range(0, H - th + 1):
        for x in range(0, W - tw + 1):
            win = strip[y:y + th, x:x + tw]
            sd = win.std()
            if sd < 0.05:
                continue
            v = ((win - win.mean()) * t).sum() / (sd * th * tw)
            if v > best:
                best = v
    return best


def main():
    img, x0, x1, b0, lp, rows = sys.argv[1:7]
    size = int(sys.argv[7]) if len(sys.argv) > 7 else 16
    x0, x1, b0, lp = int(x0), int(x1), float(b0), float(lp)
    _, ink, _ = load_ink(img)
    strips = []
    for r in [int(v) for v in rows.split(",")]:
        b = b0 + r * lp
        strips.append(ink[int(b - size * 1.1):int(b + size * 0.35), x0:x1])
    strip = np.concatenate(strips, axis=1)
    strip = strip / max(strip.max(), 1e-9)
    res = {}
    for name, (path, idx) in CANDIDATES.items():
        if not os.path.exists(path):
            continue
        font = ImageFont.truetype(path, size, index=idx)
        scores = [ncc_max(strip, render(font, ch, size)) for ch in SYLLABLES]
        res[name] = round(float(np.mean(scores)), 4)
    print(json.dumps(dict(sorted(res.items(), key=lambda kv: -kv[1])), ensure_ascii=False))


if __name__ == "__main__":
    main()
