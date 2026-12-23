import { afterEach, describe, expect, it, vi } from "vitest";
import { defaultTypography } from "./bridge/fake";
import { faceMetrics, naturalLineHeight, SIZE_MAX, SIZE_MIN, sized, stepSize } from "./codesize";

const mono = { ascent: 1901, descent: 483, upem: 2048 }; // Droid Sans Mono
const p = { ...defaultTypography.profile, fontSize: 16, lineHeight: 23 };

describe("the size of the letters", () => {
  // 10 to 32 px, by PyCharm's rule; only 16 was held against PyCharm's own screen
  const heights = [16, 17, 18, 21, 21, 22, 23, 24, 27, 28, 29, 31, 33, 34, 35, 36, 39, 40, 40, 41, 44, 45, 46];

  it("the line height is that of the font at each size", () => {
    const now = heights.map((_, i) => naturalLineHeight(SIZE_MIN + i, mono));
    expect(now).toEqual(heights);
    expect(SIZE_MIN + heights.length - 1).toBe(SIZE_MAX);
  });

  it("counts in 32 bits: in 64 bits some sizes are a pixel lower", () => {
    const in64 = (px: number) => {
      const up = (v: number) => Math.trunc(0.95 + v);
      return Math.ceil((up((px * 1901) / 2048) + up((px * 483) / 2048)) * 1.2);
    };
    for (const px of [21, 38]) expect([px, naturalLineHeight(px, mono)]).toEqual([px, in64(px) + 1]);
  });

  it("the base size is the profile itself, nothing counted again", () => {
    expect(sized(p, 0, mono)).toBe(p);
    expect(sized(p, 16, mono)).toBe(p);
    // also when the line height in it is not the font's
    const own = { ...p, lineHeight: 30 };
    expect(sized(own, 16, mono)).toBe(own);
  });

  it("another size changes the size and the line height only", () => {
    const { fontSize, lineHeight, base, ...rest } = sized(p, 20, mono);
    const { fontSize: _f, lineHeight: _l, ...was } = p;
    expect([fontSize, lineHeight, base]).toEqual([20, 29, 16]);
    expect(rest).toEqual(was);
  });

  it("a line height set by hand keeps its ratio", () => {
    expect(sized({ ...p, lineHeight: 46 }, 20, mono).lineHeight).toBe(58);
    expect(sized({ ...p, lineHeight: 1 }, 10, mono).lineHeight).toBe(1);
  });

  it("steps stay within the limits", () => {
    expect([stepSize(16, 1), stepSize(16, -1), stepSize(SIZE_MAX, 1), stepSize(SIZE_MIN, -1), stepSize(15.5, 1), stepSize(60, 1)]).toEqual([17, 15, 32, 10, 17, 32]);
  });
});

describe("the font's numbers", () => {
  afterEach(() => vi.unstubAllGlobals());
  const canvas = (cx: unknown) => vi.stubGlobal("document", { createElement: () => ({ getContext: () => cx }) });
  it("come from the font drawn", () => {
    const cx = { font: "", measureText: () => ({ fontBoundingBoxAscent: 1600, fontBoundingBoxDescent: 400 }) };
    canvas(cx);
    expect(faceMetrics('"CR Code", monospace')).toEqual({ ascent: 1600, descent: 400, upem: 2048 });
    expect(cx.font).toBe('2048px "CR Code", monospace');
  });
  it("or from Droid Sans Mono where the canvas does not say", () => {
    canvas(null);
    expect(faceMetrics("x")).toEqual(mono);
  });
});
