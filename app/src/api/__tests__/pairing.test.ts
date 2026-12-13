import { formatPairingCode, normalisePairingCode } from '..';

describe('normalisePairingCode (ADR 0015, api.md §3.2)', () => {
  test.each([
    ['ABCD-EFGH', 'ABCDEFGH'],
    ['abcd-efgh', 'ABCDEFGH'],
    [' abcd efgh ', 'ABCDEFGH'],
    ['ABCDEFGH', 'ABCDEFGH'],
    // Look-alikes: O -> 0, I and L -> 1.
    ['0OIL-1234', '00111234'],
    ['oil1-2345', '01112345'],
  ])('%j -> %j', (input, expected) => {
    expect(normalisePairingCode(input)).toBe(expected);
  });

  test.each([
    [''],
    ['ABCD-EFG'],
    ['ABCD-EFGHJ'],
    ['ABCD-EFGU'], // U is not a Crockford symbol
    ['ABCD_EFGH'],
    ['ABCD-EFG!'],
  ])('%j is not a pairing code', (input) => {
    expect(normalisePairingCode(input)).toBeNull();
  });

  test('format as shown on the admin page', () => {
    expect(formatPairingCode('ABCDEFGH')).toBe('ABCD-EFGH');
  });
});
