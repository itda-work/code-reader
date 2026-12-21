"""Measure snapshots of the real code surface and compare with step 0 a.

Usage: measure.py [--report-only] <out.json> <sample.rs> <snapshot.png>:<geometry.json>:<scale> [...]

geometry.json is what the page reported (window.__cr.geometry()): x0 is the
CSS x of column 0 of the text, top is the CSS y of the first line box.
Exit status 1 when any metric is outside the tolerance of tools/typo/baseline.json
(never with --report-only, used for the reference snapshot with indent guides:
the guides are thin lines inside the measured text box and lower the ink
density without changing any glyph).
"""
import json
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from measure_lib import measure_image  # noqa: E402

HANGUL = re.compile("[가-힣]")
BASE = json.loads((Path(__file__).parent / "baseline.json").read_text())
METRICS = ["line_pitch", "char_pitch", "stem_width", "ink_density", "hangul_advance"]
NAMES = {"line_pitch": "줄 간격", "char_pitch": "칸 폭", "stem_width": "세로 획 폭",
         "ink_density": "잉크 농도", "hangul_advance": "한글 폭"}


def measure(png, geom, s, lines):
    rows = geom.get("rows")
    if rows and not all(r["code"] for r in rows):
        return measure_typeset(png, geom, s, lines)
    return measure_plain(png, geom, s, lines)


def measure_typeset(png, geom, s, lines):
    """Doc comments drawn as typeset blocks: measure the code lines only.

    The code lines are cut out at the CSS y the page reported for each and
    stacked at the line height, and the glyph metrics are measured on that.
    The line pitch is measured on the original snapshot over the longest run
    of consecutive code lines (stacking would make it whatever we chose)."""
    from PIL import Image
    rows = geom["rows"]
    code = [i for i, r in enumerate(rows) if r["code"] and i < len(lines)]
    lh = geom["lineHeight"] * s
    im = Image.open(png).convert("RGB")
    out = Image.new("RGB", (im.width, int(round(lh * (len(code) + 1)))), im.getpixel((im.width // 2, im.height - 2)))
    for k, i in enumerate(code):
        y = int(round(rows[i]["top"] * s))
        out.paste(im.crop((0, y, im.width, y + int(round(lh)))), (0, int(round(k * lh))))
    stacked = str(Path(png).with_name(Path(png).stem + "-code-lines.png"))
    out.save(stacked)
    m = measure_plain(stacked, {"x0": geom["x0"], "top": 0, "lineHeight": geom["lineHeight"]}, s, [lines[i] for i in code])
    runs, a = [], code[0]
    for p, q in zip(code, code[1:] + [None]):
        if q != p + 1:
            runs.append((a, p))
            a = q
    a, b = max(runs, key=lambda r: r[1] - r[0])
    run = measure_plain(png, {"x0": geom["x0"], "top": rows[a]["top"], "lineHeight": geom["lineHeight"]}, s, lines[a:b + 1])
    m["line_pitch"] = run["line_pitch"]
    m["typeset"] = {"code_lines": len(code), "doc_lines": len(rows) - len(code), "pitch_run": [a + 1, b + 1], "stacked": stacked}
    return m


def measure_plain(png, geom, s, lines):
    x0 = int(round(geom["x0"] * s))
    ascii_rows, hangul_rows = [], []
    for i, line in enumerate(lines):
        if not line.strip():
            continue
        if HANGUL.search(line):
            hangul_rows.append(i)
        elif all(ord(c) < 128 for c in line):
            ascii_rows.append((i, int(x0 + len(line) * 9.6 * s)))
    return measure_image(png, x0, int(round(geom["top"] * s)), len(lines), geom["lineHeight"] * s,
                         ascii_rows, hangul_rows, s)


def main():
    args = sys.argv[1:]
    report_only = args[:1] == ["--report-only"]
    if report_only:
        args = args[1:]
    out_path, sample = args[0], args[1]
    lines = Path(sample).read_text(encoding="utf-8").rstrip("\n").split("\n")
    report, ok = {"baseline": BASE["source"], "runs": []}, True
    print(f"| 배율 | 항목 | 0단계 가 | 코드 면 | 차이 | 허용 | 판정 |")
    print("|---|---|---|---|---|---|---|")
    for spec in args[2:]:
        png, geom_path, s = spec.rsplit(":", 2)
        s = int(s)
        geom = json.loads(Path(geom_path).read_text())
        m = measure(png, geom, s, lines)
        base = BASE["scales"][str(s)]
        rows = []
        for k in METRICS:
            got, want, tol = m.get(k), base[k], BASE["tolerance"][k]
            diff = None if got is None else round(got - want, 4)
            passed = bool(diff is not None and abs(diff) <= tol + 1e-9)
            ok &= passed
            rows.append({"metric": k, "baseline": want, "measured": got, "diff": diff, "tolerance": tol, "pass": passed})
            print(f"| {s}배 | {NAMES[k]} | {want} | {got} | {diff:+} | ±{tol} | {'통과' if passed else '벗어남'} |")
        hd = m.get("hangul_density")
        print(f"| {s}배 | (참고) 한글 농도 | {base['hangul_density']} | {hd} | | | |")
        report["runs"].append({"scale": s, "snapshot": png, "geometry": geom, "measured": m, "rows": rows})
    report["pass"] = ok
    Path(out_path).write_text(json.dumps(report, indent=1, ensure_ascii=False))
    if report_only:
        print("typo (reference, not gated) ->", out_path)
        return
    print("typo:", "PASS" if ok else "FAIL", "->", out_path)
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
