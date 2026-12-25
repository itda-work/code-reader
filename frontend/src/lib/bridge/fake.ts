// In-memory backend for unit tests and for opening the screen without an app.
import { matchLines } from "../linediff";
import { sha256 } from "../sha256";
import type { Lang } from "../nav";
import type {
  Answer, AskedReason, AskedReasons, Backend, ChangeSet, ChatPanelState, CommitRow, FileData, FileMarks, HighlightAnswer, HoverAnswer, LangStatus, MenuCommand, Places, ProblemAnswer,
  ReasonRow, RepoImage, ScreenSettings, SettingsInfo, TypographyInfo, ViewSettings,
} from "./types";

export const defaultTypography: TypographyInfo = {
  profile: {
    fontFamily: "Droid Sans Mono Slashed",
    fontPath: "",
    fontSize: 16,
    lineHeight: 23,
    smoothing: "auto",
    ligatures: false,
    hangulFallback: "Apple SD Gothic Neo",
  },
  font: { family: "Menlo", url: "", source: "system", fallback: true, wanted: "Droid Sans Mono Slashed", file: "" },
};

const noServer: LangStatus = { lang: "", server: "", state: "missing", restarts: 0, gen: 0 };
const noAnswer: Answer = { state: "unavailable", reason: "no language server", server: noServer, items: [], outside: 0 };

const noPlaces: Places = { version: 1, tabs: [], active: "", side: "", files: [] };

/** Nothing looked for errors: what the core says of a language without a check. */
export const noCheck: ProblemAnswer = {
  state: "missing", reason: "이 언어의 오류 검사는 아직 없습니다.", tool: "", whole: false, checkedAt: 0, tookMs: 0, stale: false, manual: false,
  file: "none", hash: "", errors: 0, warnings: 0, items: [], truncated: false,
};

const sampleSettings: SettingsInfo = {
  path: "/data/settings.json", problem: "",
  servers: [{ language: "rust", command: "", args: null }, { language: "python", command: "/opt/tools/ty", args: ["server"] }],
  chatCommand: "", chatModel: "", chatLanguage: "한국어",
};

export interface FakeBackend extends Backend {
  files: Map<string, string>;
  /** What hover and highlights say, by "path:line:col" of where they are asked; without one they are unavailable. */
  hovers: Map<string, Partial<HoverAnswer>>;
  same: Map<string, Partial<HighlightAnswer>>;
  /** What problems says, by path, and folderProblems, by "lang:" and the language; without one it is noCheck. */
  found: Map<string, Partial<ProblemAnswer>>;
  /** The languages checkNow was called with. */
  checks: Lang[];
  /** Tell the screen to ask for problems again, as the core does. */
  problemsMoved(lang: Lang): void;
  /** Library sources by absolute path: what readOutside gives. */
  library: Map<string, { content: string; label: string; rel: string; lang: string }>;
  images: Map<string, RepoImage>;
  /** The paths of askReasons that something would have been sent for, one for each call. */
  sent: string[];
  /** What askReasons says in the place of its own answer; may wait. */
  onAsk: ((path: string, rows: ReasonRow[]) => Partial<AskedReasons> | Promise<Partial<AskedReasons>> | null) | null;
  /** What setPlaces kept, by folder. */
  placesOf: Map<string, Places>;
  /** The file of watchSide. */
  side: string;
  /** Choose an item of the 보기 menu. */
  menu(c: MenuCommand): void;
  /** How often the path of the settings file was copied. */
  copied: number;
  /** Change a file and notify like the Go watcher would. */
  change(path: string, content: string | null): void;
  /** What the made-up commits hold; the last one is HEAD. */
  commits: { row: CommitRow; files: Record<string, string>; body: string[] }[];
  /** Commit the files as they are now. */
  commit(subject: string, body?: string[]): void;
  marks: Map<string, FileMarks>;
  /** what was read of commits */
  commitMarks: Map<string, FileMarks>;
  /** The texts kept, by path, key and the hashes of the mark they were kept with. */
  kept: Map<string, string>;
  watching: boolean;
}

