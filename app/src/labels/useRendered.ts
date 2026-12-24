// Labels as the server draws them (api.md §3.14). The app never makes a code (ADR 0014): it
// asks, keeps the answers, and shows them.

import { useEffect, useMemo, useState } from 'react';

import type { ApiClient, LabelSpec, RenderedLabel } from '../api';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';

const kept = new Map<string, RenderedLabel>();
const MAX_KEPT = 300;
const MAX_REQUEST = 48;

/** Asks for those not kept yet, at most 48 at a time. */
async function fetchLabels(client: ApiClient, wanted: { key: string; spec: LabelSpec }[]): Promise<void> {
  const missing = wanted.filter((w, i) => !kept.has(w.key) && wanted.findIndex((x) => x.key === w.key) === i);
  for (let i = 0; i < missing.length; i += MAX_REQUEST) {
    const part = missing.slice(i, i + MAX_REQUEST);
    const drawn = await client.renderLabels(part.map((w) => w.spec));
    part.forEach((w, j) => kept.set(w.key, drawn[j]));
  }
  while (kept.size > MAX_KEPT) kept.delete(kept.keys().next().value!);
}

export function useRendered(specs: LabelSpec[]): { labels: (RenderedLabel | null)[]; error: unknown; retry: () => void } {
  const { client, viewerBaseUrl } = useAppState();
  const archive = useArchive();
  const [state, setState] = useState<{ error: unknown; round: number }>({ error: null, round: 0 });

  // The words and the code of a label come from its memory: part of the key.
  const wanted = specs.map((spec) => {
    const m = archive.byId.get(spec.target.id);
    const a = archive.albumById.get(spec.target.id);
    const source = m ? [m.slug, m.title, m.recorded_at, m.recorded_at_precision, m.date_label] : [a?.slug, a?.title, a?.memory_ids.length];
    return { spec, key: JSON.stringify([viewerBaseUrl, source, spec]) };
  });
  const all = wanted.map((w) => w.key).join('\n');
  const latest = useMemo(() => wanted, [all]); // eslint-disable-line -- `all` stands for `wanted`

  useEffect(() => {
    if (client === null || latest.every((w) => kept.has(w.key))) return;
    let gone = false;
    // A slider asks many times a second: wait for a moment of rest.
    const timer = setTimeout(() => {
      fetchLabels(client, latest).then(
        () => !gone && setState((s) => ({ error: null, round: s.round + 1 })),
        (error: unknown) => !gone && setState((s) => ({ ...s, error })),
      );
    }, 60);
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  }, [client, latest, state.round]);

  return {
    labels: latest.map((w) => kept.get(w.key) ?? null),
    error: state.error,
    retry: () => setState((s) => ({ error: null, round: s.round + 1 })),
  };
}
