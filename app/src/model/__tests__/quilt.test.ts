import type { Memory } from '../../api';
import { carry, fullestOf, groupsOf, inPatch, patchDecade, patchName, patchOf, patchSort, patchVague, quiltOf, rowWith, zoomBy, ZOOMS, type Patch, type Zoom } from '../quilt';
import { sortOf } from '../time';
import { mem, year } from './memories';

const TODAY = new Date(2026, 11, 26);
const day = (date: string, over: Partial<Memory> = {}) => mem({ recorded_at: `${date}T12:00:00+01:00`, ...over });
const season = (label: string, date: string) => mem({ recorded_at: `${date}T00:00:00+01:00`, recorded_at_precision: 'month', date_label: label });

const seventies = mem({ recorded_at: '1970-01-01T00:00:00+01:00', recorded_at_precision: 'decade' });
const undated = mem({ recorded_at: null, recorded_at_precision: 'unknown' });
const summer87 = season('Summer 1987', '1987-06-01');
const winter87 = season('Winter 1987', '1987-12-01');
const july19 = [day('2019-07-14'), day('2019-07-20')];
const jan20 = day('2020-01-03');
const dec19 = day('2019-12-24');
const ALL = [year(1987), year(1987), year(2026), year(1931), seventies, undated, summer87, winter87, ...july19, jan20, dec19];

describe.each(ZOOMS)('%s', (zoom) => {
  const rows = quiltOf(ALL, zoom, TODAY);
  test('every memory is in exactly one row, and in one patch of it if it has patches', () => {
    expect(rows.flatMap((r) => r.memories.map((m) => m.id)).sort()).toEqual(ALL.map((m) => m.id).sort());
    for (const r of rows) if (r.cells) expect(r.cells.flatMap((c) => c.memories.map((m) => m.id)).sort()).toEqual(r.memories.map((m) => m.id).sort());
  });
  test('only stretches with memories have a row, the newest first, the undated last', () => {
    expect(rows.every((r) => r.memories.length > 0)).toBe(true);
    // What is only known to the year comes after its winter.
    const at = rows.slice(0, -1).filter((r) => !r.patch.startsWith('?')).map((r) => patchSort(r.patch)!);
    expect(at).toEqual([...at].sort((a, b) => b - a));
    expect(rows.at(-1)!.patch).toBe('x');
  });
  test('patches are unique, and patchOf finds each memory its own', () => {
    const all = rows.flatMap((r) => [r.patch, ...(r.cells ?? []).map((c) => c.patch)]);
    expect(new Set(all).size).toBe(all.length);
    for (const m of ALL) expect(inPatch(rows, patchOf(m, zoom))).toContain(m);
  });
  test('opening a patch jumps to its newest memory', () => {
    const library = ALL.filter((m) => sortOf(m) !== null).sort((a, b) => sortOf(b)! - sortOf(a)!);
    for (const r of rows.slice(0, -1)) {
      const first = library.find((m) => sortOf(m)! <= patchSort(r.patch, r.memories)!)!;
      expect(sortOf(first)).toBe(Math.max(...r.memories.map((m) => sortOf(m)!)));
    }
  });
});

