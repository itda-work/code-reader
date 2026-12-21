// In-memory backend for unit tests and for opening the screen without an app.
import type { Backend, FileData, TypographyInfo } from "./types";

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
    change(p, content) {
      if (content === null) map.delete(p); else map.set(p, content);
      listeners.forEach((cb) => cb(p));
    },
  };
}
