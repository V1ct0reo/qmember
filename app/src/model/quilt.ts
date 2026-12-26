// The quilt: all of time at a glance, in four steps of closeness. Every step shows the next one
// inside its rows: a decade its years, a year its months, a season its three months, a month its
// days, a few together. The newest row comes first, as everywhere in the app; within a row time goes from left to
// right.

import type { Memory } from '../api';
import { decadeOfYear, draftOf, MONTHS, seasonOf, SEASONS, sortOf, type Decade } from './time';

export const ZOOMS = ['decades', 'years', 'seasons', 'months'] as const;
export type Zoom = (typeof ZOOMS)[number];

/**
 * A stretch of time: a whole decade (`d1980`), year (`y1987`), season (`s1987-1`, see `season`) or month
 * (`m1987-6`, 0-based) or a few days of a month (`p1987-6-0`), or no date (`x`). With `~`: what is only known to lie somewhere in it.
 * With `?`: the same for a year, without what is known to the season (that has a row then).
 */
export type Patch = 'x' | `${'' | '~' | '?'}${'d' | 'y' | 's' | 'm' | 'p'}${string}`;

/** A month has more patches than day numbers under them: these days are marked, where they are. */
export const DAY_PATCHES = 6;
export const DAY_MARKS = [1, 10, 20, 30];

/** A year that isn't what the row is about. */
const shortYear = (year: number) => `’${String(year % 100).padStart(2, '0')}`;

export interface QuiltCell { patch: Patch; /** Empty: marked by the row, not one by one. */ text: string; memories: Memory[]; some: boolean }
export interface QuiltRow {
  patch: Patch;
  title: string;
  /** What the title leaves open: the two years of a winter, or that it is only roughly known. */
  sub: string;
  decade: Decade;
  /** The year it belongs to and has its colour from. Null: rows of decades, or no year known. */
  year: number | null;
  /** The longer time it lies under: a year its decade, a season or month its year. Null: nothing above it. */
  under: Patch | null;
  memories: Memory[];
  /** Without the time that hasn't come yet; the last one is "some time in it". Null: nothing closer is known, the row shows its pictures. */
  cells: QuiltCell[] | null;
}

/* ---------- where a memory lies ---------- */

interface Place { decade: number; year?: number; season?: [year: number, season: number]; month?: [year: number, month: number]; day?: number }

/** Everything that is known about when it was, and no more. Null: no date. */
function placeOf(m: Memory): Place | null {
  const sort = sortOf(m);
  if (sort === null) return null;
  const d = draftOf(m);
  if (d.level === 'decade') return { decade: decadeOfYear(sort) };
  const place: Place = { decade: decadeOfYear(d.year), year: d.year };
  if (d.level === 'season') return { ...place, season: [d.year, d.season] };
  if (d.level === 'month' || d.level === 'day') return { ...place, season: seasonAt(d.year, d.month), month: [d.year, d.month], day: d.level === 'day' ? d.day : undefined };
  return place;
}

/** New Year parts a winter, so that every month lies in its own year: 3 is its December, 4 the January and February of the year after. */
const LATE_WINTER = 4;
const seasonAt = (year: number, month: number): [number, number] => [year, month < 2 ? LATE_WINTER : seasonOf(month)];
/** A season of a year: its name, the year its winter starts in, and its months. "Winter 1987" on the back of a memory is the one that starts in 1987. */
const season = (year: number, part: number) => (part === LATE_WINTER
  ? { name: SEASONS[3], winter: year - 1, months: [0, 1] }
  : { name: SEASONS[part], winter: part === 3 ? year : null, months: part === 3 ? [11] : [2, 3, 4].map((i) => 3 * part + i) });

