// In-memory backend for unit tests and for opening the screen without an app.
import type { Answer, Backend, ChangeSet, CommitRow, FileData, FileMarks, LangStatus, TypographyInfo } from "./types";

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

const fnv = (s: string) => {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 0x01000193);
  return (h >>> 0).toString(16);
};

const noServer: LangStatus = { lang: "", server: "", state: "missing", restarts: 0, gen: 0 };
const noAnswer: Answer = { state: "unavailable", reason: "no language server", server: noServer, items: [], outside: 0 };

export interface FakeBackend extends Backend {
  files: Map<string, string>;
  /** Change a file and notify like the Go watcher would. */
  change(path: string, content: string | null): void;
  /** What the made-up commits hold; the last one is HEAD. */
  commits: { row: CommitRow; files: Record<string, string> }[];
  /** Commit the files as they are now. */
  commit(subject: string): void;
  marks: Map<string, FileMarks>;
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
    lineEnding: c.includes("\n") ? "lf" : "", hash: `${c.length}:${fnv(c)}`, modTime: 0,
  });
  const read = (p: string): FileData => {
    const c = map.get(p);
    if (c !== undefined) return text(p, c);
    return { path: p, kind: "missing", size: 0, content: "", invalidUtf8: false, invalidBytes: 0, lineEnding: "", hash: "", modTime: 0 };
  };
  const moved = new Set<() => void>();
  const marks = new Map<string, FileMarks>();
  const commits: FakeBackend["commits"] = [];
  const commit = (subject: string, held: Record<string, string>) => {
    const n = commits.length + 1;
    const row = { hash: n.toString(16).padStart(40, "a1b2c3d4e5"), parents: n > 1 ? [commits[n - 2].row.hash] : [], at: 1_766_000_000 + n * 600, author: "sample", subject };
    commits.push({ row, files: held });
  };
  if (old) commit("Pour tea", old);
  let base = "";
  let trusted = !!old;
  let set: ChangeSet = { id: 0, state: "none", reason: "", base: "", head: "", ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" };
  const at = () => commits.find((c) => c.row.hash === base) ?? commits[0];
  return {
    kind: "fake",
    commits,
    marks,
    commit(subject) { commit(subject, Object.fromEntries(map)); moved.forEach((cb) => cb()); },
    changes: async (b) => {
      const head = commits[commits.length - 1]?.row.hash ?? "";
      const id = set.id + 1;
      const none = { id, reason: "", base: "", head, ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" };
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
    recentCommits: async () => commits.map((c) => c.row).reverse(),
    changeText: async (id, path) => {
      const empty = { reason: "", old: null, new: null, oldLink: "", newLink: "", token: "" };
      if (!trusted) return { ...empty, state: "untrusted" };
      if (id !== set.id) return { ...empty, state: "old" };
      const a = at().files[path];
      const now = map.has(path) ? read(path) : null;
      return { ...empty, state: "ok", old: a === undefined ? null : text(path, a), new: now, token: now?.hash ?? "gone" };
    },
    readMarks: async (paths) => Object.fromEntries(paths.flatMap((p) => (marks.has(p) ? [[p, marks.get(p)!]] : []))),
    setRead: async (id, path, token, units) => {
      if (id !== set.id || token !== (map.has(path) ? read(path).hash : "gone")) return "stale";
      const m = { ...marks.get(path) };
      for (const [k, hashes] of Object.entries(units)) {
        if (hashes.length) m[k] = { hashes, base: set.base };
        else delete m[k];
      }
      marks.set(path, m);
      return "saved";
    },
    setBase: async (b) => { base = b; },
    watchChanges: async () => {},
    onChangesMoved(cb) { moved.add(cb); return () => moved.delete(cb); },
    titleBar: false,
    toggleMaximise: () => {},
    dragWindow: () => {},
    isFullscreen: async () => false,
    files: map,
    info: async () => ({ name: "code-reader", initialRepo: repoOpen ? "/repo" : "", settingsError: "" }),
    typography: async () => defaultTypography,
    openRepo: async (p) => { repoOpen = true; return { name: p.split("/").pop() || p, path: p }; },
    pickRepo: async () => "",
    currentRepo: async () => (repoOpen ? { name: "repo", path: "/repo" } : null),
    recentRepos: async () => [],
    listFiles: async () => ({ files: [...map.keys()], source: "walk", truncated: false }),
    readFile: async (p) => read(p),
    watchFile: async () => {},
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
    useCounts: async (_p, at) => ({ server: noServer, asked: 0, counts: at.map((p) => ({ ...p, state: "unavailable" as const, count: 0 })) }),
    inlayTypes: async () => ({ state: "unavailable", server: noServer, hints: [] }),
    semantic: async () => ({ state: "unavailable", server: noServer, marks: [] }),
    lastAuthors: async (_p, hash) => ({ state: "none", hash, items: [] }),
    onGitChanged() { return () => {}; },
    inlays: async () => ({ useCounts: true, inferredTypes: true, lastAuthor: true }),
    setInlays: async (v) => v,
    view: async () => ({ wrap: true, minimap: true, docTypeset: true }),
    setView: async (v) => v,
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
      return { ...p, ok: !reason, rel: reason ? "" : p.path, reason };
    }),
    chatPanel: async () => ({ open: false, width: 400, noticed: false }),
    setChatPanel: async (p) => p,
    change(p, content) {
      if (content === null) map.delete(p); else map.set(p, content);
      listeners.forEach((cb) => cb(p));
      moved.forEach((cb) => cb());
    },
  };
}
