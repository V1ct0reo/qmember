import Constants from 'expo-constants';
import * as SecureStore from 'expo-secure-store';
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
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
  type Print,
  type Sheet,
  type UrlPolicy,
} from '../api';
import { EMPTY_SHEET } from '../model/sheet';
import { targetsOf } from '../share/targets';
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
  /** The same for a memory whose back was written on. */
  applyMemory(memory: Memory): void;
  /** Earlier prints, newest first (feature `labels`). */
  prints: Print[];
  applyPrint(print: Print): void;
  /** This member's sheet of labels, the same on all of their phones (feature `labels`). */
  sheet: Sheet;
  /** Changes it here at once and on the server shortly after. */
  changeSheet(change: (current: Sheet) => Sheet): void;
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
  const [prints, setPrints] = useState<Print[]>([]);
  const [sheet, setSheet] = useState<Sheet>(EMPTY_SHEET);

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

  // The sheet changes here first; the server gets the latest state after a short pause. While a
  // change is on its way, a refresh doesn't put the older one back.
  const sheetRef = useRef(sheet);
  const unsaved = useRef<ReturnType<typeof setTimeout> | null>(null);
  const clientRef = useRef(client);
  clientRef.current = client;

  // Everything that belongs to one server and one person.
  const clearLabels = useCallback(() => {
    if (isUploadModuleAvailable) void QmemberUpload.saveShareTargets(null).catch(() => undefined);
    if (unsaved.current) clearTimeout(unsaved.current);
    unsaved.current = null;
    sheetRef.current = EMPTY_SHEET;
    setSheet(EMPTY_SHEET);
    setPrints([]);
  }, []);

  const saveSheet = useCallback((delay: number) => {
    if (unsaved.current) clearTimeout(unsaved.current);
    unsaved.current = setTimeout(() => {
      const sent = sheetRef.current;
      clientRef.current?.putSheet(sent).then(
        () => {
          if (sheetRef.current === sent) unsaved.current = null;
        },
        // Not reachable right now: try again; the sheet stays as it is on this phone.
        () => {
          if (sheetRef.current === sent) saveSheet(15_000);
        },
      );
    }, delay);
  }, []);

  const changeSheet = useCallback(
    (change: (current: Sheet) => Sheet) => {
      const next = change(sheetRef.current);
      if (next === sheetRef.current) return;
      sheetRef.current = next;
      setSheet(next);
      saveSheet(500);
    },
    [saveSheet],
  );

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
      clearLabels();
    }
    return { forgotPairing };
  }, [clearLabels]);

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
      clearLabels();
    },
    [serverOrigin, clearLabels],
  );

  const forgetPairing = useCallback(async () => {
    await settings.clearPairing();
    setPairing(null);
    setMemories([]);
    setAlbums([]);
    setMembers([]);
    setMember(null);
    clearLabels();
  }, [clearLabels]);

  const applyAlbum = useCallback((album: Album) => {
    setAlbums((current) => {
      const i = current.findIndex((a) => a.id === album.id);
      if (i < 0) return [...current, album];
      const next = current.slice();
      next[i] = album;
      return next;
    });
  }, []);

  const applyMemory = useCallback((memory: Memory) => {
    setMemories((current) => (current.some((m) => m.id === memory.id) ? current.map((m) => (m.id === memory.id ? memory : m)) : [...current, memory]));
  }, []);

  const applyPrint = useCallback((print: Print) => {
    setPrints((current) => (current.some((p) => p.id === print.id) ? current.map((p) => (p.id === print.id ? print : p)) : [print, ...current]));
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
      const groups = newHealth.features.includes('albums') ? (await client.listAlbums()).groups : [];
      setAlbums(groups);
      // For sharing into an album while the server is out of reach.
      if (isUploadModuleAvailable) await QmemberUpload.saveShareTargets(JSON.stringify(targetsOf(newHealth.features, groups))).catch(() => undefined);
      if (newHealth.features.includes('labels')) {
        const [earlier, saved] = await Promise.all([client.listPrints(), client.getSheet()]);
        setPrints(earlier);
        if (unsaved.current === null) {
          sheetRef.current = saved;
          setSheet(saved);
        }
      }
    }
  }, [client, pairing]);

  // Thumbnails are made shortly after an upload (api.md §3.13): look again a few times for the
  // pictures of what has just come in.
  const looked = useRef(new Map<string, number>());
  useEffect(() => {
    if (!health?.features.includes('posters')) return;
    const waiting = memories.filter(
      (m) => m.poster === null && (m.kind === 'image' || m.kind === 'video') &&
        Date.now() - Date.parse(m.ingested_at) < 10 * 60_000 && (looked.current.get(m.id) ?? 0) < 5,
    );
    if (waiting.length === 0) return;
    const timer = setTimeout(() => {
      for (const m of waiting) looked.current.set(m.id, (looked.current.get(m.id) ?? 0) + 1);
      refresh().catch(() => undefined);
    }, 3000);
    return () => clearTimeout(timer);
  }, [memories, health, refresh]);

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
      applyMemory,
      prints,
      applyPrint,
      sheet,
      changeSheet,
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
      applyMemory,
      prints,
      applyPrint,
      sheet,
      changeSheet,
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
