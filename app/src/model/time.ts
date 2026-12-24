// When a memory happened, as the app shows, sorts and edits it (sidecar-schema §1.1, ADR
// 0025). The calendar date is read from `recorded_at` as written, in its own offset, never
// converted to the phone's time zone.

import type { Memory } from '../api';

export type Dated = Pick<Memory, 'recorded_at' | 'recorded_at_precision' | 'date_label'>;

/** A decade by its first year, or 'x' for memories without a date. */
export type Decade = number | 'x';

export const MONTHS = [
  'January', 'February', 'March', 'April', 'May', 'June',
  'July', 'August', 'September', 'October', 'November', 'December',
];
export const SEASONS = ['Spring', 'Summer', 'Autumn', 'Winter'];
/** The first month (0-based) of each season; winter counts for the year it starts in. */
const SEASON_MONTH = [2, 5, 8, 11];

/** The oldest and the newest decade with a colour of its own. */
export const FIRST_DECADE = 1940;
export const LAST_DECADE = 2020;

export type Level = 'unknown' | 'decade' | 'around' | 'year' | 'season' | 'month' | 'day';

/** A date as it is being chosen: how sure, and the parts that level uses. `month` is 0-based. */
export interface DateDraft {
  level: Level;
  year: number;
  month: number;
  day: number;
  season: number;
}

function parts(memory: Dated): { y: number; m: number; d: number } | null {
  if (memory.recorded_at === null || memory.recorded_at_precision === 'unknown') return null;
  const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(memory.recorded_at);
  return match ? { y: Number(match[1]), m: Number(match[2]) - 1, d: Number(match[3]) } : null;
}

/** Reads a memory's date back as a draft. A season or "around" lives in `date_label`. */
export function draftOf(memory: Dated): DateDraft {
  const p = parts(memory);
  const base: DateDraft = { level: 'unknown', year: new Date().getFullYear(), month: 5, day: 15, season: 1 };
  if (p === null) return base;
  const draft = { ...base, year: p.y, month: p.m, day: p.d, season: seasonOf(p.m) };
  const label = memory.date_label ?? '';
  const season = /^(Spring|Summer|Autumn|Winter) (\d{4})$/.exec(label);
  if (season && memory.recorded_at_precision === 'month') {
    return { ...draft, level: 'season', season: SEASONS.indexOf(season[1]), year: Number(season[2]) };
  }
  if (/^Around \d{4}$/.test(label) && memory.recorded_at_precision === 'year') return { ...draft, level: 'around' };
  switch (memory.recorded_at_precision) {
    case 'exact':
    case 'day':
      return { ...draft, level: 'day' };
    case 'month':
      return { ...draft, level: 'month' };
    case 'decade':
      return { ...draft, level: 'decade', year: Math.floor(p.y / 10) * 10 + 5 };
    default:
      return { ...draft, level: 'year' };
  }
}

export function seasonOf(month: number): number {
  return month === 11 || month < 2 ? 3 : Math.floor((month - 2) / 3);
}

export function draftLabel(d: DateDraft): string {
  switch (d.level) {
    case 'unknown':
      return 'No idea when';
    case 'decade':
      return `The ${decadeOfYear(d.year)}s`;
    case 'around':
      return `Around ${d.year}`;
    case 'year':
      return String(d.year);
    case 'season':
      return `${SEASONS[d.season]} ${d.year}`;
    case 'month':
      return `${MONTHS[d.month]} ${d.year}`;
    case 'day':
      return `${d.day} ${MONTHS[d.month]} ${d.year}`;
  }
}

export interface DatePatch {
  recorded_at?: string;
  recorded_at_precision: 'day' | 'month' | 'year' | 'decade' | 'unknown';
  date_label?: string;
}

const pad = (n: number) => String(n).padStart(2, '0');

