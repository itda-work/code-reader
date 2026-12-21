"""Measure the PyCharm reference screenshot (.scratch/pycharm-reference.png).

Only numbers are printed; the screenshot's text is never transcribed.
The pixel regions below were chosen by eye: stretches of rows with only ASCII
code (no Hangul, no inlay hints) and rows whose comment text is mostly Hangul.
The image is a native 1x capture (1 px lines are crisp), so s = 1.
"""
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from measure_lib import measure_image  # noqa: E402

ROOT = Path(__file__).resolve().parents[2]
REF = ROOT / ".scratch" / "pycharm-reference.png"

CODE_X0 = 498
Y_TOP = 120
ROWS = 55
ASCII_ROWS = [(2, 600), (5, 925), (6, 680), (8, 580), (10, 580), (11, 520),
              (13, 630), (15, 800), (16, 700), (17, 780), (18, 780), (19, 600),
              (20, 560), (21, 520), (24, 790), (25, 1425), (26, 520),
              (42, 1160), (43, 940), (44, 860), (45, 560), (46, 1070), (47, 940),
              (48, 560), (49, 1020), (50, 1180), (52, 1310), (53, 820), (54, 970)]
HANGUL_ROWS = [0, 4, 7, 9, 12, 23, 27, 29, 30, 31, 32, 33, 34, 36, 37, 39, 40, 41]

if __name__ == "__main__":
    print(json.dumps(measure_image(REF, CODE_X0, Y_TOP, ROWS, 23.0, ASCII_ROWS, HANGUL_ROWS, 1.0), indent=1))