function rowPatch(p: Place | null, zoom: Zoom): Patch {
  if (p === null) return 'x';
  if (zoom === 'decades') return `d${p.decade}`;
  if (p.year === undefined) return `~d${p.decade}`;
  if (zoom === 'years') return `y${p.year}`;
  if (p.season === undefined) return `?y${p.year}`;
  if (zoom === 'seasons') return `s${p.season[0]}-${p.season[1]}`;
  return p.month === undefined ? `~s${p.season[0]}-${p.season[1]}` : `m${p.month[0]}-${p.month[1]}`;
}
function cellPatch(p: Place | null, zoom: Zoom): Patch | null {
  if (p === null) return null;
  if (zoom === 'decades') return p.year === undefined ? `~d${p.decade}` : `y${p.year}`;
  if (p.year === undefined) return null;
  if (zoom === 'months') return p.month === undefined ? null : p.day === undefined ? `~m${p.month[0]}-${p.month[1]}` : `p${p.month[0]}-${p.month[1]}-${Math.min(DAY_PATCHES - 1, Math.floor((p.day - 1) / 5))}`;
  if (p.month !== undefined) return `m${p.month[0]}-${p.month[1]}`;
  if (zoom === 'years') return `~y${p.year}`;
  return p.season === undefined ? null : `~s${p.season[0]}-${p.season[1]}`;
}
/** The smallest patch this memory lies in. */
export function patchOf(m: Memory, zoom: Zoom = 'decades'): Patch {
  const p = placeOf(m);
  return cellPatch(p, zoom) ?? rowPatch(p, zoom);
}

/* ---------- what a patch says ---------- */

function read(patch: Patch): { some: boolean; unit: 'd' | 'y' | 's' | 'm' | 'p'; year: number; part: number; days: number } | null {
  const m = /^([~?]?)([dysmp])(\d+)(?:-(\d+))?(?:-(\d+))?$/.exec(patch);
  return m ? { some: m[1] !== '', unit: m[2] as 'd', year: Number(m[3]), part: Number(m[4] ?? 0), days: Number(m[5] ?? 0) } : null;
}
export function patchDecade(patch: Patch): Decade {
  const p = read(patch);
  return p === null ? 'x' : decadeOfYear(p.year);
}
const winterYear = (year: number) => `${year}/${String((year + 1) % 100).padStart(2, '0')}`;
export function patchName(patch: Patch): string {
  const p = read(patch);
  if (p === null) return 'No date yet';
  switch (p.unit) {
    case 'd': return `${p.year}s`;
    case 'y': return String(p.year);
    case 's': {
      const { name, winter } = season(p.year, p.part);
      return `${name} ${winter === null ? p.year : winterYear(winter)}`;
    }
    case 'm':
    case 'p': return `${MONTHS[p.part]} ${p.year}`;
  }
}
/** What the name leaves open: "some time in the year" for what isn't known more closely, about which day of the month, or which part of a winter. */
export function patchVague(patch: Patch): string {
  const p = read(patch);
  if (p?.unit === 'p') return `around the ${5 * p.days + 3}${p.days === 0 || p.days === 4 ? 'rd' : 'th'}`;
  if (p?.unit === 's' && !p.some && p.part >= 3) return p.part === LATE_WINTER ? 'from New Year on' : 'up to New Year';
  if (p === null || !p.some) return '';
  return `some time in ${{ d: 'these years', y: 'the year', s: 'the season', m: 'the month' }[p.unit]}`;
}
export const patchUnit = (patch: Patch): string => ({ d: 'decade', y: 'year', s: 'season', m: 'month', p: 'time' })[read(patch)?.unit ?? 'y'];

/** Where the library jumps to (model/time sortOf): the newest memory of the patch, or where one would be. Null: no date. */
export function patchSort(patch: Patch, memories: readonly Memory[] = []): number | null {
  const p = read(patch);
  if (p === null) return null;
  const newest = memories.reduce<number | null>((max, m) => {
    const s = sortOf(m);
    return s === null || (max !== null && max >= s) ? max : s;
  }, null);
  if (newest !== null) return newest;
  switch (p.unit) {
    case 'd': return p.year + (p.some ? 5.01 : 9.9999);
    case 'y': return p.year + 0.9999;
    case 's': return p.year + (season(p.year, p.part).months.at(-1)! + 0.9999) / 12;
    case 'm': return p.year + (p.part + 0.9999) / 12;
    case 'p': return p.year + (p.part + (p.days === DAY_PATCHES - 1 ? 31 : 5 * p.days + 5) / 32 + 1e-3) / 12;
  }
}

/* ---------- the rows ---------- */

/** Where a patch starts and ends. */
function spanOf(patch: Patch): [start: number, end: number] {
  const p = read(patch);
  if (p === null) return [-Infinity, -Infinity];
  const start = p.year + { d: 0, y: 0, s: season(p.year, p.part).months[0] / 12, m: p.part / 12, p: (p.part + p.days / DAY_PATCHES) / 12 }[p.unit];
  return [start, endOf(patch)];
}
function endOf(patch: Patch): number {
  const p = read(patch);
  if (p === null) return -Infinity;
  // What is only known to be in a winter may be from after New Year.
  const winter = p.some && p.part === 3 ? 14 : season(p.year, p.part).months.at(-1)! + 1;
  return p.year + { d: 10, y: 1, s: winter / 12, m: (p.part + 1) / 12, p: (p.part + (p.days + 1) / DAY_PATCHES) / 12 }[p.unit];
}
/**
 * The newest first. The rows of one year stay together, although "some time in the winter" goes past its end. What
 * is only roughly known comes after what is known within the same time.
 */
