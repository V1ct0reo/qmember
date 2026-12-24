// Where every memory lies in an overview (ADR 0025): pure geometry, so choosing a range and
// jumping to a year work on the rectangles and never on mounted views.

import type { Memory } from '../api';
import { decadeOf, whenOf, yearOf, type Decade } from './time';

export type Layout = 'list' | 'tiles' | 'gallery' | 'mini';

/** How many columns two fingers may choose, per layout. The list has one size. */
export const COLUMNS: Record<Exclude<Layout, 'list'>, { min: number; max: number; start: number }> = {
  tiles: { min: 1, max: 3, start: 2 },
  gallery: { min: 2, max: 6, start: 3 },
  mini: { min: 3, max: 7, start: 5 },
};

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}
export type Item = Box &
  (
    | { type: 'memory'; memory: Memory; index: number; first?: boolean }
    /** A decade's heading, in list and tiles. */
    | { type: 'heading'; decade: Decade; count: number }
    /** A tile with the year, in the gallery. `year` null: only the decade, or nothing, is known. */
    | { type: 'year'; decade: Decade; year: number | null }
  );

export interface LayoutOptions {
  layout: Layout;
  columns: number;
  width: number;
  top?: number;
  bottom?: number;
  /** Decade headings (list, tiles) and year tiles (gallery). */
  headings?: boolean;
  /** Memories to show larger in the gallery, e.g. the new ones. */
  fresh?: ReadonlySet<string>;
}

export const HEADING_H = 58;
export const ROW_H = 78;
const CAPTION_H = 50;

/** width / height of the picture a tile shows, or null when there is none. */
export function ratioOf(memory: Memory): number | null {
  const p = memory.poster;
  return p && p.width > 0 && p.height > 0 ? p.width / p.height : null;
}

export function layOut(memories: readonly Memory[], o: LayoutOptions): { items: Item[]; height: number } {
  const items: Item[] = [];
  const top = o.top ?? 0;
  const bottom = o.bottom ?? 24;
  const counts = new Map<Decade, number>();
  for (const m of memories) counts.set(decadeOf(m), (counts.get(decadeOf(m)) ?? 0) + 1);
  let lastDecade: Decade | undefined;

  if (o.layout === 'gallery') {
    const pad = 3;
    const gap = 3;
    const n = o.columns;
    const cell = (o.width - 2 * pad - (n - 1) * gap) / n;
    const taken: boolean[][] = [];
    let free = 0;
    const fits = (r: number, c: number, w: number, h: number) => {
      for (let i = r; i < r + h; i++) for (let j = c; j < c + w; j++) if (j >= n || taken[i]?.[j]) return false;
      return true;
    };
    const put = (w: number, h: number): Box => {
      for (let r = free; ; r++) {
        for (let c = 0; c < n; c++) {
          if (!fits(r, c, w, h)) continue;
          for (let i = r; i < r + h; i++) {
            taken[i] ??= Array<boolean>(n).fill(false);
            for (let j = c; j < c + w; j++) taken[i][j] = true;
          }
          while (taken[free]?.every(Boolean)) free++;
          return { x: pad + c * (cell + gap), y: top + r * (cell + gap), w: w * cell + (w - 1) * gap, h: h * cell + (h - 1) * gap };
        }
      }
    };
    let since = 9; // tiles since the last large one
    let sinceYear = 9;
    let lastKey: string | undefined;
    memories.forEach((memory, index) => {
      const decade = decadeOf(memory);
      const year = yearOf(memory);
      const key = year === null ? `d${decade}` : String(year);
      if (o.headings && key !== lastKey && (sinceYear >= 5 || decade !== lastDecade)) {
        items.push({ ...put(1, 1), type: 'year', decade, year });
        lastKey = key;
        lastDecade = decade;
        sinceYear = 0;
      }
      sinceYear++;
      const ratio = ratioOf(memory);
      const large = ratio !== null && since >= 6 && (memory.kind === 'video' || (memory.people?.length ?? 0) >= 3 || !!o.fresh?.has(memory.id));
      const wide = !large && ratio !== null && ratio > 1.45 && since >= 3 && since % 2 === 1;
      items.push({ ...(large ? put(2, 2) : wide ? put(2, 1) : put(1, 1)), type: 'memory', memory, index });
      since = large ? 0 : since + 1;
    });
    return { items, height: top + taken.length * (cell + gap) + pad + bottom };
  }

  if (o.layout === 'mini') {
    const pad = 3;
    const gap = 3;
    const cell = (o.width - 2 * pad - (o.columns - 1) * gap) / o.columns;
    memories.forEach((memory, index) => {
      items.push({
        type: 'memory', memory, index,
        x: pad + (index % o.columns) * (cell + gap), y: top + Math.floor(index / o.columns) * (cell + gap), w: cell, h: cell,
      });
    });
    return { items, height: top + Math.ceil(memories.length / o.columns) * (cell + gap) + bottom };
  }

  if (o.layout === 'tiles') {
    const pad = 14;
    const gap = 10;
    const n = o.columns;
    const w = (o.width - 2 * pad - (n - 1) * gap) / n;
    const col = Array<number>(n).fill(top);
    memories.forEach((memory, index) => {
      const decade = decadeOf(memory);
      if (o.headings && decade !== lastDecade) {
        lastDecade = decade;
        const y = Math.max(...col);
        items.push({ type: 'heading', decade, count: counts.get(decade) ?? 0, x: 0, y, w: o.width, h: HEADING_H });
        col.fill(y + HEADING_H);
      }
      const own = ratioOf(memory);
      const ratio = own !== null ? Math.max(0.75, Math.min(1.4, own)) : memory.kind === 'document' ? 0.86 : 1.3;
      const h = Math.round((w - 12) / ratio) + 12 + CAPTION_H;
      const c = col.indexOf(Math.min(...col));
      items.push({ type: 'memory', memory, index, x: pad + c * (w + gap), y: col[c], w, h });
      col[c] += h + gap;
    });
    return { items, height: Math.max(...col) + bottom };
  }

  let y = top;
  let lastYear: string | undefined;
  memories.forEach((memory, index) => {
    const decade = decadeOf(memory);
    if (o.headings && decade !== lastDecade) {
      lastDecade = decade;
      lastYear = undefined;
      items.push({ type: 'heading', decade, count: counts.get(decade) ?? 0, x: 0, y, w: o.width, h: HEADING_H });
      y += HEADING_H;
    }
    const year = whenOf(memory)[0];
    items.push({ type: 'memory', memory, index, first: year !== lastYear, x: 0, y, w: o.width, h: ROW_H });
    lastYear = year;
    y += ROW_H;
  });
  return { items, height: y + bottom };
}

