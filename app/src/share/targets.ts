// Where something shared into Qmember can go (ADR 0026 §7). The list is also kept on the phone,
// so the share screen knows the albums while the server is out of reach.

import type { Album, Feature } from '../api';

export interface ShareTargets {
  /** The server knows albums at all. */
  albums: boolean;
  /** It takes an album's ID from the app, so a new one can wait in the queue. */
  albumIds: boolean;
  /** Newest first. */
  list: { id: string; title: string; shelf: boolean }[];
}

const MOST = 200;

export function targetsOf(features: readonly Feature[], albums: readonly Album[]): ShareTargets {
  return {
    albums: features.includes('albums'),
    albumIds: features.includes('album_ids'),
    // Finalise puts an own upload into every album one can see (api.md §3.4, §3.10). ULIDs sort by age.
    list: albums
      .filter((a) => a.link_state.state === 'active')
      .sort((a, b) => (a.id < b.id ? 1 : -1))
      .slice(0, MOST)
      .map((a) => ({ id: a.id, title: a.title, shelf: a.shelf === true })),
  };
}

/** What was kept, or null when it is missing or not readable. */
export function parseTargets(raw: string | null): ShareTargets | null {
  if (raw === null) return null;
  try {
    const v = JSON.parse(raw) as Partial<ShareTargets> | null;
    if (typeof v !== 'object' || v === null || !Array.isArray(v.list)) return null;
    return {
      albums: v.albums === true,
      albumIds: v.albumIds === true,
      list: v.list.filter((a) => typeof a?.id === 'string' && typeof a?.title === 'string').map((a) => ({ id: a.id, title: a.title, shelf: a.shelf === true })),
    };
  } catch {
    return null;
  }
}
