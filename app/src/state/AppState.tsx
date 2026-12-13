import Constants from 'expo-constants';
import * as SecureStore from 'expo-secure-store';
import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';

import QmemberUpload, { isUploadModuleAvailable } from '../../modules/qmember-upload';
import {
  createApiClient,
  userAgentFor,
  type Album,
  type ApiClient,
  type Health,
  type Member,
  type Memory,
  type PairResponse,
  type UrlPolicy,
} from '../api';
import { allowsCleartext, buildProfileOf } from './buildProfile';
import { createSettingsStore, type Pairing } from './settings';

export const BUILD_PROFILE = buildProfileOf(Constants.expoConfig?.extra, __DEV__);

/** Plain http:// only in debug and dev builds (api.md §1.2, ADR 0021). */
export const URL_POLICY: UrlPolicy = { allowCleartext: allowsCleartext(BUILD_PROFILE) };

export const APP_VERSION: string = Constants.expoConfig?.version ?? '0.0.0';

/** The URL scheme of invite links: `qmember-dev` in the dev profile, `qmember` otherwise. */
export const APP_SCHEME: string = schemeOf(Constants.expoConfig?.scheme);

function schemeOf(value: string | string[] | undefined): string {
  const first = Array.isArray(value) ? value[0] : value;
  return first ?? 'qmember';
}

const settings = createSettingsStore(SecureStore);

/** The pairing without its token: the token never goes into React state or the UI. */
export type PairingInfo = Omit<Pairing, 'token'>;

function withoutToken(pairing: Pairing | null): PairingInfo | null {
  if (pairing === null) return null;
  const { token: _token, ...info } = pairing;
  return info;
}

export function makeClient(origin: string): ApiClient {
  return createApiClient({
    baseUrl: origin,
    getToken: () => settings.tokenFor(origin),
    userAgent: userAgentFor(APP_VERSION),
  });
}

interface AppStateValue {
  loading: boolean;
  serverOrigin: string | null;
  /** Set only when the pairing belongs to `serverOrigin`. */
  pairing: PairingInfo | null;
  health: Health | null;
  viewerBaseUrl: string | null;
  /** The local mirror of GET /api/v1/memories, replaced as a whole on every refresh. */
  memories: Memory[];
  /** Who this phone belongs to (feature `members`); null before pairing or on older servers. */
  member: Member | null;
  /** Albums this member can see (feature `albums`), replaced on every refresh. */
  albums: Album[];
  /** The archive's active members (feature `members`), for names and sharing. */
  members: Member[];
  client: ApiClient | null;
  setServer(origin: string, health: Health): Promise<{ forgotPairing: boolean }>;
  /**
   * Stores a pairing for `origin` (default: the configured server). The Join flow passes the
   * origin it has just configured, before React state has caught up.
   */
  completePairing(response: PairResponse, deviceName: string, origin?: string): Promise<void>;
  forgetPairing(): Promise<void>;
  /** Puts an album the server just returned into the local list (new or changed). */
  applyAlbum(album: Album): void;
  /** Health and the full memory list. Throws the client's errors. */
  refresh(): Promise<void>;
}

const AppStateContext = createContext<AppStateValue | null>(null);

