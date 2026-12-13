import {
  ApiError,
  DEFAULT_TIMEOUT_MS,
  FINALISE_TIMEOUT_MS,
  InvalidResponseError,
  NetworkError,
  NotPairedError,
  appActionFor,
  createApiClient,
  userAgentFor,
  type ApiClientOptions,
} from '..';
import { SERVER, TOKEN, health, memoryList, pairResponse, videoMemory } from './fixtures';

interface Call {
  url: string;
  init: RequestInit;
}

type Reply = { status: number; body?: unknown; text?: string; headers?: Record<string, string> };

/** A fetch double that records calls and answers from a queue. */
function fakeFetch(...replies: Reply[]) {
  const calls: Call[] = [];
  const impl = jest.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ url: String(input), init: init ?? {} });
    const reply = replies.shift();
    if (!reply) throw new Error('unexpected request');
    const text = reply.text ?? (reply.body === undefined ? '' : JSON.stringify(reply.body));
    return new Response(text === '' ? null : text, {
      status: reply.status,
      headers: { 'Content-Type': reply.text ? 'text/plain' : 'application/json', ...reply.headers },
    });
  });
  return { calls, impl: impl as unknown as typeof fetch };
}

function client(fetchImpl: typeof fetch, extra: Partial<ApiClientOptions> = {}) {
  return createApiClient({
    baseUrl: SERVER,
    getToken: async () => TOKEN,
    fetchImpl,
    userAgent: userAgentFor('0.1.0'),
    ...extra,
  });
}

function header(call: Call, name: string): string | undefined {
  const headers = call.init.headers as Record<string, string>;
  const key = Object.keys(headers).find((k) => k.toLowerCase() === name.toLowerCase());
  return key === undefined ? undefined : headers[key];
}

async function caught(promise: Promise<unknown>): Promise<unknown> {
  try {
    await promise;
  } catch (error) {
    return error;
  }
  throw new Error('expected a rejection');
}

describe('success', () => {
  test('health: GET /api/v1/health, parsed, no Authorization', async () => {
    const f = fakeFetch({ status: 200, body: health });
    const result = await client(f.impl).health();

    expect(result).toEqual(health);
    expect(f.calls).toHaveLength(1);
    expect(f.calls[0].url).toBe('http://dev.example.internal:8781/api/v1/health');
    expect(f.calls[0].init.method).toBe('GET');
    expect(header(f.calls[0], 'Authorization')).toBeUndefined();
    expect(header(f.calls[0], 'Accept')).toBe('application/json');
    expect(header(f.calls[0], 'User-Agent')).toBe('qmember-app/0.1.0 (android; api v1)');
  });

  test('health: unknown fields and unknown features are accepted (§2.6)', async () => {
    const f = fakeFetch({
      status: 200,
      body: { ...health, features: [...health.features, 'teleport'], brand_new_field: { x: 1 } },
    });
    const result = await client(f.impl).health();
    expect(result.features).toContain('teleport');
    expect(result.viewer_base_url).toBe('http://dev.example.internal:8780');
  });

  test('pair: POST JSON body with Content-Type, no Authorization, returns the token', async () => {
    const getToken = jest.fn(async () => TOKEN);
    const f = fakeFetch({ status: 201, body: pairResponse });
    const result = await client(f.impl, { getToken }).pair({ code: 'ABCD-EFGH', device_name: 'Pixel 8' });

    expect(result.token).toBe(TOKEN);
    expect(result.device.id).toBe('01M9NAMB64H3M6P0R2S8T4V5W7');
    expect(f.calls[0].url).toBe(`${SERVER}/api/v1/devices/pair`);
    expect(f.calls[0].init.method).toBe('POST');
    expect(header(f.calls[0], 'Content-Type')).toBe('application/json');
    expect(header(f.calls[0], 'Authorization')).toBeUndefined();
    expect(JSON.parse(f.calls[0].init.body as string)).toEqual({ code: 'ABCD-EFGH', device_name: 'Pixel 8' });
    expect(getToken).not.toHaveBeenCalled();
  });

  test('memories: the full list with ADR 0003 slugs, removed ones included', async () => {
    const f = fakeFetch({ status: 200, body: memoryList });
    const result = await client(f.impl).listMemories();

    expect(result.count).toBe(2);
    expect(result.memories.map((m) => m.slug)).toEqual(['20261212-7Q2M9XHP4RT0M', '19870600-4K8D2W5NB3XG4']);
    expect(result.memories[1].link_state.state).toBe('removed');
    expect(f.calls[0].url).toBe(`${SERVER}/api/v1/memories`);
    expect(f.calls[0].init.method).toBe('GET');
  });

  test('finalise: 201 is a new memory, 200 an existing one; both return the memory', async () => {
    const f = fakeFetch({ status: 201, body: { memory: videoMemory } }, { status: 200, body: { memory: videoMemory } });
    const c = client(f.impl);
    const body = { upload_id: '5f0c2a9e8d7b4c13a6e1f40b9d2c7e85', sha256: videoMemory.sha256, title: videoMemory.title };

    const first = await c.finalise(body);
    const retry = await c.finalise(body);

    expect(first).toEqual({ created: true, memory: videoMemory });
    expect(retry).toEqual({ created: false, memory: videoMemory });
    expect(f.calls[0].url).toBe(`${SERVER}/api/v1/memories`);
    expect(f.calls[0].init.method).toBe('POST');
    expect(JSON.parse(f.calls[0].init.body as string)).toEqual(body);
  });

  test('finalise timeout default is at least 10 minutes (§3.4)', () => {
    expect(FINALISE_TIMEOUT_MS).toBeGreaterThanOrEqual(10 * 60 * 1000);
  });

  test('a trailing slash on the base URL is ignored', async () => {
    const f = fakeFetch({ status: 200, body: health });
    await client(f.impl, { baseUrl: `${SERVER}/` }).health();
    expect(f.calls[0].url).toBe(`${SERVER}/api/v1/health`);
  });
});

