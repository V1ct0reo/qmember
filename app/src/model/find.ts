// Search, type-ahead and similar memories, on the list the app already has (ADR 0025).

import type { Memory } from '../api';
import { formatRecordedDate } from '../api/memory';
import { decadeOf, isScanDate, sortOf } from './time';

const STOP = new Set('that the a an of and with from in on at to my our is it this those some me about for one where when thing'.split(' '));
const KIND_WORDS: Record<string, string> = {
  recording: 'audio', recordings: 'audio', sound: 'audio', audio: 'audio', voice: 'audio', tape: 'audio',
  video: 'video', videos: 'video', film: 'video', films: 'video', clip: 'video',
  photo: 'image', photos: 'image', picture: 'image', pictures: 'image',
  document: 'document', documents: 'document',
};

/** Lower case without accents, so "Oma" finds "Öma" and "Rene" finds "René". */
export const plain = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();

function stem(word: string): string {
  const w = plain(word).replace(/[^\p{L}\p{N}]/gu, '');
  return w.length > 4 ? w.replace(/(ing|s)$/, '') : w;
}

export interface Query {
  kinds: Set<string>;
  words: string[];
}

export function parseQuery(text: string): Query {
  const kinds = new Set<string>();
  const words: string[] = [];
  for (const raw of text.split(/\s+/)) {
    const w = plain(raw).replace(/[^\p{L}\p{N}]/gu, '');
    if (w === '' || STOP.has(w)) continue;
    if (KIND_WORDS[w]) kinds.add(KIND_WORDS[w]);
    else words.push(stem(w));
  }
  return { kinds, words };
}

export interface Names {
  albums: ReadonlyMap<string, string>;
  members: ReadonlyMap<string, string>;
}

function haystack(m: Memory, names: Names): string[] {
  const decade = decadeOf(m);
  return [
    m.title, m.note ?? '', ...(m.people ?? []), ...(m.tags ?? []), m.place ?? '',
    isScanDate(m) ? '' : formatRecordedDate(m), decade === 'x' ? '' : `${decade}s`,
    ...m.groups.map((g) => names.albums.get(g) ?? ''), names.members.get(m.uploaded_by) ?? m.uploaded_by,
  ].join(' ').split(/[\s,.'’"“”:;!?()/-]+/).map(stem).filter(Boolean);
}

/** Every word has to begin a word of the memory; a kind word filters by kind. */
export function search(text: string, memories: readonly Memory[], names: Names): Memory[] {
  const q = parseQuery(text);
  if (q.words.length === 0 && q.kinds.size === 0) return [];
  return memories.filter((m) => {
    if (q.kinds.size > 0 && !q.kinds.has(m.kind)) return false;
    if (q.words.length === 0) return true;
    const hay = haystack(m, names);
    return q.words.every((w) => hay.some((h) => h.startsWith(w)));
  });
}

/** People and tags with how often they appear. */
export interface Known {
  type: 'person' | 'tag';
  name: string;
  count: number;
}

export function knownNames(memories: readonly Memory[]): Known[] {
  const count = (type: Known['type'], get: (m: Memory) => readonly string[] | undefined) => {
    const c = new Map<string, number>();
    for (const m of memories) for (const n of get(m) ?? []) c.set(n, (c.get(n) ?? 0) + 1);
    return [...c].map(([name, n]) => ({ type, name, count: n })).sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
  };
  return [...count('person', (m) => m.people), ...count('tag', (m) => m.tags)];
}

const begins = (name: string, typed: string) => plain(name).split(' ').some((w) => w.startsWith(typed)) || plain(name).startsWith(typed);
export const keyOf = (k: Pick<Known, 'type' | 'name'>) => `${k.type}:${k.name}`;

/** Suggestions while typing: people first, at most five. */
export function suggest(typed: string, known: readonly Known[], chosen: ReadonlySet<string>): Known[] {
  const t = plain(typed.trim());
  if (t === '') return [];
  return known.filter((k) => !chosen.has(keyOf(k)) && begins(k.name, t)).slice(0, 5);
}

/** Who and what is often together with those already chosen; without any, the most frequent people. */
export function often(chosen: ReadonlySet<string>, memories: readonly Memory[], known: readonly Known[]): Known[] {
  if (chosen.size === 0) return known.filter((k) => k.type === 'person').slice(0, 5);
  const c = new Map<string, number>();
  for (const m of memories) {
    const keys = [...(m.people ?? []).map((n) => `person:${n}`), ...(m.tags ?? []).map((n) => `tag:${n}`)];
    if (keys.some((k) => chosen.has(k))) for (const k of keys) if (!chosen.has(k)) c.set(k, (c.get(k) ?? 0) + 1);
  }
  const by = new Map(known.map((k) => [keyOf(k), k]));
  return [...c].sort((a, b) => b[1] - a[1]).slice(0, 5).flatMap(([k]) => by.get(k) ?? []);
}

/** Up to nine memories close in time, on the same subject or with the same people, taking turns, each with the reason. */
export function similar(memory: Memory, all: readonly Memory[]): { memory: Memory; why: string }[] {
  const s = sortOf(memory);
  const rest = all.filter((m) => m.id !== memory.id && m.link_state.state === 'active');
  const near = (m: Memory) => {
    const t = sortOf(m);
    return s === null || t === null ? 1000 : Math.abs(t - s);
  };
  const uses = new Map<string, number>();
  for (const m of all) for (const t of m.tags ?? []) uses.set(t, (uses.get(t) ?? 0) + 1);
  const rare = (t: string) => uses.get(t) ?? 1;

  const time = rest
    .filter((m) => near(m) < 1.6)
    .sort((a, b) => near(a) - near(b))
    .map((m) => {
      const sameDay = ['day', 'exact'].includes(memory.recorded_at_precision) && formatRecordedDate(m) === formatRecordedDate(memory);
      return { memory: m, why: sameDay ? 'the same day' : formatRecordedDate(m) };
    });
  const tags = rest
    .flatMap((m) => {
      const t = (memory.tags ?? []).filter((x) => m.tags?.includes(x)).sort((a, b) => rare(a) - rare(b))[0];
      return t === undefined ? [] : [{ memory: m, why: `also ${t}`, t }];
    })
    .sort((a, b) => rare(a.t) - rare(b.t) || near(a.memory) - near(b.memory));
  const people = rest
    .map((m) => ({ memory: m, shared: (m.people ?? []).filter((p) => memory.people?.includes(p)) }))
    .filter((x) => x.shared.length > 0)
    .sort((a, b) => b.shared.length - a.shared.length || near(a.memory) - near(b.memory))
    .map((x) => ({ memory: x.memory, why: `also ${x.shared.slice(0, 2).join(', ')}` }));

  const out = new Map<string, { memory: Memory; why: string }>();
  for (let round = 0; round < 4; round++) {
    for (const list of [time, tags, people]) {
      const next = list.find((x) => !out.has(x.memory.id));
      if (next && out.size < 9) out.set(next.memory.id, { memory: next.memory, why: next.why });
    }
  }
  return [...out.values()];
}
