// The minimap's arithmetic, apart from drawing: one row of ROW px per source
// line, one column of COL px per character cell; rows past the map's height
// scroll in proportion to the code.

export const MAP_WIDTH = 80; // CSS px
export const ROW = 2; // CSS px per source line
export const COL = 1; // CSS px per character cell (a wide character takes two)
export const PAD = 4; // CSS px left of column 0
export const MAX_COLS = Math.floor((MAP_WIDTH - PAD * 2) / COL);

export interface MapGeom {
  lines: number;
  /** height of the map in CSS px */
  mapH: number;
  scrollTop: number;
  /** scrollHeight - clientHeight of the code */
  scrollMax: number;
}

/** How far the map itself is scrolled (CSS px): 0 while every row fits. */
export function mapOffset(g: MapGeom): number {
  const content = g.lines * ROW;
  if (content <= g.mapH || g.scrollMax <= 0) return 0;
  const f = Math.min(1, Math.max(0, g.scrollTop / g.scrollMax));
  return Math.round(f * (content - g.mapH));
}

/** The box over the lines first..last (1-based) on screen, in map px. */
export function boxRect(first: number, last: number, offset: number): { top: number; height: number } {
  return { top: (first - 1) * ROW - offset, height: Math.max(ROW, (last - first + 1) * ROW) };
}

/** The 1-based line under y (map px from the map's top). */
export function lineAtY(y: number, offset: number, lines: number): number {
  return Math.min(lines, Math.max(1, Math.floor((y + offset) / ROW) + 1));
}

/** The code's scrollTop while the box is dragged dy px from where it was grabbed. */
export function dragTo(startScroll: number, dy: number, g: MapGeom, boxH: number): number {
  const track = Math.min(g.mapH, g.lines * ROW) - boxH;
  if (track <= 0 || g.scrollMax <= 0) return startScroll;
  return Math.min(g.scrollMax, Math.max(0, startScroll + (dy * g.scrollMax) / track));
}

/** Rows of the source drawn in a map of height mapH scrolled by offset (1-based, inclusive). */
export function rowsShown(offset: number, mapH: number, lines: number): { first: number; last: number } {
  const first = Math.min(lines, Math.floor(offset / ROW) + 1);
  const last = Math.min(lines, Math.ceil((offset + mapH) / ROW));
  return { first, last };
}

const wide = (c: number) =>
  (c >= 0x1100 && c <= 0x115f) || (c >= 0x2e80 && c <= 0xa4cf) || (c >= 0xac00 && c <= 0xd7a3) ||
  (c >= 0xf900 && c <= 0xfaff) || (c >= 0xfe30 && c <= 0xfe4f) || (c >= 0xff00 && c <= 0xff60) ||
  (c >= 0xffe0 && c <= 0xffe6) || (c >= 0x1f300 && c <= 0x1faff) || (c >= 0x20000 && c <= 0x3fffd);

export interface Bar {
  col: number;
  len: number;
  color: string;
}

/**
 * Bars for one line: runs of non-space characters, in cells, coloured by the
 * span that holds them. spans are [from, to) offsets in text with a colour;
 * text outside every span gets fg. Nothing past maxCols is returned.
 */
export function bars(text: string, spans: { from: number; to: number; color: string }[], fg: string, tab = 4, maxCols = MAX_COLS): Bar[] {
  const out: Bar[] = [];
  let col = 0;
  let si = 0;
  let cur: Bar | null = null;
  for (let i = 0; i < text.length && col < maxCols; ) {
    const cp = text.codePointAt(i)!;
    const n = cp > 0xffff ? 2 : 1;
    while (si < spans.length && spans[si].to <= i) si++;
    const color = si < spans.length && spans[si].from <= i ? spans[si].color : fg;
    if (cp === 9) {
      cur = null;
      col += tab - (col % tab);
    } else if (cp === 32 || cp === 0x3000) {
      cur = null;
      col += cp === 32 ? 1 : 2;
    } else {
      const w = wide(cp) ? 2 : 1;
      if (cur && cur.color === color && cur.col + cur.len === col) cur.len += w;
      else out.push((cur = { col, len: w, color }));
      col += w;
    }
    i += n;
  }
  for (const b of out) if (b.col + b.len > maxCols) b.len = maxCols - b.col;
  return out;
}
