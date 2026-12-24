// The M1b client calls: pairing with an invite, /me, /members and the album routes
// (api.md §3.2, §3.8, §3.10).

import { ApiError, InvalidResponseError, appActionFor, createApiClient, userAgentFor, type Album } from '..';
import { SERVER, TOKEN, pairResponse } from './fixtures';

type Reply = { status: number; body?: unknown };

function fakeFetch(...replies: Reply[]) {
  const calls: { url: string; init: RequestInit }[] = [];
  const impl = jest.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ url: String(input), init: init ?? {} });
    const reply = replies.shift();
    if (!reply) throw new Error('unexpected request');
    return new Response(reply.body === undefined ? null : JSON.stringify(reply.body), {
      status: reply.status,
      headers: { 'Content-Type': 'application/json' },
    });
  });
  return { calls, impl: impl as unknown as typeof fetch };
}

function client(fetchImpl: typeof fetch) {
  return createApiClient({ baseUrl: SERVER, getToken: async () => TOKEN, fetchImpl, userAgent: userAgentFor('0.1.0') });
}

function body(call: { init: RequestInit }): unknown {
  return JSON.parse(String(call.init.body));
}

function auth(call: { init: RequestInit }): string | undefined {
  return (call.init.headers as Record<string, string>).Authorization;
}

const INVITE = 'qmi_' + 'Z'.repeat(43);
const anna = { handle: 'anna', display_name: 'Anna', role: 'member' };

const album: Album = {
  id: '01M9QBZ3K4D7N8P2R5S6T9V0WX',
  slug: '20261213-2VB5DNH6AWH0D',
  title: 'Christmas 2026',
  description: "The whole family at Grandma's.",
  owner: 'anna',
  shared_with: ['ben'],
  created_at: '2026-12-13T18:02:41+01:00',
  memory_ids: ['01M9NB4PXRV8N2QK4R7T1W9XAB'],
  link_state: { state: 'active', changed_at: '2026-12-13T18:02:41+01:00' },
};

async function caught(promise: Promise<unknown>): Promise<unknown> {
  try {
    await promise;
  } catch (error) {
    return error;
  }
  throw new Error('expected a rejection');
}

describe('pairing with an invite (§3.2)', () => {
  test('sends the invite and no code, without auth; reads the member', async () => {
    const f = fakeFetch({ status: 201, body: { ...pairResponse, member: anna } });
    const result = await client(f.impl).pair({ invite: INVITE, device_name: 'Pixel' });
    expect(body(f.calls[0])).toEqual({ invite: INVITE, device_name: 'Pixel' });
    expect(auth(f.calls[0])).toBeUndefined();
    expect(result.member).toEqual(anna);
  });

  test('a response without member (an M1 server) is still fine', async () => {
    const f = fakeFetch({ status: 201, body: pairResponse });
    expect((await client(f.impl).pair({ code: 'ABCD-EFGH' })).member).toBeUndefined();
  });

  test('a malformed member is an invalid response', async () => {
    const f = fakeFetch({ status: 201, body: { ...pairResponse, member: { handle: 7 } } });
    expect(await caught(client(f.impl).pair({ invite: INVITE }))).toBeInstanceOf(InvalidResponseError);
  });

  test('401 invite_invalid is final: no re-pairing prompt, no retry', async () => {
    const f = fakeFetch({ status: 401, body: { error: { code: 'invite_invalid', message: 'invite invalid' } } });
    const error = await caught(client(f.impl).pair({ invite: INVITE }));
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).code).toBe('invite_invalid');
    expect(appActionFor(error)).toBe('permanent');
  });
});