/** A small made-up job of an agent: what the base holds, and what is there now. */
export const sampleOld: Record<string, string> = {
  "src/pot.rs": `use std::fmt;

/// How much fits.
const MAX: u32 = 8;

pub struct Pot {
    level: u32,
}

impl Pot {
    /// Fills the pot.
    pub fn fill(&mut self, n: u32) -> Result<(), Full> {
        if n > MAX {
            return Err(Full);
        }
        self.level = n;
        Ok(())
    }

    /// Pours one cup.
    pub fn pour(&mut self) -> u32 {
        self.level -= 1;
        self.level
    }

    fn drain(&mut self) {
        self.level = 0;
    }
}

impl fmt::Display for Pot {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        write!(f, "{} cups", self.level)
    }
}
`,
  "src/brew.py": `import time


def brew(pot, minutes):
    """Waits, then pours."""
    time.sleep(minutes * 60)
    return pot.pour()


class Timer:
    limit = 5

    def left(self):
        return self.limit
`,
  "tests/pot_test.rs": `#[test]
fn fills() {
    assert!(true);
}
`,
  "docs/tea.md": `# Tea

Boil the water.
Wait.

One.
Two.
Three.
Four.
Five.
Six.
Pour.
`,
  "src/old.rs": "pub fn unused() {}\n",
  "Cargo.lock": "version = 3\n",
};

export const sampleNew: Record<string, string> = {
  "src/pot.rs": sampleOld["src/pot.rs"]
    .replace("if n > MAX {", "if n >= MAX {")
    .replace("        self.level -= 1;\n", "        // never below zero\n        self.level = self.level.saturating_sub(1);\n")
    .replace("    fn drain(&mut self) {\n        self.level = 0;\n    }\n", "    pub fn is_empty(&self) -> bool {\n        self.level == 0\n    }\n"),
  "src/brew.py": sampleOld["src/brew.py"].replace("Waits, then pours.", "Waits, then pours one cup.").replace("limit = 5", "limit = 4"),
  "src/cup.rs": "/// A cup.\npub struct Cup;\n\nimpl Cup {\n    pub fn new() -> Cup {\n        Cup\n    }\n}\n",
  "tests/pot_test.rs": sampleOld["tests/pot_test.rs"].replace("assert!(true)", "assert_eq!(1 + 1, 2)"),
  "docs/tea.md": sampleOld["docs/tea.md"].replace("Pour.", "Pour slowly."),
  "Cargo.lock": "version = 4\n",
};

