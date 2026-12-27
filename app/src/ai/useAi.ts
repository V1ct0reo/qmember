// What the server says about processing, and drafts that somebody waits for. Both are asked for
// only while a screen that shows them is open.

import { useIsFocused } from '@react-navigation/native';
import { useCallback, useEffect, useRef, useState } from 'react';

import type { AiSettings, AiStatus, Draft, DraftRequest, Memory } from '../api';
import { describeError } from '../errorText';
import { isPending, progress } from '../model/ai';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';

export function useAiStatus() {
  const { client } = useAppState();
  const offered = useArchive().has('ai');
  const focused = useIsFocused();
  const [status, setStatus] = useState<AiStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    if (client === null || !offered) return;
    try {
      setStatus(await client.aiStatus());
      setError(null);
    } catch (e) {
      setError(describeError(e));
    }
  }, [client, offered]);
  useEffect(() => { if (focused) void load(); }, [focused, load]);

  // While it works, the numbers move; while the service is away, it may come back.
  const p = status === null ? null : progress(status);
  const moving = status !== null && (!status.reachable || (p !== null && p.done < p.total));
  useEffect(() => {
    if (!focused || !moving) return;
    const t = setInterval(() => void load(), 3000);
    return () => clearInterval(t);
  }, [focused, moving, load]);

  const change = useCallback(async (call: () => Promise<AiStatus>) => {
    setBusy(true);
    try {
      setStatus(await call());
      setError(null);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }, []);
  const save = useCallback((settings: AiSettings) => (client === null ? Promise.resolve() : change(() => client.saveAiSettings(settings))), [client, change]);
  const setMyFaces = useCallback((on: boolean) => (client === null ? Promise.resolve() : change(() => client.setMyFaces(on))), [client, change]);

  return { status, error, busy, save, setMyFaces, reload: load };
}

/** A memory's drafted titles, asked for again until none is pending. */
export function useDrafts(memoryId: string | null) {
  const { client, applyMemory } = useAppState();
  const [drafts, setDrafts] = useState<Draft[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const current = useRef(memoryId);
  current.current = memoryId;

  const load = useCallback(async (get: () => Promise<Draft[]>) => {
    try {
      const list = await get();
      if (current.current === memoryId) setDrafts(list);
      setError(null);
    } catch (e) {
      setError(describeError(e));
    }
  }, [memoryId]);
  useEffect(() => {
    setDrafts([]);
    setError(null);
    if (client !== null && memoryId !== null) void load(() => client.listDrafts(memoryId));
  }, [client, memoryId, load]);

  const pending = drafts.some(isPending);
  useEffect(() => {
    if (!pending || client === null || memoryId === null) return;
    const t = setInterval(() => void load(() => client.listDrafts(memoryId)), 1500);
    return () => clearInterval(t);
  }, [pending, client, memoryId, load]);

  const ask = useCallback(async (request: DraftRequest) => {
    if (client === null || memoryId === null) return;
    setAsking(true);
    await load(() => client.askDrafts(memoryId, request));
    setAsking(false);
  }, [client, memoryId, load]);

  const decide = useCallback(async (draft: Draft, verdict: { state: 'accepted' | 'dismissed'; title?: string }): Promise<Memory | null> => {
    if (client === null || memoryId === null) return null;
    try {
      const memory = await client.decideDraft(memoryId, draft.id, verdict);
      applyMemory(memory);
      await load(() => client.listDrafts(memoryId));
      return memory;
    } catch (e) {
      setError(describeError(e));
      return null;
    }
  }, [client, memoryId, applyMemory, load]);

  return { drafts, pending, asking, error, ask, decide };
}
