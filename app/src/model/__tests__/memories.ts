import type { Memory } from '../../api';

let n = 0;
/** A memory for the model tests; only what matters is given. */
export function mem(over: Partial<Memory> = {}): Memory {
  n += 1;
  return {
    id: `M${n}`, slug: '20261212-7Q2M9XHP4RT0M', kind: 'image', content_type: 'image/jpeg', title: `Memory ${n}`,
    recorded_at: '2020-06-15T12:00:00+02:00', recorded_at_precision: 'exact', size_bytes: 1, sha256: 'a'.repeat(64),
    ingested_at: '2026-12-13T10:00:00+01:00', uploaded_by: 'owner', groups: [],
    link_state: { state: 'active', changed_at: '2026-12-13T10:00:00+01:00' }, backed_up_at: null,
    poster: { width: 1200, height: 900 }, paths: { page: '/m/x', media: '/m/x/media', original: '/m/x/original' },
    ...over,
  };
}
export const year = (y: number, over: Partial<Memory> = {}) =>
  mem({ recorded_at: `${y}-01-01T00:00:00+01:00`, recorded_at_precision: 'year', ...over });
