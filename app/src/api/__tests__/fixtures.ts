// Response bodies copied from the examples in docs/architecture/api.md (§3.1, §3.2, §3.5).
// Slugs are ADR 0003 test vectors, hosts are under example.internal (a private suffix, so plain HTTP is allowed).

import type { Health, Memory, MemoryList, PairResponse } from '../types';

export const SERVER = 'http://dev.example.internal:8781';
export const VIEWER = 'http://dev.example.internal:8780';
// A syntactically valid token (qmd_ + 43 base64url characters) made up for tests.
export const TOKEN = 'qmd_TESTTOKENtesttokenTESTTOKENtesttokenTESTTOK';

export const health: Health = {
  status: 'ok',
  api_version: 'v1',
  server_version: '0.1.0-dev',
  features: ['pairing', 'uploads', 'memories'],
  viewer_base_url: VIEWER,
  uploads: {
    accepting: true,
    max_upload_bytes: 17179869184,
    available_bytes: 41875931136,
  },
};

export const pairResponse: PairResponse = {
  token: TOKEN,
  device: {
    id: '01M9NAMB64H3M6P0R2S8T4V5W7',
    name: 'Pixel 8',
    paired_at: '2026-12-12T15:31:07+01:00',
  },
  viewer_base_url: VIEWER,
};

export const videoMemory: Memory = {
  id: '01M9NB4PXRV8N2QK4R7T1W9XAB',
  slug: '20261212-7Q2M9XHP4RT0M',
  kind: 'video',
  content_type: 'video/mp4',
  title: 'Grandpa tells the 1963 winter story',
  note: 'Recorded in the garden after Sunday lunch.',
  recorded_at: '2026-12-12T15:04:12+01:00',
  recorded_at_precision: 'exact',
  duration_seconds: 1187.4,
  size_bytes: 6913442816,
  sha256: '26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07',
  original_filename: 'VID_20261212_150412.mp4',
  ingested_at: '2026-12-12T15:40:03+01:00',
  uploaded_by: 'owner',
  groups: [],
  link_state: { state: 'active', changed_at: '2026-12-12T15:40:03+01:00' },
  backed_up_at: null,
  paths: {
    page: '/m/20261212-7Q2M9XHP4RT0M',
    media: '/m/20261212-7Q2M9XHP4RT0M/media',
    original: '/m/20261212-7Q2M9XHP4RT0M/original',
  },
};

export const removedAudioMemory: Memory = {
  id: '01M9QATDR5B4C6D8E2F1G3H5J7',
  slug: '19870600-4K8D2W5NB3XG4',
  kind: 'audio',
  content_type: 'audio/mp4',
  title: 'Cassette 1987, side A',
  recorded_at: '1987-06-01T00:00:00+02:00',
  recorded_at_precision: 'month',
  duration_seconds: 1794.2,
  size_bytes: 28710512,
  sha256: 'a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f',
  original_filename: 'Kassette 1987 Seite A.m4a',
  ingested_at: '2026-12-13T10:12:55+01:00',
  uploaded_by: 'owner',
  groups: [],
  link_state: {
    state: 'removed',
    changed_at: '2026-12-13T11:00:00+01:00',
    notice_text: 'This memory was removed by the family.',
  },
  backed_up_at: null,
  paths: {
    page: '/m/19870600-4K8D2W5NB3XG4',
    media: '/m/19870600-4K8D2W5NB3XG4/media',
    original: '/m/19870600-4K8D2W5NB3XG4/original',
  },
};

export const memoryList: MemoryList = {
  count: 2,
  memories: [videoMemory, removedAudioMemory],
};
