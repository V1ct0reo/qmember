// How each overview is looked at. Remembered while the app runs, shared by the screens that
// use the same one.

import { createContext, useContext, useMemo, useState, type ReactNode } from 'react';

import { COLUMNS, type Layout } from '../model/layout';
import type { Zoom } from '../model/quilt';

export type Place = 'library' | 'find' | 'album';

interface ViewSettings {
  layouts: Record<Place, Layout>;
  setLayout(place: Place, layout: Layout): void;
  columns(layout: Layout): number;
  setColumns(layout: Layout, n: number): void;
  /** How close the Years page is. */
  zoom: Zoom;
  setZoom(zoom: Zoom): void;
}

const ViewContext = createContext<ViewSettings | null>(null);

export function ViewSettingsProvider({ children }: { children: ReactNode }) {
  const [layouts, setLayouts] = useState<Record<Place, Layout>>({ library: 'tiles', find: 'list', album: 'gallery' });
  const [cols, setCols] = useState<Partial<Record<Layout, number>>>({});
  const [zoom, setZoom] = useState<Zoom>('decades');
  const value = useMemo<ViewSettings>(() => ({
    layouts,
    setLayout: (place, layout) => setLayouts((l) => ({ ...l, [place]: layout })),
    columns: (layout) => (layout === 'list' ? 1 : (cols[layout] ?? COLUMNS[layout].start)),
    setColumns: (layout, n) => setCols((c) => ({ ...c, [layout]: n })),
    zoom,
    setZoom,
  }), [layouts, cols, zoom]);
  return <ViewContext.Provider value={value}>{children}</ViewContext.Provider>;
}

export function useViewSettings(): ViewSettings {
  const v = useContext(ViewContext);
  if (v === null) throw new Error('useViewSettings must be used inside ViewSettingsProvider');
  return v;
}