function newestFirst(a: Patch, b: Patch): number {
  const [p, q] = [read(a), read(b)];
  if (p === null || q === null) return p === q ? 0 : p === null ? 1 : -1;
  const year = (x: typeof p) => (x.unit === 'd' ? x.year - 0.5 : x.year);
  const only = (patch: Patch) => (patch[0] === '?' ? 1 : 0);
  return year(q) - year(p) || only(a) - only(b) || endOf(b) - endOf(a) || Number(p.some) - Number(q.some);
}

/** One row per stretch that has memories, the newest first; those without a date come last. */
export function quiltOf(memories: readonly Memory[], zoom: Zoom, today: Date): QuiltRow[] {
  const rows = new Map<Patch, Memory[]>();
  const cells = new Map<Patch, Memory[]>();
  const push = (map: Map<Patch, Memory[]>, k: Patch, m: Memory) => {
    const list = map.get(k);
    if (list) list.push(m);
    else map.set(k, [m]);
  };
  for (const m of memories) {
    const place = placeOf(m);
    push(rows, rowPatch(place, zoom), m);
    const cell = cellPatch(place, zoom);
    if (cell !== null) push(cells, cell, m);
  }
  const now = today.getFullYear() * 12 + today.getMonth();
  /** The patches of a row up to today (or later, if a memory claims to be from there), and "some time in it". Each has its place, so only the end is cut. */
  const cellsOf = (row: Patch, all: [patch: Patch, text: string, month: number][]): QuiltCell[] => [
    ...all.slice(0, all.findLastIndex(([patch, , month]) => month <= now || cells.has(patch)) + 1)
      .map(([patch, text]) => ({ patch, text, some: false, memories: cells.get(patch) ?? [] })),
    { patch: `~${row}` as Patch, text: 'some time', some: true, memories: cells.get(`~${row}` as Patch) ?? [] },
  ];

  return [...rows].sort(([a], [b]) => newestFirst(a, b)).map(([patch, list]): QuiltRow => {
    const p = read(patch);
    if (p === null) return { patch, memories: list, decade: 'x', year: null, under: null, title: 'No date', sub: '', cells: null };
    const decade = decadeOfYear(p.year);
    const row = {
      patch, memories: list, decade, year: p.unit === 'd' ? null : p.year, sub: '', cells: null,
      // Among seasons and months, a decade stands only for what isn't known any closer.
      under: zoom === 'decades' ? null : zoom === 'years' ? `d${decade}` as Patch : p.unit === 'd' ? `~d${decade}` as Patch : `y${p.year}` as Patch,
    };
    if (p.some) return { ...row, title: p.unit === 's' ? season(p.year, p.part).name : patchName(patch), sub: 'some time' };
    switch (p.unit) {
      case 'd':
        return { ...row, title: `${p.year}s`, cells: cellsOf(patch, Array.from({ length: 10 }, (_, i) => [`y${p.year + i}`, shortYear(p.year + i), (p.year + i) * 12])) };
      case 'y':
        return { ...row, title: String(p.year), cells: cellsOf(patch, MONTHS.map((name, i) => [`m${p.year}-${i}`, name.slice(0, 3), p.year * 12 + i])) };
      case 's': {
        const { name, winter, months } = season(p.year, p.part);
        return {
          ...row, title: name, sub: winter === null ? '' : `${shortYear(winter)}/${shortYear(winter + 1).slice(1)}`,
          cells: cellsOf(patch, months.map((i) => [`m${p.year}-${i}`, MONTHS[i].slice(0, 3), p.year * 12 + i])),
        };
      }
      default:
        return {
          ...row, title: MONTHS[p.part].slice(0, 3),
          cells: cellsOf(patch, Array.from({ length: DAY_PATCHES }, (_, i) => [`p${p.year}-${p.part}-${i}`, '', p.year * 12 + p.part])),
        };
    }
  });
}

