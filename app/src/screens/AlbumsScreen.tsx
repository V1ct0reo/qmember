// Albums this member can see (ADR 0023 §5): their own and the ones shared with them. Any
// member can start one.

import { useFocusEffect } from '@react-navigation/native';
import { useCallback, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { cleanAlbumTitle, MAX_ALBUM_TITLE, nameOf, sharingText } from '../albums/albums';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { Button, ErrorText, Field, Heading, Muted, Screen } from '../ui';

export function AlbumsScreen({ navigation }: ScreenProps<'Albums'>) {
  const app = useAppState();
  const { refresh } = app;
  const [title, setTitle] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useFocusEffect(
    useCallback(() => {
      refresh().catch((e: unknown) => setError(describeError(e)));
    }, [refresh]),
  );

  async function create() {
    const clean = cleanAlbumTitle(title);
    if (app.client === null || clean === null) return;
    setError(null);
    setBusy(true);
    try {
      const album = await app.client.createAlbum(clean);
      app.applyAlbum(album);
      setTitle('');
      navigation.navigate('Album', { albumId: album.id });
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }

  const supported = app.health?.features.includes('albums') ?? true;

  return (
    <Screen>
      {!supported && <ErrorText>This server does not have albums yet.</ErrorText>}
      {app.albums.length === 0 ? (
        <Muted>No albums yet. Start one below, or wait until someone shares one with you.</Muted>
      ) : (
        <View style={local.list}>
          {app.albums.map((album) => {
            const mine = app.member !== null && album.owner === app.member.handle;
            const meta = [
              `${album.memory_ids.length} ${album.memory_ids.length === 1 ? 'memory' : 'memories'}`,
              mine ? sharingText(album, app.members, app.member) : `from ${nameOf(album.owner, app.members, app.member)}`,
            ].join(' · ');
            return (
              <Pressable
                key={album.id}
                accessibilityRole="button"
                onPress={() => navigation.navigate('Album', { albumId: album.id })}
                style={({ pressed }) => [local.row, pressed && local.rowPressed]}
              >
                <Text style={local.title}>{album.title}</Text>
                <Text style={local.meta}>{meta}</Text>
              </Pressable>
            );
          })}
        </View>
      )}
      <Heading>New album</Heading>
      <Field
        label="Title"
        value={title}
        onChangeText={setTitle}
        maxLength={MAX_ALBUM_TITLE}
        placeholder="e.g. Christmas 2026"
        onSubmitEditing={create}
      />
      <Button title="Create album" onPress={create} busy={busy} disabled={cleanAlbumTitle(title) === null || !supported} />
      {error !== null && <ErrorText>{error}</ErrorText>}
    </Screen>
  );
}

const local = StyleSheet.create({
  list: { gap: 8 },
  row: { paddingVertical: 12, paddingHorizontal: 12, borderRadius: 6, backgroundColor: '#f2f4f7', gap: 4 },
  rowPressed: { backgroundColor: '#e1e6ee' },
  title: { fontSize: 17, color: '#111' },
  meta: { fontSize: 14, color: '#555' },
});
