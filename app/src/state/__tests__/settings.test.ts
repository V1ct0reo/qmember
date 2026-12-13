import { createSettingsStore, type KeyValueStore, type Pairing } from '../settings';

const A = 'http://dev.example.internal:8781';
const B = 'https://admin.example.invalid';
const TOKEN = 'qmd_TESTTOKENtesttokenTESTTOKENtesttokenTESTTOK';

function memoryStore(): KeyValueStore & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return {
    data,
    getItemAsync: async (key) => data.get(key) ?? null,
    setItemAsync: async (key, value) => {
      data.set(key, value);
    },
    deleteItemAsync: async (key) => {
      data.delete(key);
    },
  };
}

const pairing = (origin: string): Pairing => ({
  origin,
  token: TOKEN,
  deviceId: '01M9NAMB64H3M6P0R2S8T4V5W7',
  deviceName: 'Pixel 8',
  pairedAt: '2026-12-12T15:31:07+01:00',
});

describe('settings: the token belongs to one server (api.md §2.4)', () => {
  test('the token is handed out only for the origin that issued it', async () => {
    const settings = createSettingsStore(memoryStore());
    await settings.saveServer(A);
    await settings.savePairing(pairing(A));

    expect(await settings.tokenFor(A)).toBe(TOKEN);
    expect(await settings.tokenFor(B)).toBeNull();
    expect(await settings.tokenFor('http://dev.example.internal:8780')).toBeNull();
  });

  test('switching to another server forgets the pairing', async () => {
    const store = memoryStore();
    const settings = createSettingsStore(store);
    await settings.saveServer(A);
    await settings.savePairing(pairing(A));

    expect(await settings.saveServer(B)).toBe(true);
    expect(await settings.loadPairing()).toBeNull();
    expect(await settings.tokenFor(B)).toBeNull();
    expect([...store.data.values()].some((v) => v.includes(TOKEN))).toBe(false);
  });

  test('saving the same server again keeps the pairing', async () => {
    const settings = createSettingsStore(memoryStore());
    await settings.saveServer(A);
    await settings.savePairing(pairing(A));

    expect(await settings.saveServer(A)).toBe(false);
    expect(await settings.tokenFor(A)).toBe(TOKEN);
  });

  test('a pairing for a server other than the configured one is refused', async () => {
    const settings = createSettingsStore(memoryStore());
    await settings.saveServer(A);
    await expect(settings.savePairing(pairing(B))).rejects.toThrow();
  });

  test('unreadable stored data means "not paired"', async () => {
    const store = memoryStore();
    store.data.set('qmember.pairing', '{not json');
    const settings = createSettingsStore(store);
    expect(await settings.loadPairing()).toBeNull();
    expect(await settings.tokenFor(A)).toBeNull();
  });
});