export interface Band {
  decade: Decade;
  /** The decade above, whose colour runs into this one over the first `fade` points. */
  from: Decade;
  top: number;
  height: number;
  fade: number;
}

/**
 * The colour of each decade, lying behind its memories and scrolling with them. Two
 * neighbours run into each other over at most 200 points, less when one of them is short.
 */
export function bandsOf(items: readonly Item[], height: number): Band[] {
  const starts: { decade: Decade; y: number }[] = [];
  for (const item of items) {
    const decade = item.type === 'memory' ? decadeOf(item.memory) : item.decade;
    const last = starts[starts.length - 1];
    if (last === undefined || last.decade !== decade) starts.push({ decade, y: last === undefined ? 0 : Math.max(last.y, item.y) });
  }
  const fades = starts.map((s, i) =>
    i === 0 ? 0 : Math.min(200, 0.5 * ((starts[i + 1]?.y ?? height) - s.y), 0.5 * (s.y - starts[i - 1].y)),
  );
  const tops = starts.map((s, i) => s.y - 0.6 * fades[i]);
  return starts.map((s, i) => ({
    decade: s.decade,
    from: starts[i - 1]?.decade ?? s.decade,
    top: tops[i],
    height: (tops[i + 1] ?? height) - tops[i],
    fade: fades[i],
  }));
}

/** The place in the order of the memory at, or nearest to, this point of the content. -1 if there is none. */
export function indexAt(items: readonly Item[], x: number, y: number): number {
  let best = -1;
  let distance = Infinity;
  for (const it of items) {
    if (it.type !== 'memory') continue;
    const dx = Math.max(it.x - x, 0, x - it.x - it.w);
    const dy = Math.max(it.y - y, 0, y - it.y - it.h);
    const d = dx * dx + dy * dy;
    if (d < distance) {
      distance = d;
      best = it.index;
    }
  }
  return best;
}

/** The first memory that is still (partly) visible below `y`. */
export function firstVisible(items: readonly Item[], y: number): Extract<Item, { type: 'memory' }> | null {
  let best: Extract<Item, { type: 'memory' }> | null = null;
  for (const it of items) {
    if (it.type === 'memory' && it.y + it.h > y + 8 && (best === null || it.y < best.y || (it.y === best.y && it.x < best.x))) best = it;
  }
  return best;
}

/**
 * What a drag from `anchor` to `current` leaves chosen: everything in between is added to
 * what was chosen before, or taken out when the drag started on a chosen one.
 */
export function rangeSelection(order: readonly string[], before: ReadonlySet<string>, anchor: number, current: number): Set<string> {
  const next = new Set(before);
  const adding = !before.has(order[anchor]);
  for (let i = Math.min(anchor, current); i <= Math.max(anchor, current); i++) {
    if (adding) next.add(order[i]);
    else next.delete(order[i]);
  }
  return next;
}

/** The number of columns a pinch by `scale` settles on; a clear pinch moves at least one step. */
export function columnsAfterPinch(columns: number, scale: number, range: { min: number; max: number }): number {
  const clamp = (n: number) => Math.max(range.min, Math.min(range.max, n));
  let best = range.min;
  for (let n = range.min; n <= range.max; n++) {
    if (Math.abs(Math.log((n * scale) / columns)) < Math.abs(Math.log((best * scale) / columns))) best = n;
  }
  if (best === columns && scale > 1.12) return clamp(columns - 1);
  if (best === columns && scale < 0.89) return clamp(columns + 1);
  return best;
}