test('decades show their years, none of them in the future', () => {
  const rows = quiltOf(ALL, 'decades', TODAY);
  expect(rows.map((r) => r.title)).toEqual(['2020s', '2010s', '1980s', '1970s', '1930s', 'No date']);
  expect(rows[0].cells!.map((c) => c.text)).toEqual(['’20', '’21', '’22', '’23', '’24', '’25', '’26', 'some time']);
  expect(rows[2].cells).toHaveLength(11); // empty years keep their place
  expect(inPatch(rows, '~d1970')).toEqual([seventies]);
});
test('years show their months; what is known less closely has a patch of its own', () => {
  const rows = quiltOf(ALL, 'years', TODAY);
  expect(rows.map((r) => r.title)).toEqual(['2026', '2020', '2019', '1987', '1970s', '1931', 'No date']);
  expect(groupsOf(rows).map((g) => [g.under, g.rows.length])).toEqual([['d2020', 2], ['d2010', 1], ['d1980', 1], ['d1970', 1], ['d1930', 1], [null, 1]]);
  expect(inPatch(rows, 'm2019-6')).toEqual(july19);
  expect(inPatch(rows, '~y1987')).toHaveLength(4); // the two of 1987, the summer and the winter
  const now = quiltOf([day('2026-02-01')], 'years', new Date(2026, 1, 10))[0];
  expect(now.cells!.map((c) => c.text)).toEqual(['Jan', 'Feb', 'some time']);
});
test('New Year parts a winter: every month lies in its own year', () => {
  const rows = quiltOf(ALL, 'seasons', TODAY);
  const [early, late] = (['s2019-3', 's2020-4'] as const).map((p) => rows.find((r) => r.patch === p)!);
  expect([early.title, early.sub, early.year, early.memories]).toEqual(['Winter', '’19/20', 2019, [dec19]]);
  expect(early.cells!.map((c) => [c.patch, c.text])).toEqual([['m2019-11', 'Dec'], ['~s2019-3', 'some time']]);
  expect([late.title, late.sub, late.year, late.memories]).toEqual(['Winter', '’19/20', 2020, [jan20]]);
  expect(late.cells!.map((c) => [c.patch, c.text])).toEqual([['m2020-0', 'Jan'], ['m2020-1', 'Feb'], ['~s2020-4', 'some time']]);
  expect([patchOf(day('2020-02-29'), 'seasons'), patchOf(day('2020-03-01'), 'seasons')]).toEqual(['m2020-1', 'm2020-2']);
  expect(quiltOf([day('2020-02-29')], 'seasons', TODAY)[0].patch).toBe('s2020-4');
  expect(inPatch(rows, '~s1987-1')).toEqual([summer87]);
  expect(inPatch(rows, '~s1987-3')).toEqual([winter87]);
  expect(rows.find((r) => r.patch === '?y1987')!.memories).toHaveLength(2);
});
test('months show their days, a few together', () => {
  const rows = quiltOf([...ALL, mem({ recorded_at: '2019-07-01T00:00:00+02:00', recorded_at_precision: 'month' })], 'months', TODAY);
  const july = rows.find((r) => r.patch === 'm2019-6')!;
  expect(july.cells!.map((c) => [c.text, c.memories.length])).toEqual([['', 0], ['', 0], ['', 1], ['', 1], ['', 0], ['', 0], ['some time', 1]]);
  expect(['2019-07-01', '2019-07-05', '2019-07-06', '2019-07-25', '2019-07-26', '2019-07-31'].map((d) => patchOf(day(d), 'months'))).toEqual(['p2019-6-0', 'p2019-6-0', 'p2019-6-1', 'p2019-6-4', 'p2019-6-5', 'p2019-6-5']);
  expect([patchName('p2019-6-2'), patchVague('p2019-6-2'), patchVague('p2019-6-4')]).toEqual(['July 2019', 'around the 13th', 'around the 23rd']);
  expect(rows.map((r) => `${r.title} ${r.sub}`.trim())).toEqual([
    '2026 some time', 'Jan', 'Dec', 'Jul', 'Winter some time', 'Summer some time', '1987 some time', '1970s some time', '1931 some time', 'No date',
  ]);
});
describe('seasons and months lie under their year', () => {
  const years = (all: Memory[], zoom: 'seasons' | 'months') => groupsOf(quiltOf(all, zoom, TODAY)).map((g) => [g.under, ...g.rows.map((r) => r.patch)]);
  test('one line per year', () => {
    expect(years(ALL, 'seasons')).toEqual([['y2026', '?y2026'], ['y2020', 's2020-4'], ['y2019', 's2019-3', 's2019-1'], ['y1987', 's1987-3', 's1987-1', '?y1987'], ['~d1970', '~d1970'], ['y1931', '?y1931'], [null, 'x']]);
    expect(years(ALL, 'months')).toEqual([['y2026', '?y2026'], ['y2020', 'm2020-0'], ['y2019', 'm2019-11', 'm2019-6'], ['y1987', '~s1987-3', '~s1987-1', '?y1987'], ['~d1970', '~d1970'], ['y1931', '?y1931'], [null, 'x']]);
  });
  test('the winter that starts a year is its last row, the one that ends it the first', () => {
    const eighties = mem({ recorded_at: '1980-01-01T00:00:00+01:00', recorded_at_precision: 'decade' });
    expect(years([day('1989-04-02'), eighties, day('1990-01-05'), day('1990-07-05')], 'seasons')).toEqual([['y1990', 's1990-1', 's1990-4'], ['y1989', 's1989-0'], ['~d1980', '~d1980']]);
    expect(years([day('1990-12-31'), day('1990-01-01'), day('1990-03-01')], 'seasons')).toEqual([['y1990', 's1990-3', 's1990-0', 's1990-4']]);
    expect(years([day('1989-12-02'), season('Winter 1989', '1989-12-01'), day('1990-01-05')], 'months')).toEqual([['y1990', 'm1990-0'], ['y1989', '~s1989-3', 'm1989-11']]);
  });
  test('the line holds all of them', () => {
    const rows = quiltOf(ALL, 'seasons', TODAY);
    expect(inPatch(rows, 'y2019')).toEqual(expect.arrayContaining([dec19, ...july19]));
    expect(inPatch(rows, 'y2019')).toHaveLength(3);
    expect(inPatch(rows, 'y2020')).toEqual([jan20]);
    expect(rows[rowWith(rows, 'y2019')].patch).toBe('s2019-3');
    expect(inPatch(rows, 'y2018')).toBeNull();
    expect(quiltOf(ALL, 'decades', TODAY).every((r) => r.year === null && r.under === null)).toBe(true);
    expect(inPatch(quiltOf(ALL, 'years', TODAY), 'd2020')).toHaveLength(2);
  });
});
test('what claims to be from the future keeps its place in the row', () => {
  const row = quiltOf([day('2031-05-28')], 'years', TODAY)[0];
  expect(row.cells!.map((c) => [c.text, c.memories.length])).toEqual([['Jan', 0], ['Feb', 0], ['Mar', 0], ['Apr', 0], ['May', 1], ['some time', 0]]);
});
test('a wrong clock loses no memory', () => {
  const ahead = day('2031-05-01');
  for (const zoom of ZOOMS) expect(inPatch(quiltOf([ahead], zoom, TODAY), patchOf(ahead, zoom))).toEqual([ahead]);
});
test('names', () => {
  expect((['d1980', 'y1987', 's1987-1', 's1999-3', 's2000-4', 'm2019-6', 'x'] as const).map(patchName)).toEqual(['1980s', '1987', 'Summer 1987', 'Winter 1999/00', 'Winter 1999/00', 'July 2019', 'No date yet']);
  expect((['~d1980', '?y1987', '~s1987-1', 's1999-3', 's2000-4', '~s1999-3', 'y1987', 'x'] as const).map(patchVague)).toEqual(['some time in these years', 'some time in the year', 'some time in the season', 'up to New Year', 'from New Year on', 'some time in the season', '', '']);
  expect((['~s1989-3', 'm1990-0', 'x'] as const).map(patchDecade)).toEqual([1980, 1990, 'x']);
});
test('first comes the fullest known time', () => {
  expect(fullestOf(quiltOf(ALL, 'months', TODAY))).toBe('m2019-6');
  expect(fullestOf(quiltOf([seventies, undated, undated], 'decades', TODAY))).toBe('x');
  expect(fullestOf(quiltOf([seventies, year(1980)], 'years', TODAY))).toBe('y1980'); // as full: the newer
  expect(fullestOf([])).toBeNull();
});