describe('members (§3.8)', () => {
  test('me: GET /api/v1/me with the token', async () => {
    const device = { id: 'd', name: 'Pixel', paired_at: '2026-12-13T18:02:41+01:00' };
    const f = fakeFetch({ status: 200, body: { member: anna, device } });
    expect(await client(f.impl).me()).toEqual({ member: anna, device });
    expect(f.calls[0].url).toBe(`${SERVER}/api/v1/me`);
    expect(auth(f.calls[0])).toBe(`Bearer ${TOKEN}`);
  });

  test('listMembers returns the array', async () => {
    const f = fakeFetch({ status: 200, body: { members: [anna] } });
    expect(await client(f.impl).listMembers()).toEqual([anna]);
  });

  test('a member list of the wrong shape is invalid', async () => {
    const f = fakeFetch({ status: 200, body: { members: [{ handle: 'x' }] } });
    expect(await caught(client(f.impl).listMembers())).toBeInstanceOf(InvalidResponseError);
  });
});

describe('albums (§3.10)', () => {
  test('list: GET /api/v1/groups', async () => {
    const f = fakeFetch({ status: 200, body: { count: 1, groups: [album], future_field: true } });
    const list = await client(f.impl).listAlbums();
    expect(list).toEqual({ count: 1, groups: [album] });
    expect(f.calls[0].url).toBe(`${SERVER}/api/v1/groups`);
    expect(f.calls[0].init.method).toBe('GET');
  });

  test('create: POST with title, description only when given', async () => {
    const f = fakeFetch({ status: 201, body: { group: album } }, { status: 201, body: { group: album } });
    await client(f.impl).createAlbum({ title: 'Christmas 2026' });
    await client(f.impl).createAlbum({ title: 'Christmas 2026', description: 'At Grandma’s' });
    expect(body(f.calls[0])).toEqual({ title: 'Christmas 2026' });
    expect(body(f.calls[1])).toEqual({ title: 'Christmas 2026', description: 'At Grandma’s' });
    expect(f.calls[0].init.method).toBe('POST');
  });

  test('update: PATCH /groups/{id} with the patch', async () => {
    const f = fakeFetch({ status: 200, body: { group: { ...album, shared_with: [] } } });
    const updated = await client(f.impl).updateAlbum(album.id, { shared_with: [] });
    expect(updated.shared_with).toEqual([]);
    expect(f.calls[0].url).toBe(`${SERVER}/api/v1/groups/${album.id}`);
    expect(f.calls[0].init.method).toBe('PATCH');
    expect(body(f.calls[0])).toEqual({ shared_with: [] });
  });

  test('add and remove: PUT and DELETE /groups/{id}/memories/{memory_id}', async () => {
    const f = fakeFetch({ status: 200, body: { group: album } }, { status: 200, body: { group: album } });
    await client(f.impl).addToAlbum(album.id, 'm1');
    await client(f.impl).removeFromAlbum(album.id, 'm1');
    expect(f.calls.map((c) => [c.init.method, c.url])).toEqual([
      ['PUT', `${SERVER}/api/v1/groups/${album.id}/memories/m1`],
      ['DELETE', `${SERVER}/api/v1/groups/${album.id}/memories/m1`],
    ]);
  });

  test('IDs are encoded, so an odd value cannot change the route', async () => {
    const f = fakeFetch({ status: 200, body: { group: album } });
    await client(f.impl).getAlbum('../me');
    expect(f.calls[0].url).toBe(`${SERVER}/api/v1/groups/..%2Fme`);
  });

  test('403 forbidden is an ApiError the app shows, not a re-pairing', async () => {
    const f = fakeFetch({ status: 403, body: { error: { code: 'forbidden', message: 'forbidden' } } });
    const error = await caught(client(f.impl).updateAlbum(album.id, { title: 'x' }));
    expect((error as ApiError).code).toBe('forbidden');
    expect(appActionFor(error)).toBe('permanent');
  });

  test('an answer without group is invalid', async () => {
    const f = fakeFetch({ status: 200, body: { album } });
    expect(await caught(client(f.impl).getAlbum(album.id))).toBeInstanceOf(InvalidResponseError);
  });
});