/** Midnight of that day with the phone's offset on that day (api.md §3.3). */
export function localMidnight(year: number, month: number, day: number): string {
  const date = new Date(year, month, day);
  const offset = -date.getTimezoneOffset();
  const abs = Math.abs(offset);
  return `${year}-${pad(month + 1)}-${pad(day)}T00:00:00${offset >= 0 ? '+' : '-'}${pad(Math.trunc(abs / 60))}:${pad(Math.trunc(abs % 60))}`;
}

/** What PATCH /memories sends for a chosen date (api.md §3.12, sidecar-schema §1.1). */
export function datePatch(d: DateDraft): DatePatch {
  switch (d.level) {
    case 'unknown':
      return { recorded_at_precision: 'unknown' };
    case 'decade':
      return { recorded_at: localMidnight(decadeOfYear(d.year), 0, 1), recorded_at_precision: 'decade' };
    case 'around':
      return { recorded_at: localMidnight(d.year, 0, 1), recorded_at_precision: 'year', date_label: draftLabel(d) };
    case 'year':
      return { recorded_at: localMidnight(d.year, 0, 1), recorded_at_precision: 'year' };
    case 'season':
      return {
        recorded_at: localMidnight(d.year, SEASON_MONTH[d.season], 1),
        recorded_at_precision: 'month',
        date_label: draftLabel(d),
      };
    case 'month':
      return { recorded_at: localMidnight(d.year, d.month, 1), recorded_at_precision: 'month' };
    case 'day':
      return { recorded_at: localMidnight(d.year, d.month, d.day), recorded_at_precision: 'day' };
  }
}

export const daysIn = (year: number, month: number) => new Date(year, month + 1, 0).getDate();

export const OLDEST_YEAR = 1900;

/**
 * A date as somebody types it: `14.6.86`, `June 1986`, `6/1986`, `summer 87`, `around 1975`,
 * `70s`, `1986`, `no idea`. Null when it can't be read. Two-digit years above the current one
 * mean the last century.
 */
export function parseDate(text: string, now = new Date()): Partial<DateDraft> & { level: Level } | null {
  const t = text.trim().toLowerCase().replace(/\s+/g, ' ');
  if (t === '') return null;
  const thisYear = now.getFullYear();
  const yearOf2 = (s: string): number | null => {
    let y = Number(s);
    if (s.length <= 2) y += y > thisYear - 2000 ? 1900 : 2000;
    return y >= OLDEST_YEAR && y <= thisYear ? y : null;
  };
  const monthOf = (s: string) => (s.length >= 3 ? MONTHS.findIndex((m) => m.toLowerCase().startsWith(s)) : -1);
  const day = (d: number, m: number, y: number | null) =>
    y !== null && m >= 0 && m < 12 && d >= 1 && d <= daysIn(y, m) ? { level: 'day' as const, day: d, month: m, year: y } : null;

  if (/^(no idea|unknown|\?)$/.test(t)) return { level: 'unknown' };
  let m = /^(\d{1,2})[./\- ](\d{1,2})[./\- ](\d{4}|\d{2})$/.exec(t) ?? /^(\d{2})(\d{2})(\d{4}|\d{2})$/.exec(t);
  // Four digits alone are a year, never DDMM; the pattern above needs at least six.
  if (m) return day(Number(m[1]), Number(m[2]) - 1, yearOf2(m[3]));
  m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(t);
  if (m) return day(Number(m[3]), Number(m[2]) - 1, yearOf2(m[1]));
  m = /^(\d{1,2})\.? ([a-z]+) (\d{4}|\d{2})$/.exec(t);
  if (m) return day(Number(m[1]), monthOf(m[2]), yearOf2(m[3]));
  m = /^(?:around|about|ca\.?|c\.|circa|~) ?(\d{4}|\d{2})$/.exec(t);
  if (m) {
    const y = yearOf2(m[1]);
    return y === null ? null : { level: 'around', year: y };
  }
  m = /^([a-z]+) (\d{4}|\d{2})$/.exec(t);
  if (m) {
    const y = yearOf2(m[2]);
    if (y === null) return null;
    const season = SEASONS.findIndex((s) => s.toLowerCase() === (m![1] === 'fall' ? 'autumn' : m![1]));
    if (season >= 0) return { level: 'season', season, year: y };
    const month = monthOf(m[1]);
    return month >= 0 ? { level: 'month', month, year: y } : null;
  }
  m = /^(\d{1,2})[./](\d{4}|\d{2})$/.exec(t);
  if (m) {
    const y = yearOf2(m[2]);
    const month = Number(m[1]) - 1;
    return y !== null && month >= 0 && month < 12 ? { level: 'month', month, year: y } : null;
  }
  m = /^(?:the )?(\d{3}0|\d0)'?s$/.exec(t);
  if (m) {
    const y = yearOf2(m[1]);
    return y === null ? null : { level: 'decade', year: y + 5 };
  }
  m = /^(\d{4})$/.exec(t);
  if (m) {
    const y = yearOf2(m[1]);
    return y === null ? null : { level: 'year', year: y };
  }
  return null;
}

