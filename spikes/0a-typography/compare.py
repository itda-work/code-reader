"""Rank snapshot variants by distance to the PyCharm reference.

Usage: compare.py <measurements.json> [--md]
Distance = sum of relative errors over the metrics below (weights in WEIGHTS).
Variants are ranked separately for each device scale, because the reference is
a 1x capture and 2x renderings are not expected to match its stroke numbers.
"""
import json
import sys

WEIGHTS = {
    "char_pitch": 3.0,
    "line_pitch": 3.0,
    "hangul_advance": 2.0,
    "stem_width": 1.0,
    "ink_density": 1.0,
    "hangul_density": 1.0,
}
COLS = ["char_pitch", "line_pitch", "stem_width", "ink_density",
        "hangul_advance", "hangul_ink_width", "hangul_density"]


def distance(v, ref):
    d = 0.0
    for k, w in WEIGHTS.items():
        if v.get(k) is None or ref.get(k) is None:
            d += w
            continue
        d += w * abs(v[k] - ref[k]) / abs(ref[k])
    return d


def label(v):
    return f"snap={v['snap']} smooth={v['smooth']} lh={v['lh']} ko={v['ko']}"


def main():
    data = json.load(open(sys.argv[1]))
    md = "--md" in sys.argv
    ref = data["reference"]
    for v in data["variants"]:
        v["distance"] = round(distance(v, ref), 4)
    for s in (1, 2):
        vs = sorted((v for v in data["variants"] if v["scale"] == s), key=lambda v: v["distance"])
        if md:
            print(f"\n### {s}배\n")
            print("| 변형 | 거리 | " + " | ".join(COLS) + " |")
            print("|---" * (len(COLS) + 2) + "|")
            print("| **PyCharm 기준** | 0 | " + " | ".join(str(ref.get(c)) for c in COLS) + " |")
            for v in vs:
                print(f"| {label(v)} | {v['distance']} | " + " | ".join(str(v.get(c)) for c in COLS) + " |")
        else:
            print(f"== scale {s}x (reference: " + ", ".join(f"{c}={ref.get(c)}" for c in COLS) + ")")
            for v in vs[:12]:
                print(f"{v['distance']:.4f}  {label(v):55s} " + " ".join(f"{c}={v.get(c)}" for c in COLS))


if __name__ == "__main__":
    main()
