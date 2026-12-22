// Language by file name. Rust and Python are bundled; every other language in
// @codemirror/language-data is loaded on first use as its own chunk.
import { type Language, LanguageDescription, LanguageSupport } from "@codemirror/language";
import { rust } from "@codemirror/lang-rust";
import { python } from "@codemirror/lang-python";

const eager: { test: RegExp; name: string; load: () => LanguageSupport }[] = [
  { test: /\.rs$/i, name: "Rust", load: () => rust() },
  { test: /\.(py|pyi|pyw)$/i, name: "Python", load: () => python() },
];

export interface LangPick {
  name: string;
  support: LanguageSupport | null;
}

export function eagerLanguage(path: string): LangPick | null {
  const base = path.slice(path.lastIndexOf("/") + 1);
  for (const e of eager) if (e.test.test(base)) return { name: e.name, support: e.load() };
  return null;
}

let data: Promise<LanguageDescription[]> | null = null;
function languages(): Promise<LanguageDescription[]> {
  data ??= import("@codemirror/language-data").then((m) => m.languages);
  return data;
}

/** Find a language by the name a code fence gives it ("rust", "py", "sh"). */
export async function languageNamed(name: string): Promise<Language | null> {
  if (/^(rust|rs)$/i.test(name)) return rust().language;
  if (/^(python|py)$/i.test(name)) return python().language;
  const desc = LanguageDescription.matchLanguageName(await languages(), name, false);
  return desc ? (await desc.load()).language : null;
}

/** Find the language for a file name; loads its parser when needed. */
export async function languageFor(path: string): Promise<LangPick> {
  const e = eagerLanguage(path);
  if (e) return e;
  const base = path.slice(path.lastIndexOf("/") + 1);
  const desc = LanguageDescription.matchFilename(await languages(), base);
  if (!desc) return { name: "", support: null };
  try {
    return { name: desc.name, support: await desc.load() };
  } catch {
    return { name: desc.name, support: null };
  }
}
