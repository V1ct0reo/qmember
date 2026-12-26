import type { PickedFile } from '../../../modules/qmember-upload';
import type { Album } from '../../api';
import { mem } from '../../model/__tests__/memories';
import { parseTargets, targetsOf } from '../targets';
import { countText, fileNameOf, firstTitle, isReencoded, keptText, lossText, shareItem, shareProblem } from '../words';

const file = (mimeType: string | null): PickedFile => ({ uri: 'file:///x', displayName: null, sizeBytes: 1, mimeType, suggestedRecordedAt: null });
const album = (id: string, over: Partial<Album> = {}): Album => ({
  id, slug: 's', title: `Album ${id}`, owner: 'owner', shared_with: [], created_at: '2026-12-13T10:00:00+01:00', memory_ids: [],
  link_state: { state: 'active', changed_at: '2026-12-13T10:00:00+01:00' }, ...over,
});

describe('where a share can go', () => {
  test('active albums, newest first, and what the server can do', () => {
    const t = targetsOf(['albums', 'album_ids'], [album('01A'), album('01C', { shelf: true }), album('01B', { link_state: { state: 'removed', changed_at: '' } })]);
    expect(t).toEqual({ albums: true, albumIds: true, list: [{ id: '01C', title: 'Album 01C', shelf: true }, { id: '01A', title: 'Album 01A', shelf: false }] });
    expect(parseTargets(JSON.stringify(t))).toEqual(t);
  });
  test('an older server gets no album made on the phone', () => {
    expect(targetsOf(['albums'], []).albumIds).toBe(false);
  });
  test('nothing kept, or nothing readable', () => {
    for (const raw of [null, '', '{', 'null', '[]', '{"albums":true}']) expect(parseTargets(raw)).toBeNull();
    expect(parseTargets('{"albums":true,"list":[{"id":1},null,{"id":"a","title":"b"}]}')?.list).toEqual([{ id: 'a', title: 'b', shelf: false }]);
  });
});

describe('words', () => {
  test('counting', () => {
    expect(countText(['image/jpeg'])).toBe('1 photo');
    expect(countText(['video/mp4', 'image/jpeg', 'image/heic'])).toBe('2 photos and 1 video');
    expect(countText(['image/png', 'audio/mp4', 'application/pdf', null])).toBe('1 photo, 1 sound and 2 documents');
  });
  test('shared words bring a title, files do not', () => {
    expect(firstTitle({ text: 'https://example.invalid/a', subject: 'A recipe' })).toBe('A recipe');
    expect(firstTitle({ text: 'First line\nsecond', subject: null })).toBe('First line');
    expect(firstTitle({ text: 'x'.repeat(100), subject: null })).toHaveLength(80);
    expect(firstTitle({ text: null, subject: 'IMG_1.jpg' })).toBe('');
  });
  test('what got lost', () => {
    const files = [file('image/jpeg')];
    expect(lossText({ files, unreadable: 0, tooMany: 0, noSpace: false })).toBeNull();
    expect(lossText({ files, unreadable: 2, tooMany: 0, noSpace: false })).toContain('2 of them');
    expect(lossText({ files, unreadable: 2, tooMany: 50, noSpace: false })).toMatch(/2 of them.*50 more are not/);
    expect(lossText({ files, unreadable: 0, tooMany: 0, noSpace: true })).toContain('free space');
    expect(lossText({ files: [], unreadable: 1, tooMany: 0, noSpace: false })).toContain('did not let');
    expect(lossText({ files: [], unreadable: 0, tooMany: 0, noSpace: false })).toContain('nothing');
  });
  test('where it goes', () => {
    expect(keptText([file('image/jpeg')], null)).toBe('1 photo goes to your memories');
    expect(keptText([file('image/jpeg'), file('image/jpeg')], 'Lake')).toBe('2 photos go into “Lake”');
  });
});

describe('sharing out', () => {
  test('the file keeps its own name', () => {
    expect(fileNameOf(mem({ original_filename: 'IMG_1.HEIC' }))).toBe('IMG_1.HEIC');
  });
  test('without one, date and title make it', () => {
    expect(fileNameOf(mem({ title: 'The lake' }))).toBe('2020-06-15 The lake.jpg');
    expect(fileNameOf(mem({ title: '', recorded_at: null, recorded_at_precision: 'unknown', content_type: 'text/plain; charset=utf-8' }))).toBe('Qmember.txt');
    expect(fileNameOf(mem({ title: 'x', content_type: 'application/x-new' }))).toBe('2020-06-15 x');
  });
  test('the item carries what the bytes are checked against', () => {
    const m = mem({ size_bytes: 7, original_filename: 'a.jpg' });
    expect(shareItem(m, 'http://10.0.0.1/m/x/original')).toEqual({ url: 'http://10.0.0.1/m/x/original', name: 'a.jpg', mimeType: 'image/jpeg', sizeBytes: 7, sha256: m.sha256 });
  });
  test('only photos and videos are re-encoded by messengers', () => {
    expect(['image', 'video', 'audio', 'document'].map((kind) => isReencoded(mem({ kind })))).toEqual([true, true, false, false]);
  });
  test('every problem has words', () => {
    expect(shareProblem({ code: 'ERR_NO_SPACE' })).toContain('free space');
    expect(shareProblem(new Error('x'))).toContain('try again');
  });
});
