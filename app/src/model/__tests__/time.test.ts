import { datePatch, decadeOf, draftLabel, draftOf, isScanDate, parseDate, sortOf, whenOf, yearOf } from '../time';
import { mem, year } from './memories';

const NOW = new Date(2026, 11, 24);
const read = (t: string) => {
  const d = parseDate(t, NOW);
  return d === null ? null : draftLabel({ year: 2000, month: 0, day: 1, season: 0, ...d });
};

test.each([
  ['14.6.86', '14 June 1986'],
  ['14/06/1986', '14 June 1986'],
  ['140686', '14 June 1986'],
  ['1986-06-14', '14 June 1986'],
  ['14 june 86', '14 June 1986'],
  ['June 1986', 'June 1986'],
  ['6/1986', 'June 1986'],
  ['summer 87', 'Summer 1987'],
  ['fall 1990', 'Autumn 1990'],
  ['around 1975', 'Around 1975'],
  ['ca. 1975', 'Around 1975'],
  ['70s', 'The 1970s'],
  ['the 1970s', 'The 1970s'],
  ['1986', '1986'],
  ['24', null],
  ['no idea', 'No idea when'],
  ['31.2.1986', null],
  ['14.13.86', null],
  ['1.1.2031', null],
  ['blue', null],
])('typed %j reads as %j', (typed, expected) => expect(read(typed)).toBe(expected));

describe('what is sent, and read back', () => {
  test.each(['14.6.1986', 'June 1986', 'Summer 1987', 'Winter 1978', 'Around 1975', '1986', '1970s', 'no idea'])('%s survives the round trip', (typed) => {
    const draft = { year: 2000, month: 0, day: 1, season: 0, ...parseDate(typed, NOW)! };
    const p = datePatch(draft);
    const back = draftOf(mem({ recorded_at: p.recorded_at ?? null, recorded_at_precision: p.recorded_at_precision, date_label: p.date_label }));
    expect(draftLabel(back)).toBe(draftLabel(draft));
  });

  test('a season starts on the first of its month and has its wording (sidecar-schema §1.1)', () => {
    const p = datePatch({ level: 'season', season: 3, year: 1978, month: 0, day: 1 });
    expect(p).toMatchObject({ recorded_at_precision: 'month', date_label: 'Winter 1978' });
    expect(p.recorded_at).toMatch(/^1978-12-01T00:00:00[+-]\d{2}:\d{2}$/);
  });

  test('"no idea" sends no date at all', () => {
    expect(datePatch({ level: 'unknown', season: 0, year: 1978, month: 0, day: 1 })).toEqual({ recorded_at_precision: 'unknown' });
  });
});

describe('placing memories in time', () => {
  test('the calendar date is the written one, whatever the phone’s time zone', () => {
    expect(whenOf(mem({ recorded_at: '2026-01-01T00:30:00+14:00', recorded_at_precision: 'day' }))).toEqual(['2026', '1 Jan']);
  });
  test('only a decade known: no year, sorted into its middle', () => {
    const m = mem({ recorded_at: '1970-01-01T00:00:00+01:00', recorded_at_precision: 'decade' });
    expect([decadeOf(m), yearOf(m), sortOf(m)]).toEqual([1970, null, 1975]);
  });
  test('a scan dated the day it was added counts as undated; a corrected one does not', () => {
    const scan = mem({ original_filename: 'Scan_12.jpg', recorded_at: '2026-12-13T09:00:00+01:00' });
    expect([isScanDate(scan), decadeOf(scan), whenOf(scan)]).toEqual([true, 'x', ['?', 'no date']]);
    expect(isScanDate({ ...scan, recorded_at_precision: 'day' })).toBe(false);
  });
  test('a precision this app does not know is shown as the year', () => {
    expect(whenOf(year(1987, { recorded_at_precision: 'fortnight' }))).toEqual(['1987', '']);
  });
});
