// Search by meaning: the server's model puts the pictures that fit the words first (ADR 0027).

import { useEffect, useRef, useState } from 'react';
import { ActivityIndicator, ScrollView, useWindowDimensions, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { ApiError, type AiHits, type Memory } from '../api';
import { describeError } from '../errorText';
import { fitting } from '../model/ai';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { C } from '../theme';
import { Button, ErrorText, LinkText, Muted } from '../ui';
import { Hits } from './parts';

export function ByMeaning({ text, onOpen, onSettings, onPeople }: { text: string; onOpen: (m: Memory) => void; onSettings: () => void; onPeople: () => void }) {
  const { client } = useAppState();
  const archive = useArchive();
  const insets = useSafeAreaInsets();
  const { width } = useWindowDimensions();
  const [hits, setHits] = useState<AiHits | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [all, setAll] = useState(false);
  const run = useRef(0);
  const q = text.trim();

  useEffect(() => {
    const mine = ++run.current;
    if (client === null || q === '') { setHits(null); setBusy(false); return; }
    setBusy(true);
    // Not for every letter: the model reads whole phrases.
    const t = setTimeout(() => {
      client.aiSearch({ q }, { limit: 120 }).then(
        (h) => { if (run.current === mine) { setHits(h); setError(null); setAll(false); } },
        (e: unknown) => { if (run.current === mine) { setHits(null); setError(e); } },
      ).finally(() => { if (run.current === mine) setBusy(false); });
    }, 450);
    return () => clearTimeout(t);
  }, [client, q]);

  const off = error instanceof ApiError && error.code === 'task_off';
  const there = hits?.results.filter((r) => archive.byId.has(r.memory_id)).length ?? 0;
  const first = hits === null ? 0 : fitting(hits);
  return (
    <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={{ padding: 12, gap: 12, paddingBottom: 24 + insets.bottom }}>
      {q === '' && (
        <>
          <Muted>Say what can be seen, in your own words: “children in the snow”, “Kuchen mit Kerzen”. The closest pictures come first.</Muted>
          <View style={{ flexDirection: 'row', gap: 10 }}>
            <Button small kind="secondary" icon="people" title="People" onPress={onPeople} />
            <Button small kind="secondary" icon="look" title="Models" onPress={onSettings} />
          </View>
        </>
      )}
      {busy && <ActivityIndicator color={C.plum} />}
      {off ? <><Muted>Search by meaning is switched off.</Muted><Button kind="secondary" title="What the server recognises" onPress={onSettings} /></> : error !== null && <ErrorText>{describeError(error)}</ErrorText>}
      {hits !== null && hits.searched === 0 && <Muted>The server hasn’t looked at any of your pictures yet.</Muted>}
      {hits !== null && <Hits hits={hits} columns={3} width={width - 24} top={all ? 120 : first} onOpen={onOpen} />}
      {hits !== null && !all && there > first && <LinkText center title="Show others, which fit less" onPress={() => setAll(true)} />}
    </ScrollView>
  );
}
