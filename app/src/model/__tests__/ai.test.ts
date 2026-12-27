import type { AiHits, AiModel, AiStatus, Draft } from '../../api';
import { cardFor, draftCost, faceCrop, fitting, inUse, libraryText, onlyHere, progress, speedRows, timeText, withTask } from '../ai';

const model = (id: string, task: string, more: Partial<AiModel> = {}): AiModel => ({
  id, task, name: id, licence: 'MIT', needs_gb: 4, note: '', version: '1', installed: true, done: 0, failed: 0, median_ms: 0, drafts: 0, picked: 0, ...more,
});
const status = (more: Partial<AiStatus> = {}): AiStatus => ({
  reachable: true, gpu: null, may_change: true, my_faces: false, pictures: 10, face_pictures: 4, waiting_drafts: 0,
  settings: {
    embed: { on: true, model: 'a', compare: ['b'] }, faces: { on: false, model: 'f', compare: [] }, describe: { on: false, model: 'd', compare: [] }, language: 'en',
  },
  models: [model('a', 'embed', { done: 10 }), model('b', 'embed', { done: 3, failed: 1 }), model('f', 'faces', { done: 1 }), model('d', 'describe')],
  ...more,
});

describe('models in use', () => {
  it('lists the one in use first and skips those the service no longer has', () => {
    const s = status();
    expect(inUse(s, 'embed').map((m) => m.id)).toEqual(['a', 'b']);
    s.settings.embed.compare = ['gone', 'a', 'b'];
    expect(inUse(s, 'embed').map((m) => m.id)).toEqual(['a', 'b']);
  });
  it('keeps comparing the model that was in use before', () => {
    const next = withTask(status().settings, 'embed', { model: 'b' });
    expect(next.embed).toEqual({ on: true, model: 'b', compare: ['a'] });
    expect(withTask(next, 'embed', { compare: [] }).embed.compare).toEqual([]);
    expect(next.faces).toEqual(status().settings.faces);
  });
  it('counts what is left, over all models, and only for what is on', () => {
    expect(progress(status())).toEqual({ done: 14, total: 20 });
    const s = status();
    s.settings.faces.on = true;
    expect(progress(s)).toEqual({ done: 15, total: 24 });
    s.models[1].installed = false;
    expect(progress(s)).toEqual({ done: 11, total: 14 });
  });
});

describe('time and cards', () => {
  it('names durations', () => {
    expect([8.6, 999, 1500, 42_000, 200_000].map(timeText)).toEqual(['9 ms', '999 ms', '1.5 s', '42 s', '3 min']);
    expect([[1, 1000], [10, 50_000], [300, 50_000], [9000, 50_000]].map(([ms, n]) => libraryText(ms, n))).toEqual(['under a minute', '8 min', '4 hours', '5 days']);
  });
  it('finds the smallest usual card', () => {
    expect([2, 6, 7, 10, 24, 40].map(cardFor)).toEqual([4, 6, 8, 12, 24, 40]);
  });
  it('reads the benchmark, and gets by without one', () => {
    const [a, b] = speedRows([model('a', 'embed', { measured: { gpu_ms: 10, cpu_ms: 150, found_en: 0.9, found_de: 0.8, on_gpu: 0.6 } }), model('b', 'faces', { measured: { recall: 0.7 } })], 'de');
    expect(a).toMatchObject({ gain: 15, quality: 0.8, split: true, card: 4 });
    expect(b).toMatchObject({ gain: null, gpu: null, quality: 0.7, split: false });
  });
  it('says what a draft cost', () => {
    const d = { id: 'x', state: 'open', ms: 2400, load_ms: 9000, on_gpu: 0.55, device: 'cuda' } as Draft;
    expect(draftCost(d)).toBe('2.4 s 55% on the card, after 9.0 s of loading');
    expect(draftCost({ ...d, on_gpu: 1, load_ms: 100 })).toBe('2.4 s on the card');
    expect(draftCost({ ...d, device: 'cpu', on_gpu: 0, load_ms: 0 })).toBe('2.4 s without the graphics card');
    expect(draftCost({ ...d, ms: undefined })).toBe('');
  });
});

describe('comparing searches', () => {
  const hits = (...ids: string[]) => ({ results: ids.map((memory_id) => ({ memory_id, score: 0 })) }) as unknown as AiHits;
  it('marks what only one model found', () => {
    const all = [hits('a', 'b', 'c'), hits('b', 'd', 'a')];
    expect([...onlyHere(all, 0, 2)]).toEqual(['a']);
    expect([...onlyHere(all, 1, 2)]).toEqual(['d']);
    expect([...onlyHere(all, 1, 3)]).toEqual(['d']);
    expect(onlyHere([all[0]], 0, 3).size).toBe(0);
  });
});

describe('fitting', () => {
  const hits = (mean: number | undefined, ...scores: number[]) => ({ mean, results: scores.map((score, i) => ({ memory_id: String(i), score })) });
  it('stops where results are nearer to any picture than to the best one', () => {
    expect(fitting(hits(0, 0.1, 0.09, 0.08, 0.06, 0.04, 0.01))).toBe(4);
    expect(fitting(hits(0.18, 0.3, 0.29, 0.28, 0.25, 0.23, 0.22))).toBe(4); // CLIP's scores are all high
  });
  it('shows a few in any case, and never too many', () => {
    expect(fitting(hits(0, 0.1, 0.01, 0.01, 0.01))).toBe(3);
    expect(fitting(hits(0))).toBe(0);
    expect(fitting(hits(0, 0.1))).toBe(1);
    expect(fitting(hits(0, ...Array<number>(80).fill(0.1)))).toBe(30);
    expect(fitting(hits(undefined, ...Array<number>(80).fill(0.1)))).toBe(30);
  });
});

describe('faceCrop', () => {
  const picture = { width: 1000, height: 500 };
  it('puts the face into the middle of the window', () => {
    const c = faceCrop([0.45, 0.4, 0.1, 0.2], picture, 90);
    const scale = c.width / 1000;
    expect(scale).toBeCloseTo(90 / 150);
    expect(c.left + 0.5 * 1000 * scale).toBeCloseTo(45);
    expect(c.top + 0.5 * 500 * scale).toBeCloseTo(45);
  });
  it('never shows what is outside the picture', () => {
    for (const box of [[0, 0, 0.1, 0.2], [0.95, 0.9, 0.1, 0.2], [-0.05, 0, 1.2, 1.3], [0.5, 0.5, 0, 0]] as [number, number, number, number][]) {
      const c = faceCrop(box, picture, 60);
      expect(c.left).toBeLessThanOrEqual(0);
      expect(c.top).toBeLessThanOrEqual(0);
      expect(c.left + c.width).toBeGreaterThanOrEqual(60 - 1e-6);
      expect(c.top + c.height).toBeGreaterThanOrEqual(60 - 1e-6);
    }
  });
});
