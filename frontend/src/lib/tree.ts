// File tree from a flat path list, and the rows visible for a set of open folders.

export interface TreeNode {
  name: string;
  path: string; // "" for the root
  dir: boolean;
  children: TreeNode[];
}

export interface Row {
  node: TreeNode;
  depth: number;
}

function cmp(a: TreeNode, b: TreeNode): number {
  if (a.dir !== b.dir) return a.dir ? -1 : 1;
  const x = a.name.toLowerCase();
  const y = b.name.toLowerCase();
  return x < y ? -1 : x > y ? 1 : a.name < b.name ? -1 : a.name > b.name ? 1 : 0;
}

export function buildTree(paths: string[]): TreeNode {
  const root: TreeNode = { name: "", path: "", dir: true, children: [] };
  const dirs = new Map<string, TreeNode>([["", root]]);
  const dirOf = (path: string): TreeNode => {
    let d = dirs.get(path);
    if (d) return d;
    const cut = path.lastIndexOf("/");
    const parent = dirOf(cut < 0 ? "" : path.slice(0, cut));
    d = { name: path.slice(cut + 1), path, dir: true, children: [] };
    parent.children.push(d);
    dirs.set(path, d);
    return d;
  };
  for (const p of paths) {
    const cut = p.lastIndexOf("/");
    const parent = dirOf(cut < 0 ? "" : p.slice(0, cut));
    parent.children.push({ name: p.slice(cut + 1), path: p, dir: false, children: [] });
  }
  for (const d of dirs.values()) d.children.sort(cmp);
  return root;
}

export function visibleRows(root: TreeNode, open: Set<string>): Row[] {
  const rows: Row[] = [];
  const walk = (n: TreeNode, depth: number) => {
    for (const c of n.children) {
      rows.push({ node: c, depth });
      if (c.dir && open.has(c.path)) walk(c, depth + 1);
    }
  };
  walk(root, 0);
  return rows;
}

/** Folder paths that must be open for `path` to be visible. */
export function ancestors(path: string): string[] {
  const out: string[] = [];
  let i = path.indexOf("/");
  while (i >= 0) {
    out.push(path.slice(0, i));
    i = path.indexOf("/", i + 1);
  }
  return out;
}
