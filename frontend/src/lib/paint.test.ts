import { describe, expect, it } from "vitest";
import { nameEnds } from "./changewords";
import { eagerLanguage } from "./cm/langs";
import { cutAt, dot, dotted, Painted, plain, signed, unseen } from "./paint";

const RLO = "\u202e", LRI = "\u2066", PDI = "\u2069";
/** Letters of a tag, which follow a flag: none of them has a picture. */
const tag = (s: string) => [...s].map((c) => String.fromCodePoint(0xe0000 + c.charCodeAt(0))).join("") + "\u{e007f}";
const FLAG = "\u{1f3f4}";

/** Text people write: a sign in it would only be in the way. */
const none: Record<string, string> = {
  emoji: "👩‍💻👨‍👩‍👧‍👦🏳️‍🌈🏴‍☠️❤️‍🔥👍🏽👩🏽‍🚀🧑🏻‍🤝‍🧑🏿1️⃣#️⃣*️⃣⚠️☎︎ℹ️🇰🇷🏃‍♀️‍➡️👁️‍🗨️🙂‍↔️⛓️‍💥🕵🏽‍♀️©️™️▶️↩︎",
  flags: FLAG + tag("gbeng") + FLAG + tag("gbsct") + FLAG + tag("gbwls"),
  Persian: "می\u200cخواهم کتاب\u200cها خانه\u200cای سه\u200cشنبه پیش\u200cفرض آن\u200cها",
  "Persian with marks": "کتابِ\u200cها",
  "scripts of India": "क्ष श्र বাংলা ශ්‍රී අම්මා അവൻ ಕನ್ನಡ தமிழ்".replaceAll("\u200d", ""),
  Korean: "한글 가나다 각 뷁 ㄱㄴㄷ",
  "Korean in parts": "한글 각 뷁 강아지 값".normalize("NFD"),
  "old Korean": "나랏〮말〯ᄊᆞ미 듀ᇰ귁에〮 ᄒᆞᆫ글",
  Japanese: "ガギグ 葛城".normalize("NFD") + "、。「」ー～",
  Chinese: "中文，测试。㐀𠀀",
  mathematics: "∀x∈ℝ ∑ ∫ √ ≤ 𝒜 𝔹 x̄ α′ ⟨ψ|",
  Vietnamese: "Tiếng Việt café".normalize("NFD"),
  Hebrew: "שָׁלוֹם",
  Thai: "ภาษาไทย น้ำ",
  Arabic: "مرحبا بالعالم ١٢٣",
  boxes: "┌─┐│⣿",
  spaces: "a\tb\nc\u00a0d\u3000e",
  letters: "𝐀𝟙 ﬁ Ⅳ ①",
};
/** What hides, and how many of them there are to show. */
const some: Record<string, [string, number]> = {
  "a filler as wide as a letter": ["\u3164x", 1],
  "a half of it": ["a\uffa0", 1],
  "fillers of Korean in parts": ["\u115f\u1160", 2],
  "a filler between two parts": ["ᄀ\u1160ᆨ", 1],
  "a second selector": ["👍\ufe0f\ufe0f", 1],
  "a run of selectors": ["👍\ufe00\ufe01\ufe02", 3],
  "selectors of two units": ["👍\u{e0100}\u{e0101}\u{e01ef}", 3],
  "words in tags behind a flag": [FLAG + tag("rm -rf"), 7],
  "a flag that there is not": [FLAG + tag("usca"), 5],
  "tags behind a letter": ["x" + tag("gbeng"), 6],
  "a joiner in a name": ["ad\u200dmin", 1],
  "two joiners in an emoji": ["👩\u200d\u200d💻", 2],
  "a joiner behind an emoji": ["👩\u200d a", 1],
  "a letter that is an emoji, too": ["aℹ\ufe0e", 1],
  "two of them, joined": ["ℹ\u200dℹ", 1],
  "a mark before a joiner": ["\u061c\u200cب", 2],
  "a mark behind one": ["ب\u200c\u061cب", 2],
  "two in a Persian word": ["می\u200c\u200cخ", 2],
  "one that changes nothing": ["دار\u200cها", 1],
  "a joiner of letters that join": ["ب\u200dب", 1],
  "one behind a letter that looks the same with it": ["\u063b\u200cب\u0620\u200cب", 2],
  // the font says whether these look like another name or like the same one
  "one behind the Hindi sign": ["क्\u200dष श्\u200cर", 2],
  "a Tamil name with one, which looks like that without": ["பக்\u200cகம்", 1],
  "a Sinhala word": ["ශ්\u200dරී", 1],
  "one between Latin letters behind the Malayalam sign": ["x\u0d4d\u200dy", 1],
  "Hindi letters without the sign": ["क\u200dख क\u200cख", 2],
  "two behind the sign": ["क्\u200d\u200dष", 2],
  "at the end of a word": ["क् \u200c", 1],
  "a digit alone": ["1\ufe0f", 1],
  "a selector of a Chinese character": ["葛\u{e0100}城", 1],
  "the mark at the start of a file": ["\ufeffa", 1],
  "a soft hyphen": ["co\u00adop", 1],
  "Khmer words": ["កម្ម\u200bវិធី", 1],
  controls: ["\x1b[31m\b\f", 3],
  "what turns text": ["\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u200e\u200f", 11],
  separators: ["\u2028\u2029\ufff9\ufffc", 4],
  "kept free by Unicode": ["\ufff0\u{e0000}\u{e0fff}", 3],
  music: ["\u{1d173}", 1],
};

