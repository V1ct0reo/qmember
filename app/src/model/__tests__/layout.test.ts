import { bandsOf, columnsAfterPinch, indexAt, layOut, rangeSelection, type Item, type Layout } from '../layout';
import { mem, year } from './memories';

const many = Array.from({ length: 120 }, (_, i) =>
  year(2026 - Math.floor(i / 2), { kind: i % 9 === 0 ? 'video' : i % 7 === 0 ? 'audio' : 'image', poster: i % 7 === 0 ? null : { width: i % 4 === 0 ? 1600 : 900, height: 900 } }),
);
const overlaps = (a: Item, b: Item) => a.x < b.x + b.w - 0.01 && b.x < a.x + a.w - 0.01 && a.y < b.y + b.h - 0.01 && b.y < a.y + a.h - 0.01;

test.each<[Layout, number]>([['list', 1], ['tiles', 1], ['tiles', 2], ['tiles', 3], ['gallery', 2], ['gallery', 3], ['gallery', 6], ['mini', 7]])(
  '%s with %i columns: every memory once, nothing overlaps, all inside',
  (layout, columns) => {
    const { items, height } = layOut(many, { layout, columns, width: 390, headings: true });
    expect(items.filter((i) => i.type === 'memory')).toHaveLength(many.length);
    items.forEach((a, i) => {
      expect(a.x).toBeGreaterThanOrEqual(0);
      expect(a.x + a.w).toBeLessThanOrEqual(390.01);
      expect(a.y + a.h).toBeLessThanOrEqual(height);
      for (const b of items.slice(i + 1, i + 40)) expect(overlaps(a, b)).toBe(false);
    });
  },
);

describe('the colour behind the memories', () => {
  const height = 2000;
  const at = (y: number, y0: number): Item => ({ type: 'memory', memory: year(y), index: 0, x: 0, y: y0, w: 390, h: 78 });

  test('bands follow each other without a gap and fill the content', () => {
    const { items, height: h } = layOut(many, { layout: 'list', columns: 1, width: 390, headings: true });
    const bands = bandsOf(items, h);
    expect(bands[0].top).toBe(0);
    bands.forEach((b, i) => expect(b.top + b.height).toBeCloseTo(bands[i + 1]?.top ?? h));
    expect(bands.map((b) => b.decade)).toEqual([2020, 2010, 2000, 1990, 1980, 1970, 1960]);
  });
  test('a short decade gets a short transition, so two never meet', () => {
    const bands = bandsOf([at(1990, 0), at(1980, 600), at(1970, 678)], height);
    expect(bands[1].fade).toBeLessThanOrEqual(39);
    expect(bands[1].top + bands[1].fade).toBeLessThanOrEqual(bands[2].top);
  });
  test('nothing to show, no colour', () => expect(bandsOf([], 500)).toEqual([]));
});

describe('choosing a range by holding and dragging', () => {
  const order = ['a', 'b', 'c', 'd', 'e'];
  const sel = (before: string[], a: number, b: number) => [...rangeSelection(order, new Set(before), a, b)].sort().join('');
  test('everything in between, in both directions', () => {
    expect(sel([], 1, 3)).toBe('bcd');
    expect(sel([], 3, 1)).toBe('bcd');
  });
  test('what was chosen before stays, also when the drag goes back', () => {
    expect(sel(['a'], 2, 4)).toBe('acde');
    expect(sel(['a'], 2, 2)).toBe('ac');
  });
  test('starting on a chosen one takes the range out', () => expect(sel(['a', 'b', 'c', 'e'], 1, 3)).toBe('ae'));
  test('a point between two tiles belongs to the nearer one', () => {
    const { items } = layOut([mem(), mem()], { layout: 'mini', columns: 3, width: 300 });
    expect(indexAt(items, 10, 10)).toBe(0);
    expect(indexAt(items, 290, 10)).toBe(1);
    expect(indexAt([], 5, 5)).toBe(-1);
  });
});

test.each([
  [3, 0.5, 6],
  [3, 1.5, 2],
  [3, 1.13, 2],
  [3, 0.88, 4],
  [3, 1.05, 3],
  [2, 3, 2],
  [6, 0.3, 6],
])('%i columns pinched by %f become %i', (n, scale, expected) => expect(columnsAfterPinch(n, scale, { min: 2, max: 6 })).toBe(expected));
