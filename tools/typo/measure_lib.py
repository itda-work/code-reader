# Measurement helpers moved from spikes/0a-typography/measure_lib.py (step 0 a)
# so that the typography regression (make typo) measures the real code surface
# with exactly the method that produced the step 0 a numbers. Keep the two in
# step: the functions below are unchanged.
"""Shared measurement helpers for the typography spike.

All functions take a grayscale "ink" array (float, 0 = background, higher = more ink).
"""
import numpy as np
from PIL import Image


def load_ink(path, bg=None):
    """Return (rgb uint8 array, ink float array). Ink = distance from background colour."""
    im = Image.open(path).convert("RGB")
    a = np.asarray(im).astype(np.float64)
    if bg is None:
        # most common colour in the image centre = editor background
        h, w, _ = a.shape
        c = a[h // 4: 3 * h // 4, w // 4: 3 * w // 4].reshape(-1, 3)
        vals, counts = np.unique(c.astype(np.int32), axis=0, return_counts=True)
        bg = vals[counts.argmax()]
    ink = np.sqrt(((a - np.asarray(bg, dtype=np.float64)) ** 2).sum(axis=2)) / np.sqrt(3 * 255 ** 2)
    return a.astype(np.uint8), ink, np.asarray(bg)


def best_period(profile, lo, hi, step=0.001):
    """Period (px) whose DFT magnitude is largest within [lo, hi].

    Uses the fundamental plus 2nd harmonic so that the result is sub-pixel
    precise over a long profile (precision ~ period / number of periods).
    """
    x = np.arange(len(profile))
    p = profile - profile.mean()
    periods = np.arange(lo, hi, step)
    score = np.zeros_like(periods)
    for k in (1, 2):
        ang = 2 * np.pi * k * np.outer(1.0 / periods, x)
        score += np.abs((np.exp(-1j * ang) * p).sum(axis=1)) ** 2
    i = score.argmax()
    return periods[i], score


def row_bands(ink, x0, x1, y0, y1, thresh=0.08):
    """Find text rows: contiguous y ranges with ink in [x0, x1)."""
    prof = (ink[y0:y1, x0:x1] > thresh).sum(axis=1)
    on = prof > 0
    bands, start = [], None
    for i, v in enumerate(on):
        if v and start is None:
            start = i
        if not v and start is not None:
            bands.append((y0 + start, y0 + i))
            start = None
    if start is not None:
        bands.append((y0 + start, y1))
    return bands


def edge_subpixel(profile, level):
    """First index where profile crosses `level`, linearly interpolated."""
    for i in range(1, len(profile)):
        if profile[i - 1] < level <= profile[i]:
            return i - 1 + (level - profile[i - 1]) / (profile[i] - profile[i - 1])
    return None


def _runs(mask_row):
    """Lengths of consecutive True runs in a 1-D boolean array."""
    d = np.diff(np.concatenate(([0], mask_row.astype(np.int8), [0])))
    starts, ends = np.where(d == 1)[0], np.where(d == -1)[0]
    return ends - starts


def measure_image(path, x0, y_top, n_rows, lp_guess, ascii_rows, hangul_rows, s=1.0):
    """Measure one rendering of monospace code.

    path        image file
    x0          pixel x of column 0
    y_top       pixel y a little above the first row's ink
    n_rows      number of display rows
    lp_guess    expected line pitch in *image* pixels
    ascii_rows  [(row, x_end_px)] stretches with only ASCII glyphs
    hangul_rows [row] rows with Hangul text
    s           device scale of the image (results are divided by it)
    Returns a dict in logical (1x) pixels.
    """
    _, ink, bg = load_ink(path)
    out = {}
    x_far = max(xe for _, xe in ascii_rows)
    y_bot = int(y_top + lp_guess * (n_rows + 0.5))
    lp, _ = best_period(ink[y_top:y_bot, x0:x_far].sum(axis=1), lp_guess * 0.85, lp_guess * 1.15,
                        0.0005 * s)
    out["line_pitch"] = lp / s

    # baselines of ASCII rows -> linear fit (phase of the grid)
    pts = []
    for r, xe in ascii_rows:
        top = int(round(y_top + r * lp))
        prof = ink[top:int(top + lp), x0:xe].sum(axis=1)
        if prof.max() <= 0:
            continue
        lvl = 0.4 * prof.max()
        idx = np.where(prof > lvl)[0][-1]
        frac = 0.0
        if idx + 1 < len(prof):
            frac = (prof[idx] - lvl) / (prof[idx] - prof[idx + 1] + 1e-9)
        pts.append((r, top + idx + frac + 0.5))
    r_, y_ = np.array(pts).T
    slope, icpt = np.polyfit(r_, y_, 1)
    out["line_pitch_baseline_fit"] = slope / s
    out["baseline_resid_sd"] = float((y_ - (slope * r_ + icpt)).std()) / s

    def band(r):
        b = icpt + r * lp
        return int(b - 0.78 * lp), int(b + 0.22 * lp), b

    # char pitch (all ASCII stretches summed column-wise)
    segs = []
    for r, xe in ascii_rows:
        t, bt, _ = band(r)
        segs.append(ink[t:bt, x0:xe].sum(axis=0))
    acc = np.zeros(max(len(v) for v in segs))
    for v in segs:
        acc[:len(v)] += v
    cp, _ = best_period(acc, 8 * s, 12 * s, 0.0005 * s)
    out["char_pitch"] = cp / s

    # ascender / cap top: 50 % edge of the row's max-ink profile
    tops, stems, dens = [], [], []
    for r, xe in ascii_rows:
        t, bt, b = band(r)
        box = ink[t:bt, x0:xe]
        peak = np.quantile(box[box > 0.02], 0.99) if (box > 0.02).any() else 0
        if peak <= 0:
            continue
        nb = np.clip(box / peak, 0, 1)
        e = edge_subpixel(nb.max(axis=1), 0.5)
        if e is not None:
            tops.append(b - (t + e))
        for row in nb:
            stems.extend(_runs(row > 0.5).tolist())
        dens.append(nb[nb > 0.05].mean())
    out["ascender_top"] = float(np.median(tops)) / s
    st = np.array(stems)
    st = st[(st >= 1) & (st <= 4 * s)]   # vertical stems, not horizontal bars
    out["stem_width"] = float(st.mean()) / s
    out["ink_density"] = float(np.mean(dens))

    # Hangul: blob advance, ink width, density
    adv, widths, hdens = [], [], []
    for r in hangul_rows:
        t, bt, b = band(r)
        box = ink[t:bt, x0:]
        peak = np.quantile(box[box > 0.02], 0.99) if (box > 0.02).any() else 0
        if peak <= 0:
            continue
        nb = np.clip(box / peak, 0, 1)
        on = (nb > 0.12)
        xs = np.where(on.any(axis=0))[0]
        if len(xs) == 0:
            continue
        blobs, a, p = [], xs[0], xs[0]
        for x in xs[1:]:
            if x > p + 1:
                blobs.append((a, p))
                a = x
            p = x
        blobs.append((a, p))
        info = []
        for a, e in blobs:
            ys = np.where(on[:, a:e + 1].any(axis=1))[0]
            info.append((a, e, e - a + 1, ys.max() - ys.min() + 1))
        wide = [i for i in info if 12 * s <= i[2] <= 18 * s and i[3] >= 13 * s]
        for i in wide:
            widths.append(i[2])
            sub = nb[:, i[0]:i[1] + 1]
            hdens.append(sub[sub > 0.05].mean())
        for i in range(len(info) - 1):
            A, B = info[i], info[i + 1]
            if A in wide and B in wide and B[0] - A[1] <= 6 * s:
                d = ((B[0] + B[1]) - (A[0] + A[1])) / 2
                if 12 * s < d < 21 * s:
                    adv.append(d)
    out["hangul_pairs"] = len(adv)
    out["hangul_advance"] = float(np.median(adv)) / s if adv else None
    out["hangul_advance_mean"] = float(np.mean(adv)) / s if adv else None
    out["hangul_ink_width"] = float(np.median(widths)) / s if widths else None
    out["hangul_density"] = float(np.mean(hdens)) if hdens else None
    return {k: (round(v, 3) if isinstance(v, float) else v) for k, v in out.items()}
