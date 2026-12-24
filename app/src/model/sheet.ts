// The sheet of labels, which fills up like a shopping cart (ADR 0025, api.md §3.14–§3.16).
// Pure functions; AppState keeps the sheet and sends it to the server.

import type { LabelFormat, Look, Print, Sheet, SheetItem, Target } from '../api';

export interface Format {
  id: LabelFormat;
  name: string;
  /** Millimetres. */
  width: number;
  height: number;
  /** On an A4 page; 1 for photo and label paper. */
  columns: number;
  rows: number;
}

export const FORMATS: Record<LabelFormat, Format> = {
  pocket: { id: 'pocket', name: 'Pocket printer', width: 50, height: 76, columns: 1, rows: 1 },
  mini: { id: 'mini', name: 'Instax Mini', width: 46, height: 62, columns: 1, rows: 1 },
  square: { id: 'square', name: 'Square print', width: 62, height: 62, columns: 1, rows: 1 },
  roll: { id: 'roll', name: 'Label roll', width: 50, height: 30, columns: 1, rows: 1 },
  'a4-24': { id: 'a4-24', name: 'Small', width: 47.5, height: 46, columns: 4, rows: 6 },
  'a4-12': { id: 'a4-12', name: 'Medium', width: 63.3, height: 69, columns: 3, rows: 4 },
  'a4-8': { id: 'a4-8', name: 'Wide', width: 95, height: 69, columns: 2, rows: 4 },
};
export const PAPERS: LabelFormat[] = ['pocket', 'mini', 'square', 'roll'];
export const SHEETS: LabelFormat[] = ['a4-24', 'a4-12', 'a4-8'];

const PLAIN: Look = {
  template: 'plain', dots: 'square', eyes: 'square', icon: '', ink: '#2b1f26', paper: '#ffffff', frame: 'none', font: 'sans',
  layout: 'auto', size: 0.75, radius: 2, show_date: true, show_code: true,
};

/** The first is what a new person starts with: never the plain one. */
export const TEMPLATES: { id: string; name: string; look: Look }[] = [
  { id: 'flower', name: 'Pressed flower', look: { ...PLAIN, dots: 'round', eyes: 'circle', ink: '#533044', paper: '#fbf3e4', icon: 'flower', frame: 'soft', font: 'serif', radius: 4 } },
  { id: 'stitch', name: 'Stitched', look: { ...PLAIN, dots: 'soft', eyes: 'round', ink: '#2f4b3a', paper: '#e6f1e4', icon: 'heart', frame: 'stitch', font: 'serif', radius: 3 } },
  { id: 'decade', name: 'Its decade', look: { ...PLAIN, dots: 'soft', eyes: 'round', ink: 'decade', paper: 'decade', frame: 'band', font: 'serif' } },
  { id: 'ticket', name: 'Ticket', look: { ...PLAIN, eyes: 'round', ink: '#2c3e63', paper: '#e3eefa', icon: 'play', frame: 'line', radius: 0 } },
  { id: 'plain', name: 'Plain', look: PLAIN },
  { id: 'only', name: 'Just the code', look: { ...PLAIN, layout: 'only', show_date: false, radius: 1 } },
].map((t) => ({ ...t, look: { ...t.look, template: t.id } as Look }));

export const FIRST_LOOK = TEMPLATES[0].look;

export const INKS: [string, string][] = [
  ['#2b1f26', 'Soft black'], ['#533044', 'Plum'], ['#2f4b3a', 'Forest'], ['#2c3e63', 'Navy'], ['#6b3a2a', 'Sepia'], ['#8a2f3c', 'Wine'], ['decade', 'Its decade'],
];
export const LABEL_COLOURS: [string, string][] = [
  ['#ffffff', 'White'], ['#fbf3e4', 'Cream'], ['#fbe9e6', 'Blush'], ['#e6f1e4', 'Mint'], ['#e3eefa', 'Sky'], ['#f6efcf', 'Butter'], ['#dcc7a4', 'Kraft'], ['decade', 'Its decade'],
];

export const EMPTY_SHEET: Sheet = { items: [], format: 'a4-12', look: null, paper: 'pocket', last_look: null };
/** The server's limit (api.md §3.15). */
export const MAX_ITEMS = 200;

export const keyOf = (t: Pick<Target, 'scope' | 'id'>) => `${t.scope}:${t.id}`;
export const memoryTarget = (id: string): Target => ({ scope: 'memory', id });
export const lastLook = (s: Sheet): Look => s.last_look ?? FIRST_LOOK;
export const isOnSheet = (s: Sheet, t: Target) => s.items.some((i) => keyOf(i.target) === keyOf(t));

export const perPage = (format: LabelFormat) => FORMATS[format].columns * FORMATS[format].rows;
export const pagesOf = (s: Sheet) => Math.max(1, Math.ceil(s.items.length / perPage(s.format)));
export const roomOf = (s: Sheet) => pagesOf(s) * perPage(s.format) - s.items.length;
export function roomText(s: Sheet): string {
  const room = roomOf(s);
  return room > 0 ? `room for ${room} more` : 'full, the next label starts another page';
}

/**
 * Adds what isn't on it yet. The first label brings its look along: a sheet has one look.
 * `added` are the new ones; those already on it keep their words but take a given shelf.
 */
export function addItems(s: Sheet, items: SheetItem[]): { sheet: Sheet; added: Target[] } {
  const next = s.items.slice();
  const added: Target[] = [];
  for (const item of items) {
    const i = next.findIndex((x) => keyOf(x.target) === keyOf(item.target));
    if (i >= 0) {
      if (item.shelf_id) next[i] = { ...next[i], shelf_id: item.shelf_id };
    } else if (next.length < MAX_ITEMS) {
      next.push(item);
      added.push(item.target);
    }
  }
  return { sheet: { ...s, items: next, look: s.items.length === 0 ? lastLook(s) : s.look }, added };
}

export function removeItem(s: Sheet, t: Target): Sheet {
  const items = s.items.filter((i) => keyOf(i.target) !== keyOf(t));
  return { ...s, items, look: items.length === 0 ? null : s.look };
}

/** Puts one back where it was, for "Undo". */
export function restoreItem(s: Sheet, item: SheetItem, at: number): Sheet {
  if (isOnSheet(s, item.target)) return s;
  const items = s.items.slice();
  items.splice(Math.min(at, items.length), 0, item);
  return { ...s, items, look: s.look ?? lastLook(s) };
}

export function setWords(s: Sheet, t: Target, words: { title?: string; line?: string }): Sheet {
  return { ...s, items: s.items.map((i) => (keyOf(i.target) === keyOf(t) ? { ...i, ...words } : i)) };
}

/** Changing the look of the sheet also makes it the look used last. */
export const setLook = (s: Sheet, look: Look): Sheet => ({ ...s, look: s.items.length > 0 ? look : null, last_look: look });

/** The newest print of each target. `prints` come newest first. */
export function latestPrints(prints: readonly Print[]): Map<string, { print: Print; item: Print['items'][number] }> {
  const out = new Map<string, { print: Print; item: Print['items'][number] }>();
  for (const print of prints) for (const item of print.items) if (!out.has(keyOf(item.target))) out.set(keyOf(item.target), { print, item });
  return out;
}
