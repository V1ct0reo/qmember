// Processing (api.md §3.17): what is sent, and what is accepted as an answer.

import { ApiError, InvalidResponseError, createApiClient, userAgentFor } from '..';
import { SERVER, TOKEN } from './fixtures';

function setup(status: number, body?: unknown) {
  const calls: { url: string; init: RequestInit }[] = [];
  const impl = jest.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ url: String(input), init: init ?? {} });
    return new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
  });
  return { calls, api: createApiClient({ baseUrl: SERVER, getToken: async () => TOKEN, fetchImpl: impl as unknown as typeof fetch, userAgent: userAgentFor('0.5.0') }) };
}

const task = (on: boolean, model: string) => ({ on, model, compare: [] });
const status = {
  reachable: true, gpu: null, may_change: true, my_faces: false, pictures: 1, face_pictures: 0, waiting_drafts: 0,
  settings: { embed: task(true, 'a'), faces: task(false, 'f'), describe: task(false, 'd'), language: 'en' },
  models: [{ id: 'a', task: 'embed', name: 'A' }],
};

describe('processing (§3.17)', () => {
  test('status and settings', async () => {
    const { api, calls } = setup(200, status);
    expect((await api.aiStatus()).settings.embed.model).toBe('a');
    await api.saveAiSettings(status.settings);
    await api.setMyFaces(true);
    expect(calls.map((c) => [c.init.method, c.url])).toEqual([['GET', `${SERVER}/api/v1/ai`], ['PUT', `${SERVER}/api/v1/ai/settings`], ['PUT', `${SERVER}/api/v1/ai/me`]]);
    expect(JSON.parse(String(calls[2].init.body))).toEqual({ faces: true });
    expect((calls[0].init.headers as Record<string, string>).Authorization).toBe(`Bearer ${TOKEN}`);
    await expect(setup(200, { ...status, settings: {} }).api.aiStatus()).rejects.toBeInstanceOf(InvalidResponseError);
  });

  test('a search keeps every sign of the words, and leaves out what isn’t set', async () => {
    const { api, calls } = setup(200, { model: 'a', searched: 1, encode_ms: 1, search_ms: 1, results: [{ memory_id: 'm', score: 0.2 }] });
    expect((await api.aiSearch({ q: 'Käse & Wein = 100%?' }, { model: 'a' })).results).toHaveLength(1);
    await api.aiSearch({ like: 'm' }, { limit: 5 });
    expect(calls.map((c) => c.url)).toEqual([`${SERVER}/api/v1/ai/search?q=K%C3%A4se%20%26%20Wein%20%3D%20100%25%3F&model=a`, `${SERVER}/api/v1/ai/search?like=m&limit=5`]);
  });

  test('people: distances as asked, and only faces with a place', async () => {
    const people = (box: unknown) => ({ model: 'f', max_distance: 0.5, min_faces: 3, faces: 1, pictures: 1, unsure: 0, conflicts: 0, groups: [{ person: null, faces: [{ id: 'x', memory_id: 'm', box, score: 1 }] }] });
    const { api, calls } = setup(200, people([0, 0, 0.1, 0.1]));
    await api.aiPeople();
    await api.aiPeople({ model: 'f', maxDistance: 0.45, minFaces: 2 });
    expect(calls.map((c) => c.url)).toEqual([`${SERVER}/api/v1/ai/people`, `${SERVER}/api/v1/ai/people?model=f&max_distance=0.45&min_faces=2`]);
    await expect(setup(200, people([0, 0, 0.1])).api.aiPeople()).rejects.toBeInstanceOf(InvalidResponseError);
  });

  test('drafts, and taking a name back', async () => {
    const draft = { id: 'd1', model: 'q', state: 'waiting' };
    const { api, calls } = setup(202, { drafts: [draft] });
    expect(await api.askDrafts('m/1', { models: ['q'], language: 'de' })).toEqual([draft]);
    expect(calls[0].url).toBe(`${SERVER}/api/v1/memories/m%2F1/drafts`);
    const gone = setup(204);
    await gone.api.unnamePerson('p1');
    expect([gone.calls[0].init.method, gone.calls[0].url]).toEqual(['DELETE', `${SERVER}/api/v1/ai/people/p1`]);
  });

  test('a service that is off is an error with a code', async () => {
    const error = await setup(503, { error: { code: 'processing_unavailable', message: 'x' } }).api.aiSearch({ q: 'x' }).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).code).toBe('processing_unavailable');
  });
});
