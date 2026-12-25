// What was just added: how far it is, and what one might want to say about it. The phone can
// be put away; the native queue goes on by itself (ADR 0021).

import { useEffect, useMemo, useRef, useState } from 'react';
import { Image, StyleSheet, Text, useWindowDimensions, View } from 'react-native';

import QmemberUpload, { type UploadStatus } from '../../modules/qmember-upload';
import { Icon } from '../components/Icon';
import { describeError } from '../errorText';
import { PeopleTagsSheet } from '../memory/PeopleTags';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { formatBytes, statusText } from '../uploads/uploads';
import { useUploads } from '../uploads/useUploads';
import { Button, ErrorText, Field, Muted, Screen, TopBar, useToast } from '../ui';

export function OnTheWayScreen({ navigation, route }: ScreenProps<'OnTheWay'>) {
  const app = useAppState();
  const archive = useArchive();
  const toast = useToast();
  const window = useWindowDimensions();
  const side = Math.floor((window.width - 32 - 3 * 4) / 4);
  const cell = { width: side, height: side };
  const { refresh } = app;
  const { uploads, reload } = useUploads(() => void refresh().catch(() => undefined));
  const { uploadIds, albumId } = route.params;
  const mine = useMemo(() => uploadIds.flatMap((id) => uploads.find((u) => u.id === id) ?? []), [uploadIds, uploads]);
  const total = uploadIds.length;
  const inn = mine.filter((u) => u.state === 'uploaded');
  const failed = mine.filter((u) => u.state === 'failed');
  const done = mine.length > 0 && inn.length + failed.length === mine.length;
  const wifi = mine.filter((u) => u.state === 'waiting' && u.waitingReason === 'unmetered_network');
  const left = wifi.reduce((n, u) => n + Math.max(0, u.bytesTotal - u.bytesSent), 0);
  const album = albumId ? archive.albumById.get(albumId) : undefined;
  const one = total === 1 ? mine[0] : undefined;

  /* The words for a single one: kept with the upload, or written on the memory if it is in already. */
  const [title, setTitle] = useState('');
  const said = useRef('');
  const latest = useRef<UploadStatus | undefined>(one);
  latest.current = one;
  const saveTitle = async () => {
    const u = latest.current;
    const words = title.trim();
    if (!u || words === said.current) return;
    said.current = words;
    try {
      const now = await QmemberUpload.setUploadText(u.id, words || null, u.note);
      if (now?.memoryId && app.client) app.applyMemory(await app.client.updateMemory(now.memoryId, { title: words }));
    } catch {
      said.current = ''; // tried again on leaving, or written on the back later
    }
  };
  // It was sent while the words were being typed: write them on the memory.
  const memoryId = one?.memoryId ?? null;
  const client = app.client;
  const applyMemory = app.applyMemory;
  useEffect(() => {
    if (memoryId === null || client === null || said.current === '') return;
    client.updateMemory(memoryId, { title: said.current }).then(applyMemory, () => undefined);
  }, [memoryId, client, applyMemory]);

  /* Who is in all of them. */
  const [who, setWho] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function name(v: { people: string[]; tags: string[] }) {
    if (client === null) return;
    setBusy(true);
    setError(null);
    try {
      const ids = inn.flatMap((u) => u.memoryId ?? []);
      for (const id of ids) {
        // Somebody may have uploaded the same picture before: their names stay.
        const m = archive.byId.get(id);
        const join = (a: string[] | undefined, b: string[]) => [...new Set([...(a ?? []), ...b])];
        applyMemory(await client.updateMemory(id, { people: join(m?.people, v.people), tags: join(m?.tags, v.tags) }));
      }
      setWho(false);
      toast(`Written on ${ids.length === 1 ? 'it' : `all ${ids.length}`}`);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }

  const home = () => (album ? navigation.popTo('Album', { albumId: album.id }) : navigation.popTo('Home', { tab: 'library' }));
  const see = () => { void saveTitle(); if (one?.memoryId && archive.byId.has(one.memoryId)) navigation.replace('Memory', { memoryId: one.memoryId }); else home(); };
  const part = mine.length === 0 ? 0 : mine.reduce((n, u) => n + (u.state === 'uploaded' ? 1 : u.bytesTotal > 0 ? (u.bytesSent / u.bytesTotal) * 0.95 : 0), 0) / total;

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar onBack={() => { void saveTitle(); home(); }} />
      <Screen>
        <View style={{ alignItems: 'center', gap: 6 }}>
          {done && failed.length === 0 && <View style={styles.ok}><Icon name="check" size={34} color="#fff" /></View>}
          <Text style={[serif(32), { textAlign: 'center' }]} accessibilityLiveRegion="polite">
            {done ? (failed.length > 0 ? `${inn.length} of ${total} are in` : total === 1 ? 'It is in' : `All ${total} are in`) : total === 1 ? 'Kept on this phone' : `${inn.length} of ${total}`}
          </Text>
          <Muted center>{done ? (album ? `In “${album.title}” for everyone in it, and among your own memories.` : 'Now among your family’s memories.') : total === 1 ? 'It is being copied home.' : album ? `are in “${album.title}”` : 'are among your family’s memories'}</Muted>
        </View>
        {!done && <View style={styles.bar}><View style={{ height: 8, borderRadius: 4, width: `${Math.round(part * 100)}%`, backgroundColor: C.plum }} /></View>}
        {total > 1 && (
          <View style={styles.grid}>
            {mine.slice(0, 40).map((u) => {
              const isIn = u.state === 'uploaded';
              return (
                <View key={u.id} accessible accessibilityLabel={`${u.filename ?? 'File'}: ${statusText(u)}`} style={[styles.cell, cell]}>
                  <Image source={{ uri: u.fileUri }} style={[StyleSheet.absoluteFill, { opacity: isIn ? 1 : 0.4 }]} resizeMode="cover" resizeMethod="resize" />
                  {/* A view of its own: a border that comes and goes takes the tile's background with it. */}
                  {(u.state === 'uploading' || u.state === 'failed') && <View style={[StyleSheet.absoluteFill, { borderRadius: 9, borderWidth: 2.5, borderColor: u.state === 'failed' ? C.alert : C.coral }]} />}
                  {isIn && <View style={styles.tick}><Icon name="check" size={14} color={C.onPlum} /></View>}
                </View>
              );
            })}
            {mine.length > 40 && <View style={[styles.cell, cell, { alignItems: 'center', justifyContent: 'center' }]}><Text style={sans(16, '700')}>+{mine.length - 40}</Text></View>}
          </View>
        )}
        {one && <Field label="What is it?" value={title} onChangeText={setTitle} onEndEditing={() => void saveTitle()} maxLength={200} placeholder="A few words, or later" />}
        {failed.length > 0 && <ErrorText>{total === 1 ? statusText(failed[0]) : `${failed.length} could not be added. ${statusText(failed[0])}.`}</ErrorText>}
        {!done && (
          <View style={styles.note}>
            <Icon name="cloud" size={22} color={C.ink2} />
            <View style={{ flex: 1, gap: 4 }}>
              <Muted>{one && one.state !== 'uploading' ? `${statusText(one)}. ` : ''}You can put the phone away. It goes on by itself, and picks up again if the connection drops.</Muted>
              {wifi.length > 0 && (
                <Button small kind="line" title={`Don’t wait for Wi-Fi${left > 0 ? ` (${formatBytes(left)})` : ''}`} onPress={() => void Promise.all(wifi.map((u) => QmemberUpload.allowMeteredUpload(u.id))).then(reload, reload)} />
              )}
            </View>
          </View>
        )}
        <Button title={total === 1 && one?.memoryId ? 'See it' : album ? 'See the album' : 'See all memories'} onPress={see} />
        {done && inn.length > 0 && archive.has('memory_edit') && <Button kind="secondary" icon="people" title={total === 1 ? 'Say who is in it' : 'Say who is in them'} onPress={() => { setError(null); setWho(true); }} />}
        {failed.length > 0 && <Button kind="secondary" title="Look at what is on its way" onPress={() => navigation.navigate('Uploads')} />}
        <Muted center>The date comes from the file. You can change it on the back.</Muted>
      </Screen>
      {who && <PeopleTagsSheet start={{ people: [], tags: [] }} busy={busy} error={error} onClose={() => setWho(false)} onDone={(v) => void name(v)} />}
    </View>
  );
}

const styles = StyleSheet.create({
  ok: { width: 68, height: 68, borderRadius: 24, backgroundColor: C.ok, alignItems: 'center', justifyContent: 'center', marginBottom: 6 },
  bar: { height: 8, borderRadius: 4, backgroundColor: C.soft, overflow: 'hidden' },
  grid: { flexDirection: 'row', flexWrap: 'wrap', gap: 4 },
  cell: { borderRadius: 9, overflow: 'hidden', backgroundColor: NEUTRAL.patch },
  tick: { position: 'absolute', right: 5, top: 5, width: 22, height: 22, borderRadius: 8, backgroundColor: C.plum, alignItems: 'center', justifyContent: 'center' },
  note: { flexDirection: 'row', gap: 12, padding: 14, borderRadius: 16, backgroundColor: NEUTRAL.patch },
});