describe("what cannot be seen", () => {
  it.each(Object.entries(none))("is not in %s", (_, s) => {
    expect([[...unseen(s)], dotted(s), signed(s), plain(s, "")]).toEqual([[], s, s, [{ text: s, cls: "" }]]);
  });
  it.each(Object.entries(some))("%s", (_, [s, n]) => {
    const found = [...unseen(s)];
    expect(found.length).toBe(n);
    for (const [at, c] of found) expect(s.startsWith(c, at)).toBe(true);
    expect(plain(s, "").filter((p) => p.cls === "hidden-char").map((p) => p.text)).toEqual(found.map(([, c]) => dot(c)));
    // nothing of it is left, and nothing else is changed
    let told = s;
    const arabic = /[\u0600-\u06ff]/.test(s);
    for (const [at, c] of found.reverse()) told = told.slice(0, at) + (arabic ? LRI + dot(c) + PDI : dot(c)) + told.slice(at + c.length);
    expect(dotted(s)).toBe(told);
    expect(signed(s).length).toBe(s.length);
  });
  it("is told with its number, in a stretch of its own beside letters that are written the other way", () => {
    expect([dot("\u{e0100}"), dot("\0"), dotted(`a${RLO}b`)]).toEqual(["•e0100", "•0", "a•202eb"]);
    for (const c of ["ب", "ש", "\ufe8f", "\u{10900}", "\u{1e900}"]) expect(dotted(`a${RLO}${c}`), c).toBe(`a${LRI}•202e${PDI}${c}`);
    expect(dotted(`a${RLO} ב`, 0, 2)).toBe(`a${LRI}•202e${PDI}`); // the letter is in the other part
    expect(signed("a\u0000\t\u001b\u007f\u200b\u{e0100}")).toBe("a\u2400\t\u241b••••");
  });
  it("has its number for the first forty of a text, and is still shown after them", () => {
    const s = dotted(`${RLO}a`.repeat(300));
    expect(s).toBe("•202ea".repeat(40) + "•a".repeat(260));
  });
  it("is looked for in the whole text, also when a part of it is drawn", () => {
    // a cut before the joiner, behind it, and in a flag: each part alone would have one to show
    for (const s of ["ab👩\u200d💻cd", "می\u200cخواهم", `x${FLAG}${tag("gbeng")}y`]) {
      for (let i = 0; i <= s.length; i++) expect([dotted(s, 0, i) + dotted(s, i), signed(s, 0, i) + signed(s, i)], `${s} ${i}`).toEqual([s, s]);
    }
    const s = `a${RLO}b${RLO}`;
    for (let i = 0; i <= s.length; i++) expect(dotted(s, 0, i) + dotted(s, i)).toBe(dotted(s));
    expect([dotted("ad\u200d💻", 0, 2), dotted("ad\u200d💻", 2)]).toEqual(["ad", "•200d💻"]);
  });
  it("takes no longer for a long line", () => {
    const t = performance.now();
    for (const s of ["\u200b", "ب\u064b", "👩\u200d", "क्", FLAG, "\u{e0067}", "a"]) expect(dotted(s.repeat(200_000)).length).toBeGreaterThan(0);
    expect(performance.now() - t).toBeLessThan(3000);
  });
});

