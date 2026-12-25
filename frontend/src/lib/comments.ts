// The comments of a text by line, doc comments and docstrings included: from the
// tree that was parsed for the colours, or without one from how a line begins.
import type { Tree } from "@lezer/common";
import type { PaneLine } from "./changeview";
import { isDocstring } from "./cm/docComments";
import type { Group, NewComment } from "./hunks";

/** Something is said in it: not only signs such as those that open and close it. */
const SAYS = /[\p{L}\p{N}]/u;
const PYTHON = /\.(pyi?|pyw)$/i;
/** What a comment begins with, where no tree tells: the first that fits the path. Those of JSON are the ones of the rest. */
const SIGNS: [RegExp, string[]][] = [
  [/(^|\/)(\.editorconfig|\.npmrc)$|\.(cfg|conf|ini|service)$/i, ["#", ";"]],
  [/(^|\/)((Makefile|Dockerfile|Containerfile)(\.[^/]*)?|Justfile|CODEOWNERS|robots\.txt|\.[^/]*ignore|\.gitattributes|\.env(\.[^/]*)?|(requirements|constraints)[^/]*\.txt)$/i, ["#"]],
  [/\.(pyi?|pyw|sh|zsh|bash|rb|ya?ml|toml|r|jl|pl|exs?|mk|fish|graphql|gql)$/i, ["#"]],
  [/\.(tf|tfvars|hcl)$/i, ["#", "//", "/*"]],
  [/\.nix$/i, ["#", "/*"]], // its // puts two sets together
  [/\.php$/i, ["#", "//", "/*", "<!--"]],
  [/\.sql$/i, ["--", "/*"]],
  [/\.lua$/i, ["--"]],
  [/\.(hs|elm)$/i, ["--", "{-"]],
  [/\.(md|markdown|txt|rst|html?|xml|csv)$/i, ["<!--"]],
  [/(?:)/, ["//", "/*", "<!--"]],
];
/** What looks like one: the line that names a program, and an attribute of PHP. */
const NOT = /^#[![]/;
/** Those of several lines: how they end, and what their other lines begin with. */
const BLOCKS: [open: string, close: string, line: string][] = [["/*", "*/", "*"], ["--[[", "]]", ""], ["{-", "-}", ""]];
/** The grammar of JSON has no comments, but people write them; those that .cfg and .m get are of something else. */
const NO_TREE = /\.(json|cfg|m)$/i;
/** Their grammars have the HTML in a tree of its own, or a block of it as one piece. */
const HTML_WITHIN = /\.(php|phtml|liquid|j2|jinja2?|md|markdown)$/i;
const SHELL = /\.(sh|bash|zsh|ksh)$/i;

/** Whether only how a line begins tells: a comment at the end of one is missed. */
export const byBeginning = (path: string, tree: Tree | null): boolean => !tree || NO_TREE.test(path);

/** By 1-based line, the comments in it, each without the blanks around. starts: where each line begins. */
export function commentLines(path: string, text: string, starts: number[], tree: Tree | null): Map<number, string[]> {
  const out = new Map<number, string[]>();
  const lineText = (i: number) => text.slice(starts[i], starts[i + 1] ?? text.length);
  if (!tree || byBeginning(path, tree)) {
    const signs = SIGNS.find(([p]) => p.test(path))![1];
    let block: (typeof BLOCKS)[number] | undefined; // that a line began and none has ended
    for (let i = 0; i < starts.length; i++) {
      const s = lineText(i).trim();
      const begun = !block && signs.some((x) => s.startsWith(x)) && !NOT.test(s);
      if ((begun || (block && s.startsWith(block[2]))) && SAYS.test(s)) out.set(i + 1, [s]);
      const opened = begun ? BLOCKS.find(([a]) => s.startsWith(a)) : undefined;
      block = opened ?? block;
      if (block && s.includes(block[1], opened ? opened[0].length : 0)) block = undefined;
    }
    return out;
  }
  let i = 0; // the nodes come in the order of the text
  const put = (from: number, to: number) => {
    while (i + 1 < starts.length && starts[i + 1] <= from) i++;
    for (let k = i; k < starts.length && starts[k] < to; k++) {
      const s = text.slice(Math.max(from, starts[k]), Math.min(to, starts[k + 1] ?? text.length)).trim();
      if (SAYS.test(s)) out.set(k + 1, [...(out.get(k + 1) ?? []), s]);
    }
  };
  const python = PYTHON.test(path), shell = SHELL.test(path);
  // the grammar of the shell takes the # in a word for one, too
  const inWord = (at: number) => shell && at > 0 && !/[\s;&|()`]/.test(text[at - 1]);
  tree.iterate({
    enter(n) {
      if (/comment/i.test(n.name) || (python && n.name === "String" && isDocstring(n.node))) {
        if (!inWord(n.from)) put(n.from, n.to);
        return false;
      }
    },
  });
  if (HTML_WITHIN.test(path)) {
    for (let k = 0; k < starts.length; k++) {
      const s = lineText(k).trim();
      if (!out.has(k + 1) && s.startsWith("<!--") && SAYS.test(s)) out.set(k + 1, [s]);
    }
  }
  return out;
}

/** What the old text has: its comments, and its lines, both without the blanks around. */
export function known(oldText: string, comments: Map<number, string[]>): Set<string> {
  const out = new Set([...comments.values()].flat());
  for (const l of oldText.split(/\r\n?|\n/)) out.add(l.trim());
  return out;
}

/** The comments in added lines that the old text does not have. One brought from another file counts as new. */
export function newComments(lines: PaneLine[], comments: Map<number, string[]>, old: Set<string>): NewComment[] {
  return lines.flatMap((l) => {
    const texts = l.kind === "new" ? (comments.get(l.newNo) ?? []).filter((t) => !old.has(t)) : [];
    return texts.length ? [{ no: l.newNo, text: texts.join(" ") }] : [];
  });
}

/** Those of each group of the lines of a pane. */
export const groupComments = (groups: Group[], lines: PaneLine[], comments: Map<number, string[]>, old: Set<string>): NewComment[][] =>
  groups.map((g) => newComments(lines.slice(g.first, g.last + 1), comments, old));
