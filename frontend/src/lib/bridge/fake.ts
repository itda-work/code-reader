// In-memory backend for unit tests and for opening the screen without an app.
import type { Answer, Backend, FileData, LangStatus, TypographyInfo } from "./types";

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

export interface FakeBackend extends Backend {
  files: Map<string, string>;
  /** Change a file and notify like the Go watcher would. */
  change(path: string, content: string | null): void;
}

export function fakeBackend(files: Record<string, string> = {}, opened = true): FakeBackend {
  const map = new Map(Object.entries(files));
  const listeners = new Set<(p: string) => void>();
  let repoOpen = opened;
  const read = (p: string): FileData => {
    const c = map.get(p);
    if (c === undefined)
      return { path: p, kind: "missing", size: 0, content: "", invalidUtf8: false, invalidBytes: 0, lineEnding: "", hash: "", modTime: 0 };
    return {
      path: p, kind: "text", size: c.length, content: c, invalidUtf8: false, invalidBytes: 0,
      lineEnding: c.includes("\n") ? "lf" : "", hash: String(c.length) + ":" + c.slice(0, 16), modTime: 0,
    };
  };
  return {
    kind: "fake",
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
    trust: async () => ({ path: "/repo", trusted: false, policy: "ask-once-per-folder", consequences: [] }),
    setTrust: async (on) => ({ path: "/repo", trusted: on, policy: "ask-once-per-folder", consequences: [] }),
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
    },
  };
}
