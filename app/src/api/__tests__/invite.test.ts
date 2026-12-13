import { isInviteToken, parseInviteLink } from '..';

const TOKEN = 'qmi_' + 'A'.repeat(20) + 'b_-' + '9'.repeat(20);
const DEV = { allowCleartext: true };
const PROD = { allowCleartext: false };

describe('isInviteToken', () => {
  test('qmi_ and 43 base64url characters', () => {
    expect(TOKEN).toHaveLength(47);
    expect(isInviteToken(TOKEN)).toBe(true);
  });
  test.each([
    ['too short', TOKEN.slice(0, -1)],
    ['too long', TOKEN + 'A'],
    ['device token prefix', 'qmd_' + TOKEN.slice(4)],
    ['not base64url', TOKEN.slice(0, -1) + '+'],
    ['empty', ''],
  ])('rejects %s', (_label, value) => {
    expect(isInviteToken(value)).toBe(false);
  });
});

describe('parseInviteLink: app links', () => {
  const server = encodeURIComponent('http://qmember.lan:8781');

  test('the landing page button: <scheme>://join?server=&invite=', () => {
    expect(parseInviteLink(`qmember-dev://join?server=${server}&invite=${TOKEN}`, 'qmember-dev', DEV)).toEqual({
      serverOrigin: 'http://qmember.lan:8781',
      token: TOKEN,
    });
  });

  test('the triple-slash form some browsers hand over', () => {
    expect(parseInviteLink(`qmember-dev:///join?server=${server}&invite=${TOKEN}`, 'qmember-dev', DEV)).not.toBeNull();
  });

  test('another scheme is not ours', () => {
    expect(parseInviteLink(`qmember://join?server=${server}&invite=${TOKEN}`, 'qmember-dev', DEV)).toBeNull();
  });

  test.each([
    ['another action', `qmember-dev://play?server=${server}&invite=${TOKEN}`],
    ['no server', `qmember-dev://join?invite=${TOKEN}`],
    ['no invite', `qmember-dev://join?server=${server}`],
    ['a bad token', `qmember-dev://join?server=${server}&invite=qmi_short`],
    ['a server with a path', `qmember-dev://join?server=${encodeURIComponent('http://qmember.lan:8781/x')}&invite=${TOKEN}`],
  ])('rejects %s', (_label, link) => {
    expect(parseInviteLink(link, 'qmember-dev', DEV)).toBeNull();
  });

  test('plain HTTP to a public name is refused (ADR 0023 §7)', () => {
    const pub = encodeURIComponent('http://example.com:8781');
    expect(parseInviteLink(`qmember-dev://join?server=${pub}&invite=${TOKEN}`, 'qmember-dev', DEV)).toBeNull();
  });

  test('HTTPS to a public name is fine', () => {
    const pub = encodeURIComponent('https://family.example.com');
    expect(parseInviteLink(`qmember://join?server=${pub}&invite=${TOKEN}`, 'qmember', PROD)?.serverOrigin).toBe(
      'https://family.example.com',
    );
  });

  test('production builds refuse plain HTTP even to private hosts', () => {
    expect(parseInviteLink(`qmember://join?server=${server}&invite=${TOKEN}`, 'qmember', PROD)).toBeNull();
  });
});

describe('parseInviteLink: the landing page address, pasted', () => {
  test('http://<host>/invite/<token>', () => {
    expect(parseInviteLink(`  http://100.64.12.34:8781/invite/${TOKEN}  `, 'qmember-dev', DEV)).toEqual({
      serverOrigin: 'http://100.64.12.34:8781',
      token: TOKEN,
    });
  });

  test('a trailing slash is fine', () => {
    expect(parseInviteLink(`http://nas.netbird.cloud:8781/invite/${TOKEN}/`, 'qmember-dev', DEV)).not.toBeNull();
  });

  test.each([
    ['another path', `http://qmember.lan:8781/m/${TOKEN}`],
    ['a query', `http://qmember.lan:8781/invite/${TOKEN}?x=1`],
    ['a fragment', `http://qmember.lan:8781/invite/${TOKEN}#x`],
    ['a public host over http', `http://example.com/invite/${TOKEN}`],
    ['not a URL', 'qmi_ just some text'],
  ])('rejects %s', (_label, link) => {
    expect(parseInviteLink(link, 'qmember-dev', DEV)).toBeNull();
  });
});
