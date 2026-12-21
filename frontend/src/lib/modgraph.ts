// The module picture's model (no DOM, unit-tested). Module answers
// (internal/lsp/modules.go) come per file or folder and side; they are turned
// into the relation picture's answers (lib/graph.ts), so drawing, unfolding,
// keeping in view and back/forward are the call picture's own.
//
// A node is a file, or with folders grouped a folder: the folder a file is
// directly in. Grouped, the edge between two folders is the edges of the
// files in them taken together, and its count is the sum of their places;
// relations inside one folder are not drawn. A module outside the folder is
// named only and folds into "밖 N개" on each side.
import type { Location, ModAnswer, RelAnswer, RelEdge, RelNode, RelSide } from "./bridge/types";

/** The folder a file is directly in ("." at the top). */
export function dirOf(p: string): string {
  const i = p.lastIndexOf("/");
  return i < 0 ? "." : p.slice(0, i);
}

const baseOf = (p: string) => p.slice(p.lastIndexOf("/") + 1);

const top = (p: string): Location => ({ path: p, start: { line: 1, col: 0 }, end: { line: 1, col: 0 } });

/** A file as a node: its name, its folder under it. */
export function fileNode(path: string): RelNode {
  const d = dirOf(path);
  return { name: baseOf(path), kind: "file", container: d === "." ? "(맨 위)" : d, location: top(path) };
}

/** A folder as a node. */
export function folderNode(dir: string): RelNode {
  const parent = dir === "." ? "" : dirOf(dir);
  return {
    name: dir === "." ? "./" : baseOf(dir) + "/", kind: "folder", container: dir === "." ? "맨 위 폴더" : parent === "." ? "(맨 위)" : parent,
    location: top(dir),
  };
}

export const isFolder = (n: RelNode | undefined) => n?.kind === "folder";

function outsideNode(name: string, outside: string): RelNode {
  return { name: name || baseOf(outside), kind: "module", location: { outside, start: { line: 1, col: 0 }, end: { line: 1, col: 0 } } };
}

const siteKey = (l: Location) => `${l.path}:${l.start.line}:${l.start.col}`;

/**
 * One side of a module answer as a relation answer for node. A file node
 * shows the files at the other end; a folder node shows their folders, the
 * places of each folder's edges together, without the folder itself.
 */
export function toRel(a: ModAnswer, side: RelSide, node: RelNode): RelAnswer {
  const base: RelAnswer = { state: a.state, reason: a.reason, server: a.server, root: a.gone ? undefined : node, gone: a.gone, edges: [], outside: 0, asked: a.asked };
  if (a.state === "collecting") return { ...base, seen: a.seen, total: a.total };
  if (a.state !== "final") return base;
  const grouped = isFolder(node);
  const self = node.location.path ?? "";
  const by = new Map<string, { node: RelNode; sites: Map<string, Location> }>();
  for (const e of a.edges) {
    let key: string, other: RelNode;
    if (e.to.outside) {
      key = "@" + e.to.outside;
      other = outsideNode(e.to.name ?? "", e.to.outside);
    } else {
      const file = side === "out" ? e.to.path! : e.from;
      if (grouped) {
        const d = dirOf(file);
        if (d === self) continue; // inside one folder
        key = d;
        other = folderNode(d);
      } else {
        if (file === self) continue;
        key = file;
        other = fileNode(file);
      }
    }
    let g = by.get(key);
    if (!g) by.set(key, (g = { node: other, sites: new Map() }));
    for (const s of e.sites) g.sites.set(siteKey(s), s);
  }
  const edges: RelEdge[] = [...by.values()].map((g) => ({
    node: g.node,
    sites: [...g.sites.values()].sort((x, y) => (x.path ?? "").localeCompare(y.path ?? "") || x.start.line - y.start.line || x.start.col - y.start.col),
  }));
  edges.sort((x, y) => {
    const ox = !x.node.location.path, oy = !y.node.location.path;
    if (ox !== oy) return ox ? 1 : -1;
    return (x.node.location.path ?? x.node.location.outside ?? "").localeCompare(y.node.location.path ?? y.node.location.outside ?? "");
  });
  return { ...base, edges, outside: edges.filter((e) => !e.node.location.path).length };
}

/** The language of a folder: the one most of the files directly in it are in, else most of those below it. */
export function folderLang(files: string[], dir: string, langOf: (p: string) => string): string {
  const count = (pick: (f: string) => boolean) => {
    const n = new Map<string, number>();
    for (const f of files) {
      const l = langOf(f);
      if (l && pick(f)) n.set(l, (n.get(l) ?? 0) + 1);
    }
    return [...n.entries()].sort((a, b) => b[1] - a[1])[0]?.[0] ?? "";
  };
  return count((f) => dirOf(f) === dir) || count((f) => dir === "." || f.startsWith(dir + "/"));
}

export const MODULE_LIMIT =
  "이름으로 가리킨 모듈만. 다시 내보낸 것은 거쳐 온 파일로 이어진다. 꺼진 조건(cfg)의 import도 든다. 동적 import와 매크로가 만든 모듈은 빠진다.";