describe("a cut", () => {
  const WOMAN = "👩\u200d💻";
  it("is not inside a character, or what is one picture", () => {
    expect([cutAt("abc", 2), cutAt("abc", 3), cutAt("abc", 9), cutAt("abc", 0), cutAt("", 5)]).toEqual([2, 3, 3, 0, 0]);
    const s = "a" + WOMAN.repeat(9);
    for (let n = 1; n <= s.length; n++) expect((cutAt(s, n) - 1) % WOMAN.length, String(n)).toBe(0);
    expect(cutAt("🇰🇷".repeat(300), 1002)).toBe(1000); // of two and two, wherever the line begins
    expect(cutAt("각".normalize("NFD").repeat(9), 8)).toBe(6);
  });
  it("is at a character when one picture is longer than all that is wanted", () => {
    expect(cutAt("a\u0301".padEnd(400, "\u0301"), 22)).toBe(22);
    expect(cutAt("\ud83d\udc69" + "\u{e0100}".repeat(50), 21)).toBe(20);
  });
  it("of a name leaves an emoji whole", () => {
    for (let n = 0; n < 14; n++) {
      const name = `card_${WOMAN}_${"x".repeat(n)}.rs`, [a, b] = nameEnds(name);
      expect([a + b, dotted(name, 0, a.length) + dotted(name, a.length), /^[\u200d\udc00-\udfff]|[\u200d\ud800-\udbff]$/.test(b.slice(0, 1) + a.slice(-1))], name).toEqual([name, name, false]);
    }
  });
});

describe("a line that is drawn outside the editor", () => {
  const lang = eagerLanguage("a.rs")!.support!.language;
  const text = (p: { text: string }[]) => p.map((x) => x.text).join("");
  it("has a sign for each at the edge of a colour, and none in an emoji", () => {
    const line = `fn a() { "${RLO}"; "👩\u200d💻${RLO}👩\u200d💻" } // می\u200cخواهم${RLO}`;
    const p = new Painted(line, lang).line(1, line);
    expect(p.filter((x) => x.cls === "hidden-char").map((x) => x.text)).toEqual(["•202e", "•202e", "•202e"]);
    expect(text(p)).toBe(line.replaceAll(RLO, "•202e"));
    expect(p.length).toBeGreaterThan(8);
  });
  it("of emoji only is cut between two of them, wherever they are", () => {
    for (let n = 0; n < 6; n++) {
      const line = "a".repeat(n) + "👩\u200d💻".repeat(3000), p = new Painted(line, null).line(1, line);
      expect(p.at(-1)!.text).toMatch(/^ … 이 줄의 뒤 [\d,]+자는 그리지 않았습니다$/);
      const drawn = text(p.slice(0, -1));
      expect(drawn).toBe(line.slice(0, drawn.length));
      expect([(drawn.length - n) % 5, drawn.length > 9990]).toEqual([0, true]);
      expect([p.length, (p[0].text.length - n) % 5]).toEqual([3, 0]);
      expect(p.at(-1)!.text).toContain((line.length - drawn.length).toLocaleString());
    }
  });
});
