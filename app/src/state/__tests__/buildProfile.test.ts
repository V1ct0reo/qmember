import { allowsCleartext, buildProfileOf } from '../buildProfile';

describe('buildProfileOf', () => {
  it('is debug whenever the JS runs in development mode', () => {
    expect(buildProfileOf(undefined, true)).toBe('debug');
    expect(buildProfileOf({ buildProfile: 'production' }, true)).toBe('debug');
  });

  it('is dev only for the exact marker written by app.config.ts', () => {
    expect(buildProfileOf({ buildProfile: 'dev' }, false)).toBe('dev');
  });

  it.each([
    ['no extra', undefined],
    ['null', null],
    ['no marker', {}],
    ['production marker', { buildProfile: 'production' }],
    ['other case', { buildProfile: 'DEV' }],
    ['non-string', { buildProfile: true }],
    ['a string extra', 'dev'],
  ])('falls back to production for %s', (_name, extra) => {
    expect(buildProfileOf(extra, false)).toBe('production');
  });
});

describe('allowsCleartext', () => {
  it('allows plain http in debug and dev builds only', () => {
    expect(allowsCleartext('debug')).toBe(true);
    expect(allowsCleartext('dev')).toBe(true);
    expect(allowsCleartext('production')).toBe(false);
  });
});