export function AppStateProvider({ children }: { children: ReactNode }) {
  const [loading, setLoading] = useState(true);
  const [serverOrigin, setServerOrigin] = useState<string | null>(null);
  const [pairing, setPairing] = useState<PairingInfo | null>(null);
  const [health, setHealth] = useState<Health | null>(null);
  const [viewerBaseUrl, setViewerBaseUrl] = useState<string | null>(null);
  const [memories, setMemories] = useState<Memory[]>([]);
  const [member, setMember] = useState<Member | null>(null);
  const [albums, setAlbums] = useState<Album[]>([]);
  const [members, setMembers] = useState<Member[]>([]);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const origin = await settings.loadServer();
        const stored = await settings.loadPairing();
        if (cancelled) return;
        setServerOrigin(origin);
        setPairing(stored !== null && stored.origin === origin ? withoutToken(stored) : null);
      } catch {
        // Secure storage could not be read (a Keystore error, say): start as "not configured"
        // instead of leaving an unhandled rejection. Setting the server again writes fresh
        // values.
        if (cancelled) return;
        setServerOrigin(null);
        setPairing(null);
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  const client = useMemo(() => (serverOrigin ? makeClient(serverOrigin) : null), [serverOrigin]);

  // The native upload module keeps its own copy of the server and token, so it can upload and
  // finalise while JS isn't running (ADR 0021). It follows the pairing: forgetting the pairing
  // or changing the server pauses its queue ("not paired") until the next pairing.
  useEffect(() => {
    if (loading || !isUploadModuleAvailable) return;
    let cancelled = false;
    (async () => {
      try {
        const token = serverOrigin !== null && pairing !== null ? await settings.tokenFor(serverOrigin) : null;
        if (cancelled) return;
        await QmemberUpload.configure(
          serverOrigin !== null && token !== null
            ? { serverOrigin, deviceToken: token, userAgent: userAgentFor(APP_VERSION) }
            : null,
        );
      } catch {
        // The module's own storage failed: uploads stay paused; the queue view says so.
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [loading, serverOrigin, pairing]);

  const setServer = useCallback(async (origin: string, newHealth: Health) => {
    const forgotPairing = await settings.saveServer(origin);
    const stored = await settings.loadPairing();
    setServerOrigin(origin);
    setPairing(stored !== null && stored.origin === origin ? withoutToken(stored) : null);
    setHealth(newHealth);
    setViewerBaseUrl(newHealth.viewer_base_url);
    if (forgotPairing) {
      setMemories([]);
      setAlbums([]);
      setMembers([]);
      setMember(null);
    }
    return { forgotPairing };
  }, []);

  const completePairing = useCallback(
    async (response: PairResponse, deviceName: string, origin?: string) => {
      const target = origin ?? serverOrigin;
      if (target === null) throw new Error('No server configured.');
      const record: Pairing = {
        origin: target,
        token: response.token,
        deviceId: response.device.id,
        deviceName: response.device.name || deviceName,
        pairedAt: response.device.paired_at,
      };
      await settings.savePairing(record);
      setPairing(withoutToken(record));
      setViewerBaseUrl(response.viewer_base_url);
      setMember(response.member ?? null);
      setMemories([]);
      setAlbums([]);
      setMembers([]);
    },
    [serverOrigin],
  );

  const forgetPairing = useCallback(async () => {
    await settings.clearPairing();
    setPairing(null);
    setMemories([]);
    setAlbums([]);
    setMembers([]);
    setMember(null);
  }, []);

  const applyAlbum = useCallback((album: Album) => {
    setAlbums((current) => {
      const i = current.findIndex((a) => a.id === album.id);
      if (i < 0) return [...current, album];
      const next = current.slice();
      next[i] = album;
      return next;
    });
  }, []);

  const refresh = useCallback(async () => {
    if (client === null) return;
    const newHealth = await client.health();
    setHealth(newHealth);
    setViewerBaseUrl(newHealth.viewer_base_url);
    if (pairing !== null) {
      const list = await client.listMemories();
      // Full-list sync (ADR 0013, kept by ADR 0021): replace the mirror, keyed by id.
      setMemories(list.memories);
      // Feature presence, never versions (api.md §2.5).
      if (newHealth.features.includes('members')) {
        const [me, list] = await Promise.all([client.me(), client.listMembers()]);
        setMember(me.member);
        setMembers(list);
      }
      if (newHealth.features.includes('albums')) setAlbums((await client.listAlbums()).groups);
    }
  }, [client, pairing]);

  const value = useMemo<AppStateValue>(
    () => ({
      loading,
      serverOrigin,
      pairing,
      health,
      viewerBaseUrl,
      memories,
      member,
      albums,
      members,
      client,
      setServer,
      completePairing,
      forgetPairing,
      applyAlbum,
      refresh,
    }),
    [
      loading,
      serverOrigin,
      pairing,
      health,
      viewerBaseUrl,
      memories,
      member,
      albums,
      members,
      client,
      setServer,
      completePairing,
      forgetPairing,
      applyAlbum,
      refresh,
    ],
  );

  return <AppStateContext.Provider value={value}>{children}</AppStateContext.Provider>;
}

export function useAppState(): AppStateValue {
  const value = useContext(AppStateContext);
  if (value === null) throw new Error('useAppState must be used inside AppStateProvider');
  return value;
}
