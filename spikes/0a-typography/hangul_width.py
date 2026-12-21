"""Hangul advance measurement: distance between centres of adjacent wide glyph blobs.

Usage: hangul_width.py IMAGE CODE_X0 X_END BASELINE0 LINE_PITCH ROW[,ROW...] [SCALE]
Prints JSON with median advance (px) and ink-width of Hangul blobs.
"""
import json
import sys
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).parent))
from measure_lib import load_ink  # noqa: E402


def hangul_stats(ink, x0, x1, base0, lp, rows, s=1.0):
    d, w, inks = [], [], []
    for r in rows:
        b = base0 + r * lp
        t, bt = int(b - 17 * s), int(b + 5 * s)
        prof = (ink[t:bt, x0:x1] > 0.12).any(axis=0)
        xs = np.where(prof)[0]
        if len(xs) == 0:
            continue
        blobs, st, p = [], xs[0], xs[0]
        for x in xs[1:]:
            if x > p + 1:
                blobs.append((st, p))
                st = x
            p = x
        blobs.append((st, p))
        info = []
        for a, e in blobs:
            col = ink[t:bt, x0 + a:x0 + e + 1] > 0.12
            ys = np.where(col.any(axis=1))[0]
            info.append((a, e, e - a + 1, ys.max() - ys.min() + 1))
        wide = [i for i in info if i[2] >= 12 * s and i[3] >= 13 * s and i[2] <= 18 * s]
        for i in wide:
            w.append(i[2])
            inks.append(ink[t:bt, x0 + i[0]:x0 + i[1] + 1].mean())
        for i in range(len(info) - 1):
            A, B = info[i], info[i + 1]
            if A in wide and B in wide and B[0] - A[1] <= 6 * s:
                d.append(((B[0] + B[1]) - (A[0] + A[1])) / 2)
    d = np.array(d)
    core = d[(d > 13 * s) & (d < 20 * s)]
    return {
        "pairs": int(len(core)),
        "advance_median": round(float(np.median(core)) / s, 3),
        "advance_mean": round(float(core.mean()) / s, 3),
        "ink_width_median": round(float(np.median(w)) / s, 2),
        "blob_ink_mean": round(float(np.mean(inks)), 4),
    }


if __name__ == "__main__":
    img, x0, x1, b0, lp, rows = sys.argv[1:7]
    s = float(sys.argv[7]) if len(sys.argv) > 7 else 1.0
    _, ink, _ = load_ink(img)
    print(json.dumps(hangul_stats(ink, int(x0), int(x1), float(b0), float(lp),
                                  [int(v) for v in rows.split(",")], s)))
