import type { Album, Member, Memory } from '../../api';
import { videoMemory } from '../../api/__tests__/fixtures';
import {
  addableMemories,
  albumMemories,
  canAddToAlbum,
  canEditAlbum,
  cleanAlbumTitle,
  nameOf,
  shareCandidates,
  sharingText,
  toggleShare,
  uploadersText,
} from '../albums';

const owner: Member = { handle: 'owner', display_name: 'Steffi', role: 'owner' };
const anna: Member = { handle: 'anna', display_name: 'Anna', role: 'member' };
const ben: Member = { handle: 'ben', display_name: 'Ben', role: 'member' };
const members = [owner, anna, ben];

function memory(id: string, uploadedBy: string, extra: Partial<Memory> = {}): Memory {
  return { ...videoMemory, id, uploaded_by: uploadedBy, ...extra };
}

const album: Album = {
  id: '01M9QBZ3K4D7N8P2R5S6T9V0WX',
  slug: '20261213-2VB5DNH6AWH0D',
  title: 'Christmas 2026',
  owner: 'anna',
  shared_with: ['ben'],
  created_at: '2026-12-13T18:02:41+01:00',
  memory_ids: ['m2', 'm1'],
  link_state: { state: 'active', changed_at: '2026-12-13T18:02:41+01:00' },
};

describe('who may do what (api.md §3.10)', () => {
  test('the album owner and the archive owner edit; a member it is shared with does not', () => {
    expect(canEditAlbum(album, anna)).toBe(true);
    expect(canEditAlbum(album, owner)).toBe(true);
    expect(canEditAlbum(album, ben)).toBe(false);
    expect(canEditAlbum(album, null)).toBe(false);
  });

  test('a member adds only what they uploaded; the archive owner adds anything', () => {
    const annas = memory('a', 'anna');
    const bensDuplicate = memory('b', 'anna', { also_uploaded_by: ['ben'] });
    expect(canAddToAlbum(annas, anna)).toBe(true);
    expect(canAddToAlbum(annas, ben)).toBe(false);
    expect(canAddToAlbum(bensDuplicate, ben)).toBe(true);
    expect(canAddToAlbum(annas, owner)).toBe(true);
    expect(canAddToAlbum(annas, null)).toBe(false);
  });

  test('addable: not in the album yet, active, and allowed', () => {
    const list = [
      memory('m1', 'ben'),
      memory('m3', 'ben'),
      memory('m4', 'anna'),
      memory('m5', 'ben', { link_state: { state: 'removed', changed_at: '2026-12-13T18:02:41+01:00' } }),
    ];
    expect(addableMemories(album, list, ben).map((m) => m.id)).toEqual(['m3']);
    expect(addableMemories(album, list, owner).map((m) => m.id)).toEqual(['m3', 'm4']);
  });
});

test('albumMemories keeps the album order and skips unknown IDs', () => {
  const list = [memory('m1', 'anna'), memory('m2', 'anna')];
  expect(albumMemories({ ...album, memory_ids: ['m2', 'gone', 'm1'] }, list).map((m) => m.id)).toEqual(['m2', 'm1']);
});

describe('names', () => {
  test('display names, "you", and the bare handle as a fallback', () => {
    expect(nameOf('ben', members, anna)).toBe('Ben');
    expect(nameOf('anna', members, anna)).toBe('you');
    expect(nameOf('carla', members, anna)).toBe('carla');
  });

  test('uploadersText lists the first uploader, then the others', () => {
    expect(uploadersText(memory('a', 'owner'), members, anna)).toBe('Steffi');
    expect(uploadersText(memory('a', 'owner', { also_uploaded_by: ['anna'] }), members, anna)).toBe('Steffi and you');
  });

  test('shareCandidates leaves out the album owner and the archive owner', () => {
    expect(shareCandidates(album, members).map((m) => m.handle)).toEqual(['ben']);
  });

  test('sharingText', () => {
    expect(sharingText({ ...album, shared_with: [] }, members, anna)).toBe('Not shared');
    expect(sharingText(album, members, anna)).toBe('Shared with Ben');
    expect(sharingText({ ...album, shared_with: ['ben', 'carla', 'owner'] }, members, anna)).toBe(
      'Shared with Ben, carla and Steffi',
    );
  });
});

test('toggleShare adds, removes, sorts and drops duplicates', () => {
  expect(toggleShare(['ben'], 'anna', true)).toEqual(['anna', 'ben']);
  expect(toggleShare(['anna', 'ben'], 'anna', false)).toEqual(['ben']);
  expect(toggleShare(['ben'], 'ben', true)).toEqual(['ben']);
});

test('cleanAlbumTitle trims and checks the length', () => {
  expect(cleanAlbumTitle('  Summer  ')).toBe('Summer');
  expect(cleanAlbumTitle('   ')).toBeNull();
  expect(cleanAlbumTitle('x'.repeat(200))).toHaveLength(200);
  expect(cleanAlbumTitle('x'.repeat(201))).toBeNull();
});
