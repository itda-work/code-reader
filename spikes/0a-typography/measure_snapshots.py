"""Measure every WebKit snapshot in a directory with the same method as the reference.

Usage: measure_snapshots.py <snapshot-dir> <out.json>
File names come from snapshot.swift: <s>x__snap-<v>__smooth-<v>__lh-<v>__ko-<v>.png
"""
import json
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from measure_lib import measure_image  # noqa: E402
from measure_reference import ASCII_ROWS as R_ASCII, CODE_X0, HANGUL_ROWS as R_HANGUL, REF, ROWS, Y_TOP  # noqa: E402

HERE = Path(__file__).parent
LINES = (HERE / "sample.rs").read_text(encoding="utf-8").rstrip("\n").split("\n")
HANGUL = re.compile("[가-힣]")
GUTTER = 48 + 16       # index.html: grid column + gap (CSS px)
PAD_TOP = 16           # index.html: #code padding-top (CSS px)
LH = {"1.2": 19.2, "19px": 19.0, "23px": 23.0}


def parse(name):
    m = re.match(r"(\d)x__(.*)\.png$", name)
    s = int(m.group(1))
    opts = dict(kv.split("-", 1) for kv in m.group(2).split("__"))
    return s, opts


def measure_one(path):
    s, o = parse(path.name)
    x0 = int(GUTTER * s)
    ascii_rows, hangul_rows = [], []
    for i, line in enumerate(LINES):
        if not line.strip():
            continue
        if HANGUL.search(line):
            hangul_rows.append(i)
        elif all(ord(c) < 128 for c in line):
            ascii_rows.append((i, int(x0 + len(line) * 9.6 * s)))
    m = measure_image(path, x0, int(PAD_TOP * s), len(LINES), LH[o["lh"]] * s,
                      ascii_rows, hangul_rows, s)
    return {"file": path.name, "scale": s, **o, **m}


if __name__ == "__main__":
    shots = sorted(Path(sys.argv[1]).glob("*x__*.png"))
    rows = [measure_one(p) for p in shots]
    ref = {"file": "pycharm-reference", "scale": 1,
           **measure_image(REF, CODE_X0, Y_TOP, ROWS, 23.0, R_ASCII, R_HANGUL, 1.0)}
    Path(sys.argv[2]).write_text(json.dumps({"reference": ref, "variants": rows}, indent=1, ensure_ascii=False))
    print(f"{len(rows)} variants measured -> {sys.argv[2]}")