/**
 * A scan's file date is not when it happened: the file is called "Scan…" and its date is the
 * day it was added. Such a memory counts as undated until somebody writes a date on its back.
 */
export function isScanDate(memory: Dated & Pick<Memory, 'original_filename' | 'ingested_at'>): boolean {
  return (
    /^scan/i.test(memory.original_filename ?? '') &&
    memory.recorded_at_precision === 'exact' &&
    memory.recorded_at?.slice(0, 10) === memory.ingested_at.slice(0, 10)
  );
}

type Placed = Dated & Pick<Memory, 'original_filename' | 'ingested_at'>;

/** The year with its fraction, for sorting; null for "no date". */
export function sortOf(memory: Placed): number | null {
  const p = parts(memory);
  if (p === null || isScanDate(memory)) return null;
  const d = draftOf(memory);
  switch (d.level) {
    case 'decade':
      return decadeOfYear(p.y) + 5;
    case 'around':
    case 'year':
      return p.y + 0.5;
    case 'season':
      return d.year + [0.29, 0.54, 0.79, 0.99][d.season];
    case 'month':
      return p.y + (p.m + 0.5) / 12;
    default:
      return p.y + (p.m + p.d / 32) / 12;
  }
}

export const decadeOfYear = (year: number) => Math.floor(year / 10) * 10;

/** Which colour a time has: decades before the first one share its colour. */
export function colourDecade(d: Decade): Decade {
  return d === 'x' ? 'x' : Math.max(FIRST_DECADE, Math.min(LAST_DECADE, d));
}

export function decadeOf(memory: Placed): Decade {
  const s = sortOf(memory);
  return s === null ? 'x' : decadeOfYear(s);
}

/** The year, or null when only a decade or nothing is known. */
export function yearOf(memory: Placed): number | null {
  const s = sortOf(memory);
  return s === null || memory.recorded_at_precision === 'decade' ? null : draftOf(memory).year;
}

/** The date in two short parts: the year, and what else is known. */
export function whenOf(memory: Placed): [string, string] {
  if (sortOf(memory) === null) return ['?', 'no date'];
  const d = draftOf(memory);
  const y = String(d.year);
  const short = MONTHS[d.month].slice(0, 3);
  switch (d.level) {
    case 'decade':
      return [`${decadeOfYear(d.year)}s`, 'some time'];
    case 'around':
      return [y, 'around'];
    case 'season':
      return [y, SEASONS[d.season]];
    case 'month':
      return [y, short];
    case 'day':
      return [y, `${d.day} ${short}`];
    default:
      return [y, ''];
  }
}

/** `2026-12-22T…` as "22 December 2026", from the string itself. */
export function dayText(rfc3339: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(rfc3339);
  return m ? `${Number(m[3])} ${MONTHS[Number(m[2]) - 1]} ${m[1]}` : '';
}