describe('auth', () => {
  test('memories and finalise send Authorization: Bearer <token>', async () => {
    const f = fakeFetch({ status: 200, body: memoryList }, { status: 201, body: { memory: videoMemory } });
    const c = client(f.impl);
    await c.listMemories();
    await c.finalise({ upload_id: 'u1', sha256: videoMemory.sha256 });

    expect(header(f.calls[0], 'Authorization')).toBe(`Bearer ${TOKEN}`);
    expect(header(f.calls[1], 'Authorization')).toBe(`Bearer ${TOKEN}`);
  });

  test('without a token, authenticated calls fail locally and send nothing', async () => {
    const f = fakeFetch();
    const error = await caught(client(f.impl, { getToken: async () => null }).listMemories());

    expect(error).toBeInstanceOf(NotPairedError);
    expect(appActionFor(error)).toBe('repair');
    expect(f.calls).toHaveLength(0);
  });

  test('every request goes to the configured origin only, with no cookies and no redirects', async () => {
    const f = fakeFetch({ status: 200, body: health }, { status: 201, body: pairResponse }, { status: 200, body: memoryList });
    const c = client(f.impl);
    await c.health();
    await c.pair({ code: 'ABCDEFGH' });
    await c.listMemories();

    for (const call of f.calls) {
      expect(new URL(call.url).origin).toBe(SERVER);
      expect(call.init.credentials).toBe('omit');
      expect(call.init.redirect).toBe('error');
    }
  });

  test('401 unauthenticated: prompt re-pairing', async () => {
    const f = fakeFetch({
      status: 401,
      body: { error: { code: 'unauthenticated', message: 'Unknown or revoked device token.' } },
      headers: { 'WWW-Authenticate': 'Bearer' },
    });
    const error = await caught(client(f.impl).listMemories());

    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(401);
    expect((error as ApiError).code).toBe('unauthenticated');
    expect(appActionFor(error)).toBe('repair');
  });

  test('401 pairing_code_invalid: let the user retype', async () => {
    const f = fakeFetch({ status: 401, body: { error: { code: 'pairing_code_invalid', message: 'Invalid code.' } } });
    const error = await caught(client(f.impl).pair({ code: 'ABCDEFGH' }));

    expect((error as ApiError).code).toBe('pairing_code_invalid');
    expect(appActionFor(error)).toBe('retype_code');
  });
});

