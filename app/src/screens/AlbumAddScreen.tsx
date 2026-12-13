// Putting memories into an album: your own uploads (the archive's owner: any memory). A
// memory that was only shared with you can't be passed on (api.md §3.10).

import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { addableMemories, canAddToAlbum } from '../albums/albums';
import { displayTitle, formatRecordedDate } from '../api';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { Button, ErrorText, Muted, Screen } from '../ui';

export function AlbumAddScreen({ route, navigation }: ScreenProps<'AlbumAdd'>) {
  const app = useAppState();
  const album = app.albums.find((a) => a.id === route.params.albumId);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  if (album === undefined || app.client === null) {
    return (
      <Screen>
        <ErrorText>This album is no longer available to you.</ErrorText>
        <Button title="Back" onPress={() => navigation.goBack()} />
      </Screen>
    );
  }
  const client = app.client;
  const candidates = addableMemories(album, app.memories, app.member);

  async function add(memoryId: string) {
    setError(null);
    setBusy(memoryId);
    try {
      app.applyAlbum(await client.addToAlbum(album!.id, memoryId));
      await app.refresh();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <Screen>
      <Muted>Adding to “{album.title}”.</Muted>
      {candidates.length === 0 && (
        <Muted>
          {app.memories.some((m) => canAddToAlbum(m, app.member))
            ? 'Everything you uploaded is in this album already.'
            : 'Nothing to add yet: you can add what you uploaded yourself. Add a memory first.'}
        </Muted>
      )}
      {candidates.map((memory) => (
        <View key={memory.id} style={local.row}>
          <View style={local.rowMain}>
            <Text style={local.title}>{displayTitle(memory)}</Text>
            <Text style={local.meta}>{formatRecordedDate(memory)}</Text>
          </View>
          <Button title="Add" busy={busy === memory.id} disabled={busy !== null} onPress={() => void add(memory.id)} />
        </View>
      ))}
      {error !== null && <ErrorText>{error}</ErrorText>}
    </Screen>
  );
}

const local = StyleSheet.create({
  row: { flexDirection: 'row', alignItems: 'center', gap: 8, padding: 8, borderRadius: 6, backgroundColor: '#f2f4f7' },
  rowMain: { flex: 1, gap: 4 },
  title: { fontSize: 17, color: '#111' },
  meta: { fontSize: 14, color: '#555' },
});
