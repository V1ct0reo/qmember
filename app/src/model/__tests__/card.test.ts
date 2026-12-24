import { cardSize, MAT, peopleLine, shapeOf, slant } from '../card';
import { mem } from './memories';

const pic = (width: number, height: number) => mem({ poster: { width, height } });
const screens = [{ width: 360, height: 640 }, { width: 412, height: 915 }];

test.each(screens)('the card fits the screen in every shape (%o)', (screen) => {
  for (const m of [pic(4000, 3000), pic(3000, 4000), pic(6000, 2000), pic(1000, 1000), pic(1080, 2400), mem({ kind: 'audio', poster: null }), mem({ kind: 'document', poster: null })]) {
    const s = cardSize(m, screen);
    expect(s.width).toBeLessThanOrEqual(screen.width - 8);
    expect(s.width).toBeGreaterThanOrEqual(160);
    expect(s.height).toBeLessThanOrEqual(Math.round(screen.height * 0.52) + 1);
  }
});
test('the picture keeps its shape inside the white border', () => {
  const s = cardSize(pic(4000, 3000), screens[1]);
  expect((s.width - 2 * MAT) / (s.height - 2 * MAT)).toBeCloseTo(4 / 3, 1);
});
test('shapes', () => {
  expect([[300, 100], [300, 200], [200, 200], [200, 300]].map(([width, height]) => shapeOf({ width, height }))).toEqual(['pano', 'land', 'quad', 'tall']);
});
test('the slant of a line never changes and stays small', () => {
  expect(slant('01M9', 2, 'land')).toEqual(slant('01M9', 2, 'land'));
  for (let i = 0; i < 50; i++) expect(Math.abs(slant(`id${i}`, 1, 'tall').rotate)).toBeLessThanOrEqual(0.9);
});
test('people and tags on one line', () => {
  expect(peopleLine({ people: ['Elsa', 'Karl', 'Paul'], tags: ['green canoe'] })).toBe('Elsa, Karl & Paul #greencanoe');
  expect(peopleLine({})).toBe('');
});
