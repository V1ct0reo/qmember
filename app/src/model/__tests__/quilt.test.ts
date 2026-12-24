import { patchOf, patchSort, quiltOf } from '../quilt';
import { sortOf } from '../time';
import { mem, year } from './memories';

const seventies = mem({ recorded_at: '1970-01-01T00:00:00+01:00', recorded_at_precision: 'decade' });
const undated = mem({ recorded_at: null, recorded_at_precision: 'unknown' });

test('every memory has exactly one patch, and no year lies in the future', () => {
  const all = [year(1987), year(1987), year(2026), year(1931), seventies, undated];
  const q = quiltOf(all, 2026);
  expect(q.rows[0].decade).toBe(1930);
  expect(q.rows.at(-1)!.years.map((y) => y.year)).toEqual([2020, 2021, 2022, 2023, 2024, 2025, 2026]);
  expect(q.rows.reduce((n, r) => n + r.count, 0) + q.undated.length).toBe(all.length);
  expect(q.rows.find((r) => r.decade === 1970)!.some).toEqual([seventies]);
});
test('jumping to a patch reaches its newest memory', () => {
  for (const m of [year(1987), seventies]) expect(sortOf(m)!).toBeLessThanOrEqual(patchSort(patchOf(m))!);
  expect(patchSort(patchOf(undated))).toBeNull();
});
