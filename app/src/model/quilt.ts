import type { Memory } from '../api';
import { decadeOf, decadeOfYear, yearOf, type Decade } from './time';

/** A patch: a year, "some time in the decade" (`d1970`), or no date (`x`). */
export type Patch = number | `d${number}` | 'x';

export interface QuiltRow {
  decade: number;
  count: number;
  years: { year: number; memories: Memory[] }[];
  some: Memory[];
}

/** One row per decade that has memories, oldest first, one patch per year of it up to this year. */
export function quiltOf(memories: readonly Memory[], thisYear: number): { rows: QuiltRow[]; undated: Memory[] } {
  const byYear = new Map<number, Memory[]>();
  const some = new Map<number, Memory[]>();
  const undated: Memory[] = [];
  const push = (map: Map<number, Memory[]>, k: number, m: Memory) => map.set(k, [...(map.get(k) ?? []), m]);
  for (const m of memories) {
    const d = decadeOf(m);
    const y = yearOf(m);
    if (d === 'x') undated.push(m);
    else if (y === null) push(some, d, m);
    else push(byYear, y, m);
  }
  const decades = [...new Set([...[...byYear.keys()].map(decadeOfYear), ...some.keys()])].filter((d) => d <= decadeOfYear(thisYear)).sort((a, b) => a - b);
  const rows = decades.map((d): QuiltRow => {
    const years = Array.from({ length: 10 }, (_, i) => d + i).filter((y) => y <= thisYear).map((year) => ({ year, memories: byYear.get(year) ?? [] }));
    const s = some.get(d) ?? [];
    return { decade: d, years, some: s, count: s.length + years.reduce((n, y) => n + y.memories.length, 0) };
  });
  return { rows, undated };
}

/** Rows on the screen: the decades, and one for the undated if there are any. */
export const quiltLines = (q: ReturnType<typeof quiltOf>) => q.rows.length + (q.undated.length > 0 ? 1 : 0);

/** How full a patch is, 0 to 5. */
export const fullness = (n: number) => (n >= 10 ? 5 : n >= 5 ? 4 : n >= 3 ? 3 : n);

export function patchOf(m: Memory): Patch {
  const d = decadeOf(m);
  if (d === 'x') return 'x';
  return yearOf(m) ?? `d${d as number}`;
}
export function patchDecade(p: Patch): Decade {
  return p === 'x' ? 'x' : typeof p === 'number' ? decadeOfYear(p) : Number(p.slice(1));
}
export const patchName = (p: Patch) => (p === 'x' ? 'No date yet' : typeof p === 'number' ? String(p) : `${p.slice(1)}s`);
/** Where the library jumps to (sortOf); null for those without a date. */
export const patchSort = (p: Patch): number | null => (p === 'x' ? null : typeof p === 'number' ? p + 0.9999 : Number(p.slice(1)) + 5.01);
