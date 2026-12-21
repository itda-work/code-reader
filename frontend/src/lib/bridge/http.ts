// Test transport: the real Go core behind tools/harness, over HTTP + SSE.
import type { Backend, LangChanged, LangStatus } from "./types";

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  const res = await fetch(`/api/${method}`, { method: "POST", body: JSON.stringify(args) });
  const body = await res.json();
  if (body.error) throw new Error(body.error);
  return body.value as T;
}

export function httpBackend(): Backend {
  const listeners = new Set<(p: string) => void>();
  const langListeners = new Set<(s: LangStatus) => void>();
  const changeListeners = new Set<(c: LangChanged) => void>();
  let source: EventSource | null = null;
  const ensure = () => {
    if (source) return;
    source = new EventSource("/api/events");
    source.onmessage = (e) => {
      const msg = JSON.parse(e.data);
      if (msg.name === "file:changed") listeners.forEach((cb) => cb(msg.data.path));
      if (msg.name === "lsp:status") langListeners.forEach((cb) => cb(msg.data));
      if (msg.name === "lsp:changed") changeListeners.forEach((cb) => cb(msg.data));
    };
  };
  return {
    kind: "harness",
    // No window here; a test can still draw the band with ?titlebar=1.
    titleBar: new URLSearchParams(location.search).has("titlebar"),
    // counted so a test can see that a double click on the band asked for it
    toggleMaximise: () => { (window as any).__zoomCount = ((window as any).__zoomCount ?? 0) + 1; },
    isFullscreen: async () => new URLSearchParams(location.search).has("fullscreen"),
    info: () => call("Info"),
    typography: () => call("Typography"),
    openRepo: (p) => call("OpenRepo", p),
    pickRepo: () => call("PickRepo"),
    currentRepo: () => call("CurrentRepo"),
    recentRepos: async () => (await call<string[]>("RecentRepos")) ?? [],
    listFiles: async () => {
      const l = await call<any>("ListFiles");
      return { ...l, files: l.files ?? [] };
    },
    readFile: (p) => call("ReadFile", p),
    watchFile: (p, h) => call("WatchFile", p, h),
    setTitle: (t) => call("SetTitle", t),
    onFileChanged(cb) {
      ensure();
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    trust: () => call("Trust"),
    setTrust: (on) => call("SetTrust", on),
    languages: async () => (await call<LangStatus[]>("Languages")) ?? [],
    definition: (p, l, c) => call("Definition", p, l, c),
    references: (p, l, c) => call("References", p, l, c),
    implementation: (p, l, c) => call("Implementation", p, l, c),
    outline: (p) => call("Outline", p),
    symbols: (q) => call("Symbols", q),
    onLangStatus(cb) {
      ensure();
      langListeners.add(cb);
      return () => langListeners.delete(cb);
    },
    onLangChanged(cb) {
      ensure();
      changeListeners.add(cb);
      return () => changeListeners.delete(cb);
    },
  };
}