/** `old`: the files of the one commit there is; without it the folder is no git repository. */
export function fakeBackend(files: Record<string, string> = {}, opened = true, old?: Record<string, string>): FakeBackend {
  const map = new Map(Object.entries(files));
  const listeners = new Set<(p: string) => void>();
  let repoOpen = opened;
  const text = (p: string, c: string): FileData => ({
    path: p, kind: "text", size: c.length, content: c, invalidUtf8: false, invalidBytes: 0,
    lineEnding: c.includes("\n") ? "lf" : "", hash: sha256(c), modTime: 0,
  });
  const read = (p: string): FileData => {
    const c = map.get(p);
    if (c !== undefined) return text(p, c);
    return { path: p, kind: "missing", size: 0, content: "", invalidUtf8: false, invalidBytes: 0, lineEnding: "", hash: "", modTime: 0 };
  };
  const moved = new Set<() => void>();
  let root = "/repo";
  const hovers: FakeBackend["hovers"] = new Map();
  const same: FakeBackend["same"] = new Map();
  const found: FakeBackend["found"] = new Map();
  const library: FakeBackend["library"] = new Map();
  const images = new Map<string, RepoImage>();
  const placesOf = new Map<string, Places>();
  const problemListeners = new Set<(m: { lang: Lang }) => void>();
  const menuListeners = new Set<(c: MenuCommand) => void>();
  let view: ViewSettings = { wrap: true, minimap: true, docTypeset: true, hover: true, sameName: true, problems: "auto" };
  let screen: ScreenSettings = { codeSize: 0, reopen: true };
  const marks = new Map<string, FileMarks>();
  const commitMarks = new Map<string, FileMarks>();
  const kept = new Map<string, string>();
  /** as the core: by path and key the marks that others took the place of */
  const past = new Map<string, FileMarks[string][]>();
  const slot = (path: string, key: string, hashes: string[]) => [path, key, ...hashes].join("\n");
  const bytes = () => [...new Set(kept.values())].reduce((n, t) => n + t.length, 0);
  const commits: FakeBackend["commits"] = [];
  const commit = (subject: string, held: Record<string, string>, body: string[] = []) => {
    const n = commits.length + 1;
    const row = { hash: sha256(`${n} ${subject}`).slice(0, 40), parents: n > 1 ? [commits[n - 2].row.hash] : [], at: 1_766_000_000 + n * 600, author: "sample", subject };
    commits.push({ row, files: held, body });
  };
  if (old) commit("Pour tea", old);
  let base = "";
  let trusted = !!old;
  /** what a commit view shows on each side, by path */
  let shown: { old: Record<string, string>; now: Record<string, string> } | null = null;
  const tokenOf = (path: string) => {
    if (!shown) return map.has(path) ? sha256(map.get(path)!) : "gone";
    return [shown.old[path], shown.now[path]].map((t) => (t === undefined ? "-" : sha256(t).slice(0, 40))).join(":");
  };
  let set: ChangeSet = { id: 0, scope: "work", state: "none", reason: "", base: "", head: "", ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" };
  const at = () => commits.find((c) => c.row.hash === base) ?? commits[0];
  const linesOf = (t: string | undefined) => (t ? t.split(/\r\n?|\n/) : []);
  /** For each line of now, the place of the commit up to `head` that wrote it, or -1. */
  const blame = (path: string, now: string[], head: number): number[] => {
    const by = now.map(() => -1);
    let ids = now.map((_, i) => i), lines = now;
    for (let i = head; i >= 0; i--) {
      const was = linesOf(commits[i].files[path]), next: number[] = [];
      matchLines(was, lines).forEach((o, n) => { if (o >= 0) by[(next[o] = ids[n])] = i; });
      lines = was;
      ids = was.map((_, o) => next[o] ?? -1);
      // a line of the commit that is not there now any more is nobody's
      const kept = ids.flatMap((id, o) => (id < 0 ? [] : [o]));
      lines = kept.map((o) => was[o]);
      ids = kept.map((o) => ids[o]);
    }
    return by;
  };
  let panel: ChatPanelState = { open: false, width: 400, noticed: false, reasonsNoticed: false };
  /** as the core: by the changed lines and what there is to pick from */
  const picked = new Map<string, AskedReason>();
  const nothing: AskedReason = { state: "unasked", from: "", at: "", quote: "", gloss: "", cut: 0, shown: { commits: 0, comments: 0, tests: 0 }, model: "" };
  /** The answers for rows; asks: those not known are made up. The first thing written is picked, a file with "none" in its path has none. */
  const askedFor = async (id: number, path: string, token: string, rows: ReasonRow[], asks: boolean): Promise<AskedReasons> => {
    const out: AskedReasons = { state: "ok", reason: "", stop: false, asked: 0, rows: [] };
    const olds = linesOf((shown?.old ?? at().files)[path]), nows = linesOf(shown ? shown.now[path] : map.get(path));
    for (const r of rows) {
      const why = await fake.changeReasons(id, path, token, r.name, r.hunks);
      if (why.state !== "ok") return { ...out, state: why.state, reason: why.reason };
      out.rows.push(r.groups.map((g): AskedReason => {
        if (/(^|\/)\.env/.test(path)) return { ...nothing, state: "closed" };
        const cs = [...new Set(g.hunks.flatMap((h) => why.hunks[h].commits))].map((c) => why.commits[c]).filter((c) => c.body.length);
        const commits = cs.flatMap((c) => [c.title, ...c.body.join("\n").split(/\n\n+/)].map((quote) => ({ from: "commit" as const, at: c.hash, quote })));
        const comments = g.comments.map((c) => ({ from: "comment" as const, at: String(c.from), quote: nows.slice(c.from - 1, c.to).map((l) => l.trim()).join("\n") }));
        const tests = why.tests.map((t) => ({ from: "test" as const, at: t.name, quote: t.name }));
        const all = [...commits, ...comments, ...tests], shown = { commits: commits.length, comments: comments.length, tests: tests.length };
        if (!all.length) return nothing;
        const key = JSON.stringify([g.hunks.map((h) => r.hunks[h]).map((h) => [olds.slice(h.oldFrom - 1, h.oldTo), nows.slice(h.newFrom - 1, h.newTo)]), all.map((e) => e.quote)]);
        if (!picked.has(key)) {
          if (!asks) return { ...nothing, shown };
          out.asked++;
          const e = commits[1] ?? all[0];
          picked.set(key, /none/.test(path) ? { ...nothing, state: "none", shown, model: "claude-made-up-1" } : { ...e, state: "picked", gloss: `지어낸 풀이: ${e.quote.split("\n")[0]}`, cut: 0, shown, model: "claude-made-up-1" });
        }
        return picked.get(key)!;
      }));
    }
    if (out.asked) fake.sent.push(path);
    return out;
  };
  const testNames = (t: string | undefined) => new Map([...(t ?? "").matchAll(/#\[test\]\s*fn (\w+)[^]*?\n\}|def (test_\w+)[^]*?(?=\ndef |$)/g)]
    .map((m) => [m[1] ?? m[2], { text: m[0], line: t!.slice(0, m.index + m[0].search(/fn |def /)).split("\n").length }]));
  const fake: FakeBackend = {
    kind: "fake",
    commits,
    marks,
    commitMarks,
    kept,
    watching: false,
    commit(subject, body) { commit(subject, Object.fromEntries(map), body); moved.forEach((cb) => cb()); },
    changes: async (b) => {
      const head = commits[commits.length - 1]?.row.hash ?? "";
      const id = set.id + 1;
      shown = null;
      const none = { id, scope: "work" as const, reason: "", base: "", head, ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" };
      if (!commits.length) return (set = { ...none, state: "none" });
      if (!trusted) return (set = { ...none, state: "untrusted" });
      base = b || base || head;
      const was = at().files;
      const files: ChangeSet["files"] = [];
      for (const path of [...new Set([...Object.keys(was), ...map.keys(), ...marks.keys()])].sort()) {
        const a = was[path], n = map.get(path);
        const kind = a === n ? "same" as const : a === undefined ? "added" as const : n === undefined ? "removed" as const : "changed" as const;
        const marked = Object.values(marks.get(path) ?? {}).some((m) => m.base === base);
        if (kind !== "same" || marked) files.push({ path, oldPath: "", kind, reason: "", fold: /\.lock$/.test(path) ? "lock" : "" });
      }
      return (set = { ...none, state: "ok", base, ahead: commits.length - 1 - commits.indexOf(at()), files });
    },
    recentCommits: async (more) => commits.map((c) => c.row).reverse().slice(0, more ? 1000 : 100),
    commitChanges: async (chosen) => {
      const last = chosen[0], first = chosen[chosen.length - 1];
      const a = commits.findIndex((c) => c.row.hash === first), z = commits.findIndex((c) => c.row.hash === last);
      if (a < 0 || z < 0) throw new Error("commit not offered");
      const none = { id: set.id + 1, scope: "commits" as const, reason: "", base: commits[a - 1]?.row.hash ?? "", head: last, ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" };
      if (!trusted) return (set = { ...none, state: "untrusted" });
      if (a > z) return (set = { ...none, state: "failed", reason: "고른 커밋들이 이어져 있지 않습니다" });
      const sides = (shown = { old: commits[a - 1]?.files ?? {}, now: commits[z].files });
      const files = [...new Set([...Object.keys(sides.old), ...Object.keys(sides.now)])].sort().flatMap((path): ChangeSet["files"] => {
        const o = sides.old[path], n = sides.now[path];
        return o === n ? [] : [{ path, oldPath: "", kind: o === undefined ? "added" : n === undefined ? "removed" : "changed", reason: "", fold: /\.lock$/.test(path) ? "lock" : "" }];
      });
      return (set = { ...none, state: "ok", files });
    },
    changeText: async (id, path) => {
      const empty = { reason: "", old: null, new: null, oldLink: "", newLink: "", token: "" };
      if (!trusted) return { ...empty, state: "untrusted" };
      if (id !== set.id) return { ...empty, state: "old" };
      if (shown) {
        const side = (t: string | undefined) => (t === undefined ? null : text(path, t));
        return { ...empty, state: "ok", old: side(shown.old[path]), new: side(shown.now[path]), token: tokenOf(path) };
      }
      const a = at().files[path];
      const now = map.has(path) ? read(path) : null;
      return { ...empty, state: "ok", old: a === undefined ? null : text(path, a), new: now, token: now?.hash ?? "gone" };
    },
    readMarks: async (_set, paths) => {
      const of = shown ? commitMarks : marks;
      return Object.fromEntries(paths.flatMap((p) => (of.has(p) ? [[p, of.get(p)!]] : [])));
    },
    readText: async (id, path, key) => (id !== set.id || shown || !trusted ? null : kept.get(slot(path, key, marks.get(path)?.[key]?.hashes ?? [])) ?? null),
    keptTexts: async () => ({ here: bytes(), all: bytes() }),
    clearTexts: async () => kept.clear(),
    setRead: async (id, path, token, units, undo) => {
      if (id !== set.id || token !== tokenOf(path)) return "stale";
      const of = shown ? commitMarks : marks;
      const m = { ...of.get(path) };
      for (const [k, hashes] of Object.entries(units)) {
        const list = past.get(`${path}\n${k}`) ?? [], last = list.at(-1);
        if (!shown && undo && last && [...last.hashes].sort().join() === [...hashes].sort().join()) {
          list.pop();
          if (hashes.length) m[k] = last;
          else delete m[k];
          continue;
        }
        if (!shown && !undo) past.set(`${path}\n${k}`, [...list, m[k] ?? { hashes: [], base: "" }]);
        // a mark that is what it was before has the text it had then
        if (!shown && map.has(path) && !kept.has(slot(path, k, hashes))) kept.set(slot(path, k, hashes), map.get(path)!);
        if (hashes.length) m[k] = { hashes, base: shown ? "" : set.base };
        else delete m[k];
      }
      of.set(path, m);
      return "saved";
    },
    changeReasons: async (id, path, token, name, hunks) => {
      const none = { reason: "", hunks: [], commits: [], tests: [], moreTests: 0 };
      if (!trusted || id !== set.id || token !== tokenOf(path)) return { ...none, state: "old" };
      if (!set.files.some((f) => f.path === path)) throw new Error("path not offered");
      const olds = shown?.old ?? at().files, nows = shown?.now ?? Object.fromEntries(map);
      const from = commits.findIndex((c) => c.row.hash === set.base); // -1: before the first
      const head = shown ? commits.findIndex((c) => c.row.hash === set.head) : commits.length - 1;
      const by = blame(path, linesOf(nows[path]), head);
      const used: number[] = [];
      const place = (c: number) => (used.includes(c) || used.push(c), used.indexOf(c));
      const answers = hunks.map((h) => {
        const a = { commits: [] as number[], uncommitted: 0, before: 0, unknown: 0, removedBy: "" as "" | "unknown" };
        if (!h.newFrom) {
          if (shown && head - from === 1) a.commits.push(place(head));
          else a.removedBy = "unknown";
        } else for (const c of by.slice(h.newFrom - 1, h.newTo)) {
          if (c < 0) a.uncommitted++;
          else if (c <= from) a.before++;
          else if (!a.commits.includes(place(c))) a.commits.push(place(c));
        }
        return a;
      });
      const tests = set.files.flatMap((f) => {
        const was = testNames(olds[f.path]);
        return [...testNames(nows[f.path])].flatMap(([t, { text, line }]) =>
          was.has(t) || !name || !new RegExp(`\\b${name.replace(/\W/g, "\\$&")}\\b`).test(text) ? [] : [{ name: t, path: f.path, line }]);
      });
      return {
        ...none, state: "ok", hunks: answers, tests: tests.slice(0, 10), moreTests: Math.max(0, tests.length - 10),
        commits: used.map((c) => ({ hash: commits[c].row.hash, title: commits[c].row.subject, body: commits[c].body, more: 0, titleOnly: false })),
      };
    },
    sent: [],
    onAsk: null,
    askReasons: async (id, path, token, rows) => {
      if (!panel.reasonsNoticed) throw new Error("not told where it goes");
      const own = await fake.onAsk?.(path, rows);
      return own ? { state: "ok", reason: "", stop: false, asked: 0, rows: [], ...own } : askedFor(id, path, token, rows, true);
    },
    knownReasons: (id, path, token, rows) => askedFor(id, path, token, rows, false),
    stopReasons: async () => {},
    setBase: async (b) => { base = b; },
    watchChanges: async (on) => { fake.watching = on; },
    onChangesMoved(cb) { moved.add(cb); return () => moved.delete(cb); },
    titleBar: false,
    toggleMaximise: () => {},
    dragWindow: () => {},
    isFullscreen: async () => false,
    files: map,
    hovers,
    same,
    found,
    checks: [],
    problemsMoved(lang) { problemListeners.forEach((cb) => cb({ lang })); },
    library,
    images,
    placesOf,
    side: "",
    menu(c) { menuListeners.forEach((cb) => cb(c)); },
    copied: 0,
    info: async () => ({ name: "code-reader", initialRepo: repoOpen ? "/repo" : "", settingsError: "", reopen: "" }),
    typography: async () => defaultTypography,
    openRepo: async (p) => { repoOpen = true; root = p; return { name: p.split("/").pop() || p, path: p }; },
    pickRepo: async () => "",
    currentRepo: async () => (repoOpen ? { name: root.split("/").pop() || root, path: root } : null),
    recentRepos: async () => [],
    listFiles: async () => ({ files: [...map.keys()], source: "walk", truncated: false }),
    readFile: async (p) => read(p),
    watchFile: async () => {},
    watchSide: async (p) => { fake.side = p; },
    readOutside: async (path) => {
      const f = library.get(path);
      if (!f) throw new Error("언어 서버의 답에 없는 파일입니다");
      return { ...text(path, f.content), outside: { path, label: f.label, rel: f.rel, lang: f.lang } };
    },
    readImage: async (path) => images.get(path)
      ?? { path, hash: "", mime: "", size: 0, width: 0, height: 0, data: null, reason: map.has(path) ? "notImage" : "missing" },
    places: async () => {
      const p = placesOf.get(root) ?? noPlaces;
      const there = (path: string) => (map.has(path) ? path : "");
      return structuredClone({ ...p, tabs: p.tabs.filter((t) => map.has(t.path)), files: p.files.filter((f) => map.has(f.path)), active: there(p.active), side: there(p.side) });
    },
    setPlaces: async (of, p) => { if (of === root) placesOf.set(root, JSON.parse(JSON.stringify(p))); },
    setTitle: async () => {},
    onFileChanged(cb) { listeners.add(cb); return () => listeners.delete(cb); },
    trust: async () => ({ path: "/repo", trusted, policy: "ask-once-per-folder", consequences: [] }),
    setTrust: async (on) => (trusted = on, { path: "/repo", trusted: on, policy: "ask-once-per-folder", consequences: [] }),
    languages: async () => [],
    definition: async () => noAnswer,
    references: async () => noAnswer,
    implementation: async () => noAnswer,
    outline: async () => ({ state: "unavailable", reason: "no language server", server: noServer, symbols: [] }),
    symbols: async () => ({ state: "unavailable", reason: "no language server", server: noServer, symbols: [] }),
    onLangStatus() { return () => {}; },
    onLangChanged() { return () => {}; },
    calls: async () => ({ state: "unavailable", reason: "no language server", server: noServer, edges: [], outside: 0, asked: 0 }),
    types: async () => ({ state: "unavailable", reason: "no language server", server: noServer, edges: [], outside: 0, asked: 0 }),
    modules: async (lang, path) => ({ state: "unavailable", reason: "no language server", server: noServer, lang, path, dir: false, files: [], edges: [], outside: 0, seen: 0, total: 0, asked: 0 }),
    onModules() { return () => {}; },
    hover: async (p, line, col) => ({
      state: hovers.has(`${p}:${line}:${col}`) ? "final" : "unavailable", server: noServer, text: "", lang: "", truncated: false, places: [],
      start: { line, col }, end: { line, col }, ...hovers.get(`${p}:${line}:${col}`),
    }),
    highlights: async (p, line, col) => ({
      state: same.has(`${p}:${line}:${col}`) ? "final" : "unavailable", server: noServer, hash: map.has(p) ? sha256(map.get(p)!) : "", items: [],
      truncated: false, ...same.get(`${p}:${line}:${col}`),
    }),
    problems: async (p) => ({ ...noCheck, ...found.get(p) }),
    folderProblems: async (lang) => ({ ...noCheck, ...found.get(`lang:${lang}`) }),
    checkNow: async (lang) => { fake.checks.push(lang); },
    onProblems(cb) { problemListeners.add(cb); return () => problemListeners.delete(cb); },
    useCounts: async (_p, at) => ({ server: noServer, asked: 0, counts: at.map((p) => ({ ...p, state: "unavailable" as const, count: 0 })) }),
    inlayTypes: async () => ({ state: "unavailable", server: noServer, hints: [] }),
    semantic: async () => ({ state: "unavailable", server: noServer, marks: [] }),
    lastAuthors: async (_p, hash) => ({ state: "none", hash, items: [] }),
    onGitChanged() { return () => {}; },
    inlays: async () => ({ useCounts: true, inferredTypes: true, lastAuthor: true }),
    setInlays: async (v) => v,
    view: async () => ({ ...view }),
    setView: async (v) => ({ ...(view = { ...v }) }),
    screen: async () => ({ ...screen }),
    setCodeSize: async (px) => {
      if (px !== 0 && !(px >= 10 && px <= 32)) throw new Error("글자 크기는 10에서 32까지입니다");
      return { ...(screen = { ...screen, codeSize: px }) };
    },
    setReopen: async (on) => ({ ...(screen = { ...screen, reopen: on }) }),
    settingsInfo: async () => structuredClone(sampleSettings),
    copySettingsPath: async () => { fake.copied++; },
    onMenu(cb) { menuListeners.add(cb); return () => menuListeners.delete(cb); },
    search: async () => 0,
    cancelSearch: async () => {},
    onSearchResults() { return () => {}; },
    onSearchDone() { return () => {}; },
    chatState: async () => ({ turn: 0, going: false, resumed: false, earlier: null }),
    chatAsk: async () => { throw new Error("no Claude Code here"); },
    chatAttach: async (q) => ({ path: q.path, secret: false, visible: q.visible, selected: q.selection, bytes: 0, cut: false }),
    chatStop: async () => {},
    chatNew: async () => ({ turn: 0, going: false, resumed: false, earlier: null }),
    chatResume: async () => { throw new Error("no conversation"); },
    onChat() { return () => {}; },
    checkPlaces: async (ps) => ps.map((p) => {
      const n = map.get(p.path)?.split("\n").length ?? 0;
      const reason = !n ? "file" as const : p.from < 1 || p.to > n || p.from > p.to ? "lines" as const : "" as const;
      return { ...p, ok: !reason, rel: reason ? "" : p.path, reason, hash: reason ? "" : sha256(map.get(p.path)!) };
    }),
    chatPanel: async () => panel,
    setChatPanel: async (p) => (panel = p),
    change(p, content) {
      if (content === null) map.delete(p); else map.set(p, content);
      listeners.forEach((cb) => cb(p));
      moved.forEach((cb) => cb());
    },
  };
  return fake;
}
