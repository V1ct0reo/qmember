// The card of one memory: one size for front and back (ADR 0025), and what is on the back.

import type { Memory } from '../api';
import { ratioOf } from './layout';
import { decadeOf } from './time';

export interface Size {
  width: number;
  height: number;
}

/** The white border of a print, on each side. */
export const MAT = 6;

export function cardSize(memory: Memory, screen: Size): Size {
  const maxH = Math.round(Math.min(440, screen.height * 0.52));
  const q = ratioOf(memory);
  if (q === null) {
    if (memory.kind === 'document') {
      const w = Math.round(Math.min(screen.width - 32, maxH * 0.75));
      return { width: w, height: Math.round(w / 0.75) };
    }
    return { width: screen.width - 32, height: Math.min(316, maxH) };
  }
  // Very tall pictures (a phone's screenshot) still get a card wide enough to write on.
  const ratio = Math.max(0.5, q);
  const w = Math.min(screen.width - (ratio > 2.1 ? 16 : 32) - 2 * MAT, (maxH - 2 * MAT) * ratio);
  return { width: Math.round(w) + 2 * MAT, height: Math.round(w / ratio) + 2 * MAT };
}

export type Shape = 'pano' | 'land' | 'quad' | 'tall';

export function shapeOf(size: Size): Shape {
  const q = size.width / size.height;
  return q > 2.1 ? 'pano' : q > 1.2 ? 'land' : q > 0.85 ? 'quad' : 'tall';
}

/** Where the writing starts before it is made smaller to fit; it stops at MIN_WRITING. */
export const START_WRITING: Record<Shape, number> = { pano: 20, land: 24, quad: 27, tall: 27 };
export const MIN_WRITING = 17;

/** A small stable number per memory, so its slant and pen never jump. */
export function seedOf(id: string): number {
  let h = 7;
  for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) % 100_003;
  return h;
}

/** Each line is a little crooked, like handwriting: degrees and indent. */
export function slant(id: string, line: number, shape: Shape): { rotate: number; indent: number } {
  const s = seedOf(id);
  const pano = shape === 'pano';
  return {
    rotate: Number(((((s * (line + 3) * 37) % 100) / 100 - 0.5) * (pano ? 0.8 : 1.8)).toFixed(2)),
    indent: pano ? 0 : (s * (line + 5) * 13) % 13,
  };
}

export type Pen = 'pencil' | 'blue' | 'dark';

export function penOf(memory: Memory): Pen {
  const d = decadeOf(memory);
  if (d === 'x' || d < 1970) return 'pencil';
  return seedOf(memory.id) % 3 === 0 ? 'dark' : 'blue';
}

/** "Elsa, Karl & Paul #lake #boat" */
export function peopleLine(memory: Pick<Memory, 'people' | 'tags'>): string {
  const p = memory.people ?? [];
  const who = p.length > 1 ? `${p.slice(0, -1).join(', ')} & ${p[p.length - 1]}` : (p[0] ?? '');
  return [who, (memory.tags ?? []).map((t) => `#${t.replace(/\s/g, '')}`).join(' ')].filter(Boolean).join(' ');
}
