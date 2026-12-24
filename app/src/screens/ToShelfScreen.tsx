// A shared album becomes a real one on the shelf (ADR 0025): a name, and which codes go in.
// What can't be glued in, recordings, films and documents, is ticked already.

import { useMemo, useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, useWindowDimensions, View } from 'react-native';

import { cleanAlbumTitle, MAX_ALBUM_TITLE } from '../albums/albums';
import { displayTitle, type Memory, type SheetItem } from '../api';
import { Icon } from '../components/Icon';
import { Thumb } from '../components/Media';
import { describeError } from '../errorText';
import { useLabelActions } from '../labels/LabelActions';
import { memoryTarget } from '../model/sheet';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { albumMemoriesOf, useArchive } from '../state/useArchive';
import { C, NEUTRAL } from '../theme';
import { Button, Caption, Dock, ErrorText, Field, Muted, Segments, TopBar } from '../ui';

export function ToShelfScreen({ route, navigation }: ScreenProps<'ToShelf'>) {
  const app = useAppState();
  const archive = useArchive();
  const { addToSheet } = useLabelActions();
  const window = useWindowDimensions();
  const album = archive.albumById.get(route.params.albumId);
  const all = useMemo(() => (album ? albumMemoriesOf(album, archive.library) : []), [album, archive.library]);
  const without = all.filter((m) => m.kind !== 'image');
  const photos = all.filter((m) => m.kind === 'image');
  const [name, setName] = useState(album?.title ?? '');
  const [each, setEach] = useState(without.length > 0);
  const [chosen, setChosen] = useState<ReadonlySet<string>>(() => new Set(without.filter((m) => !archive.hasCode(m.id)).map((m) => m.id)));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const clean = cleanAlbumTitle(name);
  if (!album) return <View style={{ flex: 1 }}><TopBar onBack={() => navigation.goBack()} /><ErrorText>This album is no longer available to you.</ErrorText></View>;
  const n = each ? chosen.size : 1;
  const others = all.filter((m) => !archive.mayAdd(m)).length;

  async function make() {
    if (!album || clean === null || app.client === null) return;
    setBusy(true);
    setError(null);
    try {
      let shelf = await app.client.createAlbum({ title: clean, shelf: true, source_id: album.id });
      app.applyAlbum(shelf);
      // What is in it, not only what gets a code: that is what one looks up later.
      for (const m of all) if (archive.mayAdd(m)) shelf = await app.client.addToAlbum(shelf.id, m.id);
      app.applyAlbum(shelf);
      void app.refresh().catch(() => undefined);
      const items: SheetItem[] = each ? all.filter((m) => chosen.has(m.id)).map((m) => ({ target: memoryTarget(m.id), shelf_id: shelf.id })) : [{ target: { scope: 'group', id: album.id }, shelf_id: shelf.id }];
      navigation.replace('Album', { albumId: shelf.id });
      if (items.length > 0) addToSheet(items);
    } catch (e) {
      setError(describeError(e));
      setBusy(false);
    }
  }
  const cell = (window.width - 32 - 3 * 6) / 4;
  const grid = (list: Memory[]) => (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 6 }}>
      {list.map((m) => {
        const on = chosen.has(m.id);
        return (
          <Pressable key={m.id} accessibilityRole="checkbox" accessibilityState={{ checked: on }} accessibilityLabel={displayTitle(m)}
            onPress={() => setChosen((c) => { const next = new Set(c); if (!next.delete(m.id)) next.add(m.id); return next; })}>
            <Thumb memory={m} uri={archive.url(m, 'thumb')} size={cell} radius={10} />
            <View style={[styles.tick, on && { backgroundColor: C.plum, borderColor: C.plum }]}>{on && <Icon name="check" size={14} color={C.onPlum} />}</View>
          </Pressable>
        );
      })}
    </View>
  );

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title="An album for your shelf" onBack={() => navigation.goBack()} />
      <ScrollView contentContainerStyle={{ padding: 16, gap: 12, paddingBottom: 30 }} keyboardShouldPersistTaps="handled">
        <Field label="Its name on your shelf" value={name} onChangeText={setName} maxLength={MAX_ALBUM_TITLE} />
        <Caption>Which codes go in?</Caption>
        <Segments wide label="Which codes go in" value={each ? 'each' : 'one'} onChange={(v) => setEach(v === 'each')} options={[{ value: 'each', label: 'One for each memory' }, { value: 'one', label: 'One for the album' }]} />
        {each ? (
          <>
            {without.length > 0 && <><Muted>Recordings, videos and documents. They can’t be glued in, so they need a code.</Muted>{grid(without)}</>}
            {photos.length > 0 && <><Muted>Photos. Usually the print is enough.</Muted>{grid(photos)}</>}
          </>
        ) : <Muted>Put it on the first page. It opens the whole shared album, also what is added later.</Muted>}
        {others > 0 && <Muted>{others} of them were added by others. The shared album keeps them, but only your own can go into the list of what is in this one.</Muted>}
        {error !== null && <ErrorText>{error}</ErrorText>}
      </ScrollView>
      <Dock><Button style={{ flex: 1 }} icon="sheet" title={n > 0 ? `Make it, add ${n} ${n === 1 ? 'code' : 'codes'} to the sheet` : 'Make it without codes'} busy={busy} disabled={clean === null} onPress={() => void make()} /></Dock>
    </View>
  );
}

const styles = StyleSheet.create({
  tick: { position: 'absolute', right: 5, top: 5, width: 22, height: 22, borderRadius: 8, borderWidth: 1.5, borderColor: 'rgba(62,41,51,0.45)', backgroundColor: 'rgba(255,251,246,0.8)', alignItems: 'center', justifyContent: 'center' },
});