describe('zooming stays at the same time', () => {
  const at = Object.fromEntries(ZOOMS.map((z) => [z, quiltOf(ALL, z, TODAY)])) as Record<(typeof ZOOMS)[number], ReturnType<typeof quiltOf>>;
  const go = (patch: Parameters<typeof carry>[0], from: keyof typeof at, to: keyof typeof at) => carry(patch, inPatch(at[from], patch)!, at[to]);
  test('closer', () => {
    expect(go('y2019', 'decades', 'years')).toBe('y2019');
    expect(go('y2019', 'years', 'seasons')).toBe('y2019'); // its line
    expect(go('m2019-6', 'years', 'seasons')).toBe('m2019-6');
    expect(go('s2019-1', 'seasons', 'months')).toBe('m2019-6');
    expect(go('x', 'decades', 'months')).toBe('x');
  });
  test('farther', () => {
    expect(go('m2019-6', 'months', 'seasons')).toBe('m2019-6');
    expect(go('s2019-1', 'seasons', 'years')).toBe('m2019-6');
    expect(go('m2019-6', 'years', 'decades')).toBe('y2019');
    expect(go('s2019-3', 'seasons', 'years')).toBe('m2019-11');
    expect(go('s2020-4', 'seasons', 'years')).toBe('m2020-0');
    expect(go('~s1987-1', 'months', 'decades')).toBe('y1987');
  });
  test('from an empty patch farther out to what is around it', () => {
    const all = [day('2019-07-20'), day('2019-04-10'), day('2018-12-20'), day('2005-07-01'), day('2011-07-01'), mem({ recorded_at: '1980-01-01T00:00:00+01:00', recorded_at_precision: 'decade' }), year(1988)];
    const to = (patch: Patch, zoom: Zoom) => carry(patch, [], quiltOf(all, zoom, TODAY));
    expect([to('p2019-6-0', 'seasons'), to('p2019-6-0', 'years'), to('p2019-6-0', 'decades')]).toEqual(['m2019-6', 'm2019-6', 'y2019']);
    expect([to('m2011-2', 'decades'), to('m2011-2', 'seasons')]).toEqual(['y2011', 's2011-1']);
    expect([to('y1989', 'years'), to('m2019-0', 'seasons')]).toEqual(['y1988', 's2018-3']);
  });
  test('from an empty patch to the nearest row', () => {
    expect(go('y1985', 'decades', 'years')).toBe('y1987');
    expect(carry('y1985', [], [])).toBeNull();
  });
  test('rowWith finds the row to scroll to', () => {
    expect(at.years[rowWith(at.years, 'm2019-6')].patch).toBe('y2019');
    expect(rowWith(at.years, 'm1950-1')).toBe(-1);
  });
  test('there is an end on both sides', () => {
    expect([zoomBy('decades', -1), zoomBy('decades', 1), zoomBy('months', 1)]).toEqual([null, 'years', null]);
  });
});
