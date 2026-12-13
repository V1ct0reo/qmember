import { displayTitle, formatDuration, formatRecordedDate, isActive, isPlayable, playbackKind } from '..';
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
    const image = { ...videoMemory, kind: 'image' };
    expect(playbackKind(image)).toBeNull();
    expect(isPlayable(image)).toBe(false);
  });
});

describe('formatRecordedDate (sidecar-schema §1.1)', () => {
  const at = (recorded_at: string | null, recorded_at_precision: string) =>
    formatRecordedDate({ recorded_at, recorded_at_precision });

  test('the calendar date is read in the recorded offset, not the phone time zone', () => {
    expect(at('2026-12-12T23:30:00-08:00', 'day')).toBe('2026-12-12');
  });

  test.each([
    ['2026-12-12T15:04:12+01:00', 'exact', '2026-12-12 15:04'],
    ['2026-12-12T00:00:00+01:00', 'day', '2026-12-12'],
    ['1987-06-01T00:00:00+02:00', 'month', 'June 1987'],
    ['1987-01-01T00:00:00+01:00', 'year', '1987'],
    ['1987-01-01T00:00:00+01:00', 'decade', '1980s'],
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
