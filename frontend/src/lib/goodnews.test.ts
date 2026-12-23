// The screen never says that there are no errors, and shows no green and no
// tick where it speaks of them: an empty list is not good news by itself
// (problems.ts). This reads the source files. Words put together from pieces
// would escape it; verdict()'s own words are looked at in problems.test.ts.
import { describe, expect, it } from "vitest";

const words = /(오류|에러|문제|경고)\s*(가|는|도|를|을|이)?\s*(없음|없습니|없어요|없다|없는\s*(파일|코드|폴더)입|0\s*(개|건)|찾지\s*못)|no\s+(errors|problems)\s+found|이상\s*없/i;
const ticks = /[✓✔☑✅🟢]/u;

/** A green one can see: hue 75 to 170 with some colour in it. */
function green(css: string): boolean {
  const h = css.length === 4 ? css.replace(/[\da-f]/gi, "$&$&") : css;
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16) / 255);
  const max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
  if (g !== max || d < 0.12) return false;
  const hue = 60 * ((b - r) / d + 2);
  return hue >= 75 && hue <= 170;
}
const greens = (src: string) => [...(src.match(/#[\da-f]{6}\b|#[\da-f]{3}\b/gi) ?? []).filter(green), ...(src.match(/\b(lime|sea|forest)?green\b/gi) ?? [])];

/** The source of every file but the tests, by its path in src. */
const sources = Object.fromEntries(
  Object.entries(import.meta.glob<string>("../**/*.{svelte,ts}", { query: "?raw", import: "default", eager: true }))
    .map(([path, text]) => [path.startsWith("../") ? path.slice(3) : `lib/${path.slice(2)}`, text] as const)
    .filter(([path]) => !path.endsWith(".test.ts")),
);
/** Where the screen speaks of errors. */
const speak = ["lib/problems.ts", "components/ProblemList.svelte", "components/StatusBar.svelte", "lib/cm/marks.ts", "lib/cm/hoverRender.ts", "lib/cm/hover.ts"];

describe("no good news of errors", () => {
  it("control: made-up sources are seen", () => {
    for (const s of ["오류 없음", "오류가 없습니다", "문제 없음", "문제가 없습니다", "에러 0건", "경고 0개", "오류를 찾지 못했습니다", "이상 없음", "No problems found"]) expect(words.test(s), s).toBe(true);
    for (const s of ["cargo check 통과", "ty가 알린 오류 0", "찾은 오류 0 · 다 보지 못함", "오류를 찾는 도구가 없는 파일입니다", "오류 목록"]) expect(words.test(s), s).toBe(false);
    expect(greens("a { color: #50fa7b; background: #0f0; border: 1px solid seagreen }").length).toBe(3);
    expect(greens("a { color: #ff5555; background: #6d74b0; border-color: #d8a657 #9a93c9 #8b8da3 }")).toEqual([]);
    expect(ticks.test("✓ 통과")).toBe(true);
  });

  it("no such words anywhere on the screen", () => {
    expect(Object.keys(sources)).toContain("App.svelte");
    expect(Object.entries(sources).flatMap(([f, text]) => text.split("\n").filter((l) => words.test(l)).map((l) => `${f}: ${l.trim()}`))).toEqual([]);
  });

  it("no green and no tick where errors are spoken of", () => {
    for (const f of speak) expect(sources[f], f).toBeTruthy();
    expect(speak.flatMap((f) => [...greens(sources[f]), ...(ticks.test(sources[f]) ? ["a tick"] : [])].map((g) => `${f}: ${g}`))).toEqual([]);
  });
});
