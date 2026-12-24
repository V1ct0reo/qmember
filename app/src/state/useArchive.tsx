// The archive as the screens need it: what can be seen, in order, with names, picture
// addresses and codes. Computed once per change of the mirror, not once per screen.

import { createContext, useContext, useMemo, type ReactNode } from 'react';

import { canAddToAlbum, canEditAlbum, nameOf } from '../albums/albums';
import { isActive, resolveViewerUrl, type Album, type Feature, type Memory } from '../api';
import { knownNames, type Known, type Names } from '../model/find';
import { keyOf, latestPrints } from '../model/sheet';
import { sortOf } from '../model/time';
import { URL_POLICY, useAppState } from './AppState';

export interface Archive {
  /** Everything that can be shown, newest first; memories without a date last. */
  library: Memory[];
  byId: ReadonlyMap<string, Memory>;
  shared: Album[];
  shelf: Album[];
  albumById: ReadonlyMap<string, Album>;
  known: Known[];
  names: Names;
  /** The newest print per target key (`memory:…`, `group:…`). */
  codes: ReturnType<typeof latestPrints>;
  hasCode(memoryId: string): boolean;
  has(feature: Feature): boolean;
  /** A person's name; "you" for the caller. */
  person(handle: string): string;
  /** The same without "you": for a signature. */
  personName(handle: string): string;
  /** A viewer address, or null when there is none (yet) or it isn't allowed. */
  url(memory: Memory, what: 'thumb' | 'poster' | 'media' | 'original'): string | null;
  mine(memory: Memory): boolean;
  mayAdd(memory: Memory): boolean;
  mayEdit(album: Album): boolean;
}

const ArchiveContext = createContext<Archive | null>(null);

export function ArchiveProvider({ children }: { children: ReactNode }) {
  const { memories, albums, members, member, prints, health, viewerBaseUrl, serverOrigin } = useAppState();

  const placed = useMemo(() => {
    const active = memories.filter(isActive).map((m) => ({ m, s: sortOf(m) ?? -Infinity }));
    active.sort((a, b) => b.s - a.s || (a.m.id < b.m.id ? 1 : -1));
    const library = active.map((x) => x.m);
    return { library, byId: new Map(library.map((m) => [m.id, m])), known: knownNames(library) };
  }, [memories]);

  const value = useMemo<Archive>(() => {
    const codes = latestPrints(prints);
    const features = new Set(health?.features ?? []);
    const personName = (h: string) => nameOf(h, members, null);
    return {
      ...placed,
      shared: albums.filter((a) => !a.shelf).reverse(),
      shelf: albums.filter((a) => a.shelf).reverse(),
      albumById: new Map(albums.map((a) => [a.id, a])),
      names: { albums: new Map(albums.map((a) => [a.id, a.title])), members: new Map(members.map((m) => [m.handle, m.display_name])) },
      codes,
      hasCode: (id) => codes.has(keyOf({ scope: 'memory', id })),
      has: (f) => features.has(f),
      person: (h) => nameOf(h, members, member),
      personName,
      url(memory, what) {
        const path = memory.paths[what];
        if (!path || viewerBaseUrl === null || serverOrigin === null) return null;
        try {
          return resolveViewerUrl(viewerBaseUrl, path, serverOrigin, URL_POLICY);
        } catch {
          return null;
        }
      },
      mine: (m) => member !== null && (m.uploaded_by === member.handle || !!m.also_uploaded_by?.includes(member.handle)),
      mayAdd: (m) => canAddToAlbum(m, member),
      mayEdit: (a) => canEditAlbum(a, member),
    };
  }, [placed, albums, members, member, prints, health, viewerBaseUrl, serverOrigin]);

  return <ArchiveContext.Provider value={value}>{children}</ArchiveContext.Provider>;
}

export function useArchive(): Archive {
  const value = useContext(ArchiveContext);
  if (value === null) throw new Error('useArchive must be used inside ArchiveProvider');
  return value;
}

/** The memories of an album that this app can show, newest first. */
export function albumMemoriesOf(album: Album, library: readonly Memory[]): Memory[] {
  const ids = new Set(album.memory_ids);
  return library.filter((m) => ids.has(m.id));
}
