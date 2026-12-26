// The design's tokens (ADR 0025). Colour is time: each decade has four steps, and everything
// that isn't about a time uses NEUTRAL. A decade's colour lies behind its memories and
// scrolls with them; it never tints the frame of the app. Only where the Years page goes closer
// than decades does each year have a colour of its own.

import type { TextStyle } from 'react-native';

import { colourDecade, type Decade } from './model/time';

export const C = {
  ink: '#3e2933',
  /** Secondary text, 4.5:1 on every ground. */
  ink2: '#6f5a63',
  /** Hairlines and disabled marks only, never text. */
  ink3: '#a5929a',
  card: '#fffbf6',
  line: 'rgba(62,41,51,0.13)',
  soft: 'rgba(62,41,51,0.07)',
  plum: '#533044',
  onPlum: '#fff8ef',
  coral: '#d9604a',
  /** Coral as text. */
  alert: '#a83f2b',
  ok: '#2f6b4f',
  labelBack: '#f4ead6',
  scrim: 'rgba(50,32,41,0.36)',
} as const;

export interface Tint {
  /** The ground. */
  wash: string;
  /** Surfaces and chips on it. */
  patch: string;
  /** Stripes and outlines. */
  mid: string;
  /** Text on them. */
  deep: string;
}

export const NEUTRAL: Tint = { wash: '#f8f3ec', patch: '#ece3d9', mid: '#cfc1b3', deep: '#5a4a50' };

const TINTS: Record<string, Tint> = {
  1940: { wash: '#f5f2ef', patch: '#e8e2db', mid: '#cdc2b7', deep: '#574e45' },
  1950: { wash: '#f9f1e9', patch: '#f0e0cd', mid: '#dbbf9d', deep: '#624b2f' },
  1960: { wash: '#f6f3e4', patch: '#eae4c2', mid: '#d2c589', deep: '#5b5018' },
  1970: { wash: '#fef0e5', patch: '#fcdcc5', mid: '#eeb78e', deep: '#704420' },
  1980: { wash: '#ffeeef', patch: '#fed8db', mid: '#f1b0b7', deep: '#713f45' },
  1990: { wash: '#f7f0fb', patch: '#ecdcf6', mid: '#d3b8e5', deep: '#5c4569' },
  2000: { wash: '#eaf4fe', patch: '#d0e6fc', mid: '#a2c9ef', deep: '#325371' },
  2010: { wash: '#e7f6f7', patch: '#c8ebeb', mid: '#92d1d3', deep: '#1f5a5c' },
  2020: { wash: '#edf6eb', patch: '#d7e9d3', mid: '#afcfa8', deep: '#3e5838' },
  x: { wash: '#f5f2ee', patch: '#e7e2d9', mid: '#cbc3b3', deep: '#554f42' },
};

export const tintOf = (d: Decade): Tint => TINTS[String(colourDecade(d))] ?? NEUTRAL;

/** Eight hues of the same lightness, so neighbouring years always differ and a year keeps its own. */
const YEARS: Tint[] = [
  { wash: '#ffefee', patch: '#ffd4cf', mid: '#f1a8a1', deep: '#6e3d39' },
  { wash: '#fdf1e5', patch: '#f6dbbc', mid: '#e3b47f', deep: '#65461e' },
  { wash: '#f3f5e6', patch: '#dee4bf', mid: '#bbc583', deep: '#4c5121' },
  { wash: '#e9f8ef', patch: '#c4ead4', mid: '#8ad0aa', deep: '#255940' },
  { wash: '#e5f8fa', patch: '#baeaef', mid: '#74ced9', deep: '#05585f' },
  { wash: '#ebf5ff', patch: '#c9e3fe', mid: '#92c3f5', deep: '#2e5072' },
  { wash: '#f4f1ff', patch: '#e1dafe', mid: '#c1b3f1', deep: '#50456f' },
  { wash: '#fdeff8', patch: '#f8d3ea', mid: '#e5a8d0', deep: '#663d59' },
];
/** Three hues on from year to year: the farthest apart for the next one and the one after. */
export const tintOfYear = (year: number): Tint => YEARS[(((year * 3) % 8) + 8) % 8];

/** Kalam is the handwriting on the back of a memory and appears nowhere else. */
export const F = { sans: 'Figtree', serif: 'Fraunces', hand: 'Kalam' } as const;

export const serif = (size: number, line = 1.2): TextStyle => ({
  fontFamily: F.serif, fontWeight: '600', fontSize: size, lineHeight: Math.round(size * line), color: C.ink,
});
export const sans = (size: number, weight: '400' | '600' | '700' = '400', line = 1.35): TextStyle => ({
  fontFamily: F.sans, fontWeight: weight, fontSize: size, lineHeight: Math.round(size * line), color: C.ink,
});

/** A colour per person, from a small set that keeps white letters readable. */
const PEOPLE = ['#5d6f8f', '#a8566b', '#41705d', '#8f5f28', '#7a62a3', '#3f6d86', '#8a4f3d', '#6a6a35'];
export function personColour(handle: string): string {
  if (handle === 'owner') return C.plum;
  let h = 0;
  for (let i = 0; i < handle.length; i++) h = (h * 31 + handle.charCodeAt(i)) % 9973;
  return PEOPLE[h % PEOPLE.length];
}
