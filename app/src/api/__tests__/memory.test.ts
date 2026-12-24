import { displayTitle, formatDuration, formatRecordedDate, isActive, isPlayable, kindLabel, playbackKind } from '..';
import { removedAudioMemory, videoMemory } from './fixtures';

describe('playability and extensible enums (api.md §2.6, §3.6)', () => {
  test('an active video is playable', () => {
    expect(isPlayable(videoMemory)).toBe(true);
    expect(playbackKind(videoMemory)).toBe('video');
  });

  test('a removed memory is not playable', () => {
    expect(isActive(removedAudioMemory)).toBe(false);
    expect(isPlayable(removedAudioMemory)).toBe(false);
  });

  test('an unknown link state is treated like removed (fail closed)', () => {
    const gated = { ...videoMemory, link_state: { state: 'gated', changed_at: '2027-01-01T00:00:00+01:00' } };
    expect(isActive(gated)).toBe(false);
    expect(isPlayable(gated)).toBe(false);
  });

  test('an unknown kind is "unsupported type", never played', () => {
    const hologram = { ...videoMemory, kind: 'hologram' };
    expect(playbackKind(hologram)).toBeNull();
    expect(kindLabel(hologram)).toBeNull();
    expect(isPlayable(hologram)).toBe(false);
  });

  // ADR 0024 §4: what is shown in place mirrors the server's inline rows.
  test.each([
    ['image', 'image/jpeg', 'image', 'photo'],
    ['image', 'image/avif', 'image', 'photo'],
    ['image', 'image/heic', 'download', 'photo'],
    ['image', 'text/html', 'download', 'photo'],
    ['document', 'application/pdf', 'document', 'document'],
    ['document', 'text/plain; charset=utf-8', 'document', 'document'],
    ['document', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', 'download', 'document'],
    ['audio', 'audio/mp4', 'audio', 'audio'],
  ])('%s %s is shown as %s', (kind, content_type, expected, label) => {
    const memory = { ...videoMemory, kind, content_type };
    expect(playbackKind(memory)).toBe(expected);
    expect(kindLabel(memory)).toBe(label);
    expect(isPlayable(memory)).toBe(true);
  });
});

describe('formatRecordedDate (sidecar-schema §1.1)', () => {
  const at = (recorded_at: string | null, recorded_at_precision: string) =>
    formatRecordedDate({ recorded_at, recorded_at_precision });

  test('the calendar date is read in the recorded offset, not the phone time zone', () => {
    expect(at('2026-12-12T23:30:00-08:00', 'day')).toBe('12 December 2026');
  });

  test.each([
    ['2026-12-12T15:04:12+01:00', 'exact', '12 December 2026'],
    ['2026-12-02T00:00:00+01:00', 'day', '2 December 2026'],
    ['1987-06-01T00:00:00+02:00', 'month', 'June 1987'],
    ['1987-01-01T00:00:00+01:00', 'year', '1987'],
    ['1987-01-01T00:00:00+01:00', 'decade', 'The 1980s'],
    // A precision a newer server may add is shown at year precision.
    ['1987-06-01T00:00:00+02:00', 'season', '1987'],
  ])('%s at %s -> %s', (recordedAt, precision, expected) => {
    expect(at(recordedAt, precision)).toBe(expected);
  });

  test('unknown precision has no date (slug date 00000000)', () => {
    expect(at(null, 'unknown')).toBe('Date unknown');
  });

  test('date_label wins', () => {
    expect(
      formatRecordedDate({ recorded_at: '1987-12-01T00:00:00+01:00', recorded_at_precision: 'month', date_label: 'Christmas 1987' }),
    ).toBe('Christmas 1987');
  });
});

describe('titles and durations', () => {
  test('an untitled memory shows its date', () => {
    expect(displayTitle({ ...removedAudioMemory, title: '' })).toBe('June 1987');
    expect(displayTitle(videoMemory)).toBe('Grandpa tells the 1963 winter story');
  });

  test.each([
    [1187.4, '19:47'],
    [59.6, '1:00'],
    [3723, '1:02:03'],
    [undefined, ''],
  ])('%p seconds -> %j', (seconds, expected) => {
    expect(formatDuration(seconds)).toBe(expected);
  });
});
