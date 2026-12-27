// Processing as the screens show it (ADR 0027): which models, how long, what differs between
// them, and where a face is in a picture. Pure, with tests.

import type { AiHits, AiMeasured, AiModel, AiSettings, AiStatus, AiTask, Draft, FaceBox } from '../api';

export const TASKS: { task: AiTask; title: string; sub: string }[] = [
  { task: 'embed', title: 'Search by meaning', sub: 'Finds “snow at grandma’s” without anybody having written it down' },
  { task: 'faces', title: 'Faces', sub: 'Puts photos of the same person together, for you to name' },
  { task: 'describe', title: 'Drafted titles', sub: 'Proposes a title when you ask for one' },
];

export const modelsOf = (status: AiStatus, task: AiTask): AiModel[] => status.models.filter((m) => m.task === task);

/** The one in use first, then those compared with it. */
export function inUse(status: AiStatus, task: AiTask): AiModel[] {
  const s = status.settings[task];
  return [s.model, ...s.compare.filter((id) => id !== s.model)].flatMap((id) => status.models.find((m) => m.id === id && m.task === task) ?? []);
}

export function withTask(settings: AiSettings, task: AiTask, change: Partial<AiSettings[AiTask]>): AiSettings {
  const next = { ...settings[task], ...change };
  // The one that was in use stays compared, so its results stay in view.
  const compare = [...(change.model !== undefined && change.model !== settings[task].model ? [settings[task].model] : []), ...next.compare]
    .filter((id, i, all) => id !== next.model && all.indexOf(id) === i);
  return { ...settings, [task]: { ...next, compare } };
}

/** What is still to do for search and faces, over all models in use and compared. */
export function progress(status: AiStatus): { done: number; total: number } {
  let done = 0;
  let total = 0;
  for (const task of ['embed', 'faces'] as const) {
    if (!status.settings[task].on) continue;
    const pictures = task === 'faces' ? status.face_pictures : status.pictures;
    for (const m of inUse(status, task)) {
      if (!m.installed) continue;
      done += Math.min(pictures, m.done + m.failed);
      total += pictures;
    }
  }
  return { done, total };
}

export function timeText(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`;
  const s = ms / 1000;
  return s < 10 ? `${s.toFixed(1)} s` : s < 100 ? `${Math.round(s)} s` : `${Math.round(s / 60)} min`;
}

/** How long a whole photo library takes. */
export function libraryText(ms: number, photos: number): string {
  const minutes = (ms * photos) / 60_000;
  if (minutes < 1) return 'under a minute';
  if (minutes < 90) return `${Math.round(minutes)} min`;
  const hours = minutes / 60;
  return hours < 48 ? `${Math.round(hours)} hours` : `${Math.round(hours / 24)} days`;
}

/** Sizes of graphics cards people have: 3050 Laptop 4, this 3060 Laptop 6, 3050 8, 3060 12, 4060 Ti 16, 3090 24. */
export const CARDS = [4, 6, 8, 12, 16, 24] as const;

/** The smallest usual card that holds the whole model. */
export const cardFor = (needsGb: number): number => CARDS.find((c) => c >= needsGb) ?? needsGb;

export interface SpeedRow {
  model: AiModel;
  card: number;
  gpu: number | null;
  cpu: number | null;
  /** How often the right picture came first, or faces were put right: 0 to 1. */
  quality: number | null;
  /** How many times faster the card is. */
  gain: number | null;
  /** Part of it had to run on the processor when it was measured. */
  split: boolean;
}

/** Quality in the language somebody searches in; faces by how many of a person's photos are found. */
export function speedRows(models: readonly AiModel[], language: string): SpeedRow[] {
  return models.map((model) => {
    const m: AiMeasured = model.measured ?? {};
    const gpu = m.gpu_ms ?? null;
    const cpu = m.cpu_ms ?? null;
    return {
      model, gpu, cpu,
      card: cardFor(model.needs_gb),
      quality: (language === 'de' ? m.found_de : m.found_en) ?? m.recall ?? null,
      gain: gpu !== null && cpu !== null && gpu > 0 ? cpu / gpu : null,
      split: m.on_gpu !== undefined && m.on_gpu < 0.99,
    };
  });
}

/** The memories that only this one of several answers has among its first `top`. */
export function onlyHere(all: readonly AiHits[], which: number, top: number): Set<string> {
  const others = new Set(all.flatMap((h, i) => (i === which ? [] : h.results.slice(0, top).map((r) => r.memory_id))));
  return new Set(all.length < 2 ? [] : all[which].results.slice(0, top).map((r) => r.memory_id).filter((id) => !others.has(id)));
}

/** At most this many are shown at once. */
const MANY = 30;

/** How many of the first results fit: those nearer to the best one than to a picture taken at random. */
export function fitting(hits: Pick<AiHits, 'results' | 'mean'>): number {
  const { results, mean } = hits;
  if (results.length === 0) return 0;
  if (mean === undefined) return Math.min(results.length, MANY);
  const line = mean + (results[0].score - mean) / 2;
  const n = results.findIndex((r) => r.score < line);
  return Math.min(n < 0 ? results.length : Math.max(n, 3), MANY);
}

export interface Crop {
  width: number;
  height: number;
  left: number;
  top: number;
}

/** Size and place of a picture behind a square window, so that the face fills most of the window. */
export function faceCrop(box: FaceBox, picture: { width: number; height: number }, window: number): Crop {
  const w = Math.max(1, picture.width);
  const h = Math.max(1, picture.height);
  const side = Math.min(Math.max(box[2] * w, box[3] * h, 1) * 1.5, w, h);
  const scale = window / side;
  const place = (centre: number, length: number) => -Math.min(Math.max(centre * length - side / 2, 0), length - side) * scale + 0;
  return { width: w * scale, height: h * scale, left: place(box[0] + box[2] / 2, w), top: place(box[1] + box[3] / 2, h) };
}

/** The size of a picture shown whole within these bounds. */
export function whole(picture: { width: number; height: number }, width: number, height: number): { width: number; height: number } {
  const scale = Math.min(width / Math.max(1, picture.width), height / Math.max(1, picture.height));
  return { width: picture.width * scale, height: picture.height * scale };
}

export const isPending = (d: Draft): boolean => d.state === 'waiting' || d.state === 'running';

/** What a draft cost, in a few words. */
export function draftCost(d: Draft): string {
  if (d.ms === undefined) return '';
  const where = d.device === 'cpu' ? 'without the graphics card' : d.on_gpu !== undefined && d.on_gpu < 0.99 ? `${Math.round(d.on_gpu * 100)}% on the card` : 'on the card';
  const load = d.load_ms !== undefined && d.load_ms > 1500 ? `, after ${timeText(d.load_ms)} of loading` : '';
  return `${timeText(d.ms)} ${where}${load}`;
}