/** The rows under each longer time in turn; a row with nothing above it stands alone. */
export function groupsOf(rows: readonly QuiltRow[]): { under: Patch | null; rows: QuiltRow[] }[] {
  const groups: { under: Patch | null; rows: QuiltRow[] }[] = [];
  for (const r of rows) {
    const last = groups.at(-1);
    if (last && last.under === r.under) last.rows.push(r);
    else groups.push({ under: r.under, rows: [r] });
  }
  return groups;
}

/** How full a patch is, 0 to 5. */
export const fullness = (n: number) => (n >= 10 ? 5 : n >= 5 ? 4 : n >= 3 ? 3 : n);

/** What a patch of these rows holds; null when they don't have it. */
export function inPatch(rows: readonly QuiltRow[], patch: Patch): Memory[] | null {
  for (const r of rows) {
    if (r.patch === patch) return r.memories;
    const c = r.cells?.find((x) => x.patch === patch);
    if (c) return c.memories;
  }
  const under = rows.filter((r) => r.under === patch);
  return under.length > 0 ? under.flatMap((r) => r.memories) : null;
}
/** The row that is this patch or has it, or the first one under it, or -1. */
export function rowWith(rows: readonly QuiltRow[], patch: Patch): number {
  const i = rows.findIndex((r) => r.patch === patch || r.cells?.some((c) => c.patch === patch));
  return i >= 0 ? i : rows.findIndex((r) => r.under === patch);
}

/** What to show first: the fullest patch with a known time (among months, the month), else the fullest row. Null: nothing there. */
export function fullestOf(rows: readonly QuiltRow[]): Patch | null {
  type Part = Pick<QuiltRow, 'patch' | 'memories'>;
  const best = (list: readonly Part[]) =>
    list.reduce<Part | null>((a, b) => (b.memories.length > (a?.memories.length ?? 0) ? b : a), null);
  const known = rows.flatMap((r): readonly Part[] => (r.cells && read(r.patch)?.unit !== 'm' ? r.cells.filter((c) => !c.some) : read(r.patch)?.some === false ? [r] : []));
  return (best(known) ?? best(rows))?.patch ?? null;
}

/**
 * The same time after a change of zoom. Closer: the same year, or the row that holds most of what was shown. Farther:
 * the smallest patch around it. An empty patch leads to the smallest one around it too, or else to the nearest row.
 */
export function carry(patch: Patch, shown: readonly Memory[], rows: readonly QuiltRow[]): Patch | null {
  if (rows.length === 0) return null;
  if (inPatch(rows, patch) !== null) return patch;
  if (shown.length === 0) {
    const [start, end] = spanOf(patch);
    const E = 1e-6;
    const smallest = (list: readonly Patch[]) => list.reduce<Patch | null>((a, b) => {
      const [s, e] = spanOf(b);
      return s > start + E || e < end - E || (a !== null && spanOf(a)[1] - spanOf(a)[0] <= e - s) ? a : b;
    }, null);
    // "Some time" says nothing about this time, unless there is nothing better.
    const known = rows.filter((r) => r.patch !== 'x' && read(r.patch)?.some === false);
    const inside = smallest(known.flatMap((r) => [...(r.cells ?? []).flatMap((c) => (c.some ? [] : [c.patch])), r.patch]));
    if (inside !== null) return inside;
    const gap = (p: Patch) => { const [s, e] = spanOf(p); return Math.max(0, s - end, start - e); };
    const near = (list: readonly QuiltRow[]) => list.reduce<QuiltRow | null>((a, b) => (a === null || gap(b.patch) < gap(a.patch) - E ? b : a), null)?.patch;
    return near(known) ?? near(rows.filter((r) => r.patch !== 'x')) ?? rows[0].patch;
  }
  const ids = new Set(shown.map((m) => m.id));
  const share = (list: readonly Memory[]) => list.reduce((n, m) => n + (ids.has(m.id) ? 1 : 0), 0);
  const around = rows.flatMap((r) => [...(r.cells ?? []), r]).filter((x) => share(x.memories) === ids.size);
  if (around.length > 0) return around.reduce((a, b) => (b.memories.length < a.memories.length ? b : a)).patch;
  return rows.reduce((a, b) => (share(b.memories) > share(a.memories) ? b : a)).patch;
}

/** One step closer (1) or farther (-1); null at either end. */
export function zoomBy(zoom: Zoom, step: 1 | -1): Zoom | null {
  return ZOOMS[ZOOMS.indexOf(zoom) + step] ?? null;
}
