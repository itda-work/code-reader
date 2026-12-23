// Typography profile -> CSS. The values that matter were measured in step 0 a
// (docs/reports/0a-typography.md): line-height in px (not a multiplier),
// no letter-spacing, -webkit-font-smoothing: auto, ligatures and kerning off.
import type { FontChoice, TypographyProfile } from "./bridge/types";
import type { Sized } from "./codesize";

/** Family name the downloaded font file is registered under. */
export const CODE_FACE = "CR Code";

function quote(family: string): string {
  return /^[A-Za-z-]+$/.test(family) && !["monospace", "serif", "sans-serif"].includes(family)
    ? family
    : `"${family.replace(/"/g, "")}"`;
}

/** The font-family stack: the code font, the Hangul fallback, then generic monospace. */
export function fontStack(p: TypographyProfile, font: FontChoice, faceLoaded: boolean): string {
  const first = faceLoaded ? `"${CODE_FACE}"` : quote(font.url ? "Menlo" : font.family);
  const parts = [first];
  if (p.hangulFallback) parts.push(quote(p.hangulFallback));
  parts.push("monospace");
  return parts.join(", ");
}

/** CSS custom properties consumed by the editor theme. */
export function profileVars(p: Sized, font: FontChoice, faceLoaded: boolean): Record<string, string> {
  return {
    "--code-font-family": fontStack(p, font, faceLoaded),
    "--code-font-size": `${p.fontSize}px`,
    "--code-line-height": `${p.lineHeight}px`,
    // for the small letters beside the code: their own size times this
    "--code-scale": String(p.fontSize / (p.base ?? p.fontSize)),
    "--code-smoothing": p.smoothing || "auto",
    "--code-ligatures": p.ligatures ? "normal" : "none",
  };
}

export function applyVars(el: HTMLElement, vars: Record<string, string>) {
  for (const [k, v] of Object.entries(vars)) el.style.setProperty(k, v);
}

export interface FontState {
  /** Name to show on screen. */
  label: string;
  /** True when the reference font could not be used. */
  fallback: boolean;
  faceLoaded: boolean;
}

/** Load the served font file (if any) and report what is actually used. */
export async function loadCodeFont(font: FontChoice): Promise<FontState> {
  if (!font.url) {
    return { label: `${font.family} (시스템)`, fallback: true, faceLoaded: false };
  }
  try {
    const face = new FontFace(CODE_FACE, `url("${font.url}")`);
    await face.load();
    document.fonts.add(face);
    return { label: font.family, fallback: font.fallback, faceLoaded: true };
  } catch {
    return { label: "Menlo (시스템)", fallback: true, faceLoaded: false };
  }
}