describe('error shape (§2.2, §2.3)', () => {
  test('code, message and details are exposed', async () => {
    const f = fakeFetch({
      status: 422,
      body: {
        error: {
          code: 'hash_mismatch',
          message: 'SHA-256 of the received bytes does not match the declared value.',
          details: {
            declared: '26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07',
            received: 'a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f',
          },
        },
      },
    });
    const error = (await caught(client(f.impl).finalise({ upload_id: 'u1', sha256: videoMemory.sha256 }))) as ApiError;

    expect(error).toBeInstanceOf(ApiError);
    expect(error.status).toBe(422);
    expect(error.code).toBe('hash_mismatch');
    expect(error.message).toBe('SHA-256 of the received bytes does not match the declared value.');
    expect(error.details).toEqual({
      declared: '26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07',
      received: 'a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f',
    });
    expect(appActionFor(error)).toBe('restart_upload');
  });

  test.each([
    [400, 'invalid_request', 'permanent'],
    [404, 'upload_not_found', 'restart_upload'],
    [409, 'upload_incomplete', 'resume_upload'],
    [413, 'too_large', 'permanent'],
    [422, 'unsupported_media', 'permanent'],
    [500, 'internal', 'retry'],
    [503, 'unavailable', 'retry_later'],
    [507, 'insufficient_storage', 'server_full'],
  ])('%i %s -> %s', async (status, code, action) => {
    const f = fakeFetch({ status, body: { error: { code, message: 'x' } } });
    const error = await caught(client(f.impl).finalise({ upload_id: 'u1', sha256: videoMemory.sha256 }));
    expect((error as ApiError).code).toBe(code);
    expect(appActionFor(error)).toBe(action);
  });

  test('429 carries Retry-After in seconds', async () => {
    const f = fakeFetch({
      status: 429,
      body: { error: { code: 'rate_limited', message: 'Too many requests.' } },
      headers: { 'Retry-After': '30' },
    });
    const error = (await caught(client(f.impl).pair({ code: 'ABCDEFGH' }))) as ApiError;

    expect(error.retryAfterSeconds).toBe(30);
    expect(appActionFor(error)).toBe('retry_later');
  });

  test('an unknown error code falls back on the HTTP status', async () => {
    const f = fakeFetch(
      { status: 503, body: { error: { code: 'brand_new_code', message: 'x' } } },
      { status: 418, body: { error: { code: 'another_new_code', message: 'x' } } },
    );
    const c = client(f.impl);
    const busy = (await caught(c.health())) as ApiError;
    const teapot = (await caught(c.health())) as ApiError;

    expect(busy.code).toBe('brand_new_code');
    expect(appActionFor(busy)).toBe('retry_later');
    expect(appActionFor(teapot)).toBe('permanent');
  });

  test('a non-JSON error body (tusd, a proxy) gives a code-less ApiError', async () => {
    const f = fakeFetch({ status: 502, text: 'Bad Gateway' }, { status: 404, text: 'not found' });
    const c = client(f.impl);
    const gateway = (await caught(c.health())) as ApiError;
    const missing = (await caught(c.health())) as ApiError;

    expect(gateway).toBeInstanceOf(ApiError);
    expect(gateway.status).toBe(502);
    expect(gateway.code).toBeNull();
    expect(gateway.details).toEqual({});
    expect(appActionFor(gateway)).toBe('retry');
    expect(appActionFor(missing)).toBe('permanent');
  });

  test('a 2xx body that is not JSON, or has the wrong shape, is an InvalidResponseError', async () => {
    const f = fakeFetch({ status: 200, text: '<html>captive portal</html>' }, { status: 200, body: { memories: 'nope' } });
    const c = client(f.impl);
    expect(await caught(c.health())).toBeInstanceOf(InvalidResponseError);
    expect(await caught(c.listMemories())).toBeInstanceOf(InvalidResponseError);
  });
});

