// The size of the code's letters. The base size draws exactly what the
// typography profile says; at another size only the size and the line height
// change, the line height by the rule PyCharm uses (checked at 16 px in step
// 0 a): the letters' ascent and descent, each rounded up, times 1.2.
import type { TypographyProfile } from "./bridge/types";

export const SIZE_MIN = 10, SIZE_MAX = 32;

/** A font's own numbers: heights above and below the baseline, in units of `upem` to the em. */
export interface FaceMetrics {
  ascent: number;
  descent: number;
  upem: number;
}

/** base: the size the profile itself says, when p is of another one. */
export type Sized = TypographyProfile & { base?: number };

const f = Math.fround;
/** Java's (int)(0.95f + v) */
const up = (v: number) => Math.trunc(f(f(0.95) + v));

/**
 * The line height of the font at px. In 32-bit floats, as the original counts:
 * in 64 bits some sizes come out one pixel lower (21, 38).
 */
export function naturalLineHeight(px: number, m: FaceMetrics): number {
  const at = (v: number) => f(f(px) * f(v / m.upem));
  return Math.ceil(f((up(at(m.ascent)) + up(at(m.descent))) * f(1.2)));
}

/**
 * The profile at another size; p itself for 0 and for its own size. A line
 * height that the user set by hand keeps its ratio to the natural one.
 */
export function sized(p: TypographyProfile, size: number, m: FaceMetrics): Sized {
  if (!size || size === p.fontSize) return p;
  const own = naturalLineHeight(p.fontSize, m);
  const natural = naturalLineHeight(size, m);
  return { ...p, base: p.fontSize, fontSize: size, lineHeight: own === p.lineHeight ? natural : Math.max(1, Math.round((natural * p.lineHeight) / own)) };
}

/** One step bigger or smaller, within the limits. */
export function stepSize(now: number, by: 1 | -1): number {
  return Math.min(SIZE_MAX, Math.max(SIZE_MIN, Math.round(now) + by));
}

/** The numbers of the font drawn for a font-family value; ask once it is loaded. */
export function faceMetrics(family: string): FaceMetrics {
  const upem = 2048;
  const cx = document.createElement("canvas").getContext("2d");
  if (cx) {
    cx.font = `${upem}px ${family}`;
    const t = cx.measureText("x");
    if (t.fontBoundingBoxAscent > 0) return { ascent: t.fontBoundingBoxAscent, descent: t.fontBoundingBoxDescent, upem };
  }
  return { ascent: 1901, descent: 483, upem }; // Droid Sans Mono
}
