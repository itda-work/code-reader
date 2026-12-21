// Test transport: the real Go core behind tools/harness, over HTTP + SSE.
import type { Backend } from "./types";

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  const res = await fetch(`/api/${method}`, { method: "POST", body: JSON.stringify(args) });
  const body = await res.json();
  if (body.error) throw new Error(body.error);
  return body.value as T;
}

export function httpBackend(): Backend {
  const listeners = new Set<(p: string) => void>();
  let source: EventSource | null = null;
  const ensure = () => {
    if (source) return;
    source = new EventSource("/api/events");
    source.onmessage = (e) => {
      const msg = JSON.parse(e.data);
      if (msg.name === "file:changed") listeners.forEach((cb) => cb(msg.data.path));
    };
  };
  return {
    kind: "harness",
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
  };
}