describe('network', () => {
  test('an unreachable server is a NetworkError (a queued state), not an ApiError', async () => {
    const impl = jest.fn(async () => {
      throw new TypeError('Network request failed');
    }) as unknown as typeof fetch;
    const error = await caught(client(impl).health());

    expect(error).toBeInstanceOf(NetworkError);
    expect((error as NetworkError).reason).toBe('unreachable');
    expect(appActionFor(error)).toBe('retry');
  });

  test('a request that outlives its timeout is aborted and reported as a timeout', async () => {
    const impl = jest.fn(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        new Promise<Response>((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => reject(new Error('aborted')));
        }),
    ) as unknown as typeof fetch;
    const error = await caught(client(impl, { timeoutMs: 20 }).health());

    expect(error).toBeInstanceOf(NetworkError);
    expect((error as NetworkError).reason).toBe('timeout');
  });
});

describe('timeouts (§3.4: finalise waits at least 10 minutes)', () => {
  /** A fetch that answers after `delayMs`, or rejects as soon as its signal aborts. */
  function slowFetch(delayMs: number, reply: Reply) {
    return jest.fn(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        new Promise<Response>((resolve, reject) => {
          const timer = setTimeout(() => {
            resolve(new Response(JSON.stringify(reply.body), { status: reply.status }));
          }, delayMs);
          init?.signal?.addEventListener('abort', () => {
            clearTimeout(timer);
            reject(new Error('aborted'));
          });
        }),
    ) as unknown as typeof fetch;
  }

  const finaliseBody = { upload_id: 'u1', sha256: videoMemory.sha256 };

  afterEach(() => {
    jest.restoreAllMocks();
  });

  test('with the defaults, finalise arms a 10-minute timer and the other calls a 30 s one', async () => {
    expect(FINALISE_TIMEOUT_MS).toBeGreaterThanOrEqual(10 * 60 * 1000);
    expect(DEFAULT_TIMEOUT_MS).toBeLessThan(FINALISE_TIMEOUT_MS);
    const f = fakeFetch({ status: 200, body: health }, { status: 201, body: { memory: videoMemory } });
    // No timeoutMs or finaliseTimeoutMs: this is the client exactly as the app builds it.
    const c = createApiClient({ baseUrl: SERVER, getToken: async () => TOKEN, fetchImpl: f.impl });
    const timers = jest.spyOn(globalThis, 'setTimeout');

    await c.health();
    const healthDelays = timers.mock.calls.map((call) => call[1]);
    timers.mockClear();
    await c.finalise(finaliseBody);
    const finaliseDelays = timers.mock.calls.map((call) => call[1]);

    expect(healthDelays).toEqual([DEFAULT_TIMEOUT_MS]);
    expect(finaliseDelays).toEqual([FINALISE_TIMEOUT_MS]);
  });

  test('finalise outlives a delay that times out an ordinary call, and uses its own timeout', async () => {
    // Ordinary calls give up after 20 ms, finalise after 2 s; the server answers after 100 ms.
    const c = client(slowFetch(100, { status: 201, body: { memory: videoMemory } }), {
      timeoutMs: 20,
      finaliseTimeoutMs: 2_000,
    });
    await expect(c.finalise(finaliseBody)).resolves.toEqual({ created: true, memory: videoMemory });

    const slowHealth = client(slowFetch(100, { status: 200, body: health }), { timeoutMs: 20, finaliseTimeoutMs: 2_000 });
    const error = await caught(slowHealth.health());
    expect(error).toBeInstanceOf(NetworkError);
    expect((error as NetworkError).reason).toBe('timeout');

    // And the other way round: a short finalise timeout aborts finalise, not the default one.
    const short = client(slowFetch(100, { status: 201, body: { memory: videoMemory } }), {
      timeoutMs: 2_000,
      finaliseTimeoutMs: 20,
    });
    const finaliseError = await caught(short.finalise(finaliseBody));
    expect(finaliseError).toBeInstanceOf(NetworkError);
    expect((finaliseError as NetworkError).reason).toBe('timeout');
  });
});
