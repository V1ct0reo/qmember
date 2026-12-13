// What the app keeps on the phone: the server address and the pairing with that server.
// Both live in expo-secure-store (Android Keystore-backed, ADR 0021). The device token is
// stored together with the origin it was issued by, and is handed out only for that origin:
// changing the server address forgets the pairing, so a token is never sent to another host
// (api.md §2.4).

export interface KeyValueStore {
  getItemAsync(key: string): Promise<string | null>;
  setItemAsync(key: string, value: string): Promise<void>;
  deleteItemAsync(key: string): Promise<void>;
}

export interface Pairing {
  /** The server origin the token was issued by. */
  origin: string;
  token: string;
  deviceId: string;
  deviceName: string;
  pairedAt: string;
}

// expo-secure-store keys may contain only letters, digits, '.', '-' and '_'.
const SERVER_KEY = 'qmember.server';
const PAIRING_KEY = 'qmember.pairing';

function parsePairing(raw: string | null): Pairing | null {
  if (raw === null) return null;
  try {
    const value: unknown = JSON.parse(raw);
    if (
      typeof value === 'object' &&
      value !== null &&
      typeof (value as Pairing).origin === 'string' &&
      typeof (value as Pairing).token === 'string' &&
      typeof (value as Pairing).deviceId === 'string'
    ) {
      const p = value as Pairing;
      return {
        origin: p.origin,
        token: p.token,
        deviceId: p.deviceId,
        deviceName: typeof p.deviceName === 'string' ? p.deviceName : '',
        pairedAt: typeof p.pairedAt === 'string' ? p.pairedAt : '',
      };
    }
  } catch {
    // Unreadable: treat as not paired.
  }
  return null;
}

export interface SettingsStore {
  loadServer(): Promise<string | null>;
  /**
   * Saves the server origin. If the stored pairing belongs to a different origin, it is
   * deleted. Returns true when that happened.
   */
  saveServer(origin: string): Promise<boolean>;
  loadPairing(): Promise<Pairing | null>;
  /** Stores a pairing. Refuses one whose origin isn't the saved server. */
  savePairing(pairing: Pairing): Promise<void>;
  clearPairing(): Promise<void>;
  /** The device token, only if the stored pairing was issued by exactly `origin`. */
  tokenFor(origin: string): Promise<string | null>;
}

export function createSettingsStore(store: KeyValueStore): SettingsStore {
  return {
    async loadServer() {
      return store.getItemAsync(SERVER_KEY);
    },

    async saveServer(origin) {
      const pairing = parsePairing(await store.getItemAsync(PAIRING_KEY));
      let forgot = false;
      if (pairing !== null && pairing.origin !== origin) {
        await store.deleteItemAsync(PAIRING_KEY);
        forgot = true;
      }
      await store.setItemAsync(SERVER_KEY, origin);
      return forgot;
    },

    async loadPairing() {
      return parsePairing(await store.getItemAsync(PAIRING_KEY));
    },

    async savePairing(pairing) {
      const server = await store.getItemAsync(SERVER_KEY);
      if (server !== pairing.origin) {
        throw new Error('A pairing can only be stored for the configured server.');
      }
      await store.setItemAsync(PAIRING_KEY, JSON.stringify(pairing));
    },

    async clearPairing() {
      await store.deleteItemAsync(PAIRING_KEY);
    },

    async tokenFor(origin) {
      const pairing = parsePairing(await store.getItemAsync(PAIRING_KEY));
      return pairing !== null && pairing.origin === origin ? pairing.token : null;
    },
  };
}
