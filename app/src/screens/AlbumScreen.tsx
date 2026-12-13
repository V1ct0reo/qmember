// One album: its memories, and for its owner (or the archive's owner) the title, who it is
// shared with, and taking memories out (api.md §3.10).

import { useState } from 'react';
import { Pressable, StyleSheet, Switch, Text, View } from 'react-native';

import {
  albumMemories,
  canEditAlbum,
  cleanAlbumTitle,
  MAX_ALBUM_TITLE,
  nameOf,
  shareCandidates,
  sharingText,
  toggleShare,
  uploadersText,
} from '../albums/albums';
import { displayTitle, type Album } from '../api';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { Body, Button, ErrorText, Field, Heading, Muted, Screen } from '../ui';

export function AlbumScreen({ route, navigation }: ScreenProps<'Album'>) {
  const app = useAppState();
  const album = app.albums.find((a) => a.id === route.params.albumId);
  const [title, setTitle] = useState(album?.title ?? '');
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  if (album === undefined) {
    return (
      <Screen>
        <ErrorText>This album is no longer available to you.</ErrorText>
        <Button title="Back" onPress={() => navigation.goBack()} />
      </Screen>
    );
  }

  const editable = canEditAlbum(album, app.member);
  const memories = albumMemories(album, app.memories);
  const others = shareCandidates(album, app.members);

  async function change(key: string, action: () => Promise<Album>, refreshList = false) {
    setError(null);
    setBusy(key);
    try {
      app.applyAlbum(await action());
      // A membership change also changes the memory's `groups`: read the list again.
      if (refreshList) await app.refresh();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(null);
    }
  }

  const client = app.client;
  if (client === null) return null;
  const cleanTitle = cleanAlbumTitle(title);

  return (
    <Screen>
      <Heading>{album.title}</Heading>
      <Muted>
        {album.owner === app.member?.handle ? 'Your album' : `Album of ${nameOf(album.owner, app.members, app.member)}`} ·{' '}
        {sharingText(album, app.members, app.member)}
      </Muted>
      {album.description ? <Body>{album.description}</Body> : null}

      <View style={local.list}>
        {memories.length === 0 && <Muted>No memories in this album yet.</Muted>}
        {memories.map((memory) => (
          <View key={memory.id} style={local.row}>
            <Pressable
              accessibilityRole="button"
              style={local.rowMain}
              onPress={() => navigation.navigate('Player', { memoryId: memory.id })}
            >
              <Text style={local.title}>{displayTitle(memory)}</Text>
              <Text style={local.meta}>by {uploadersText(memory, app.members, app.member)}</Text>
            </Pressable>
            {editable && (
              <Button
                title="Take out"
                kind="secondary"
                busy={busy === `remove:${memory.id}`}
                disabled={busy !== null}
                onPress={() => void change(`remove:${memory.id}`, () => client.removeFromAlbum(album.id, memory.id), true)}
              />
            )}
          </View>
        ))}
      </View>
      <Button title="Add memories" onPress={() => navigation.navigate('AlbumAdd', { albumId: album.id })} />

      {editable && (
        <>
          <Heading>Shared with</Heading>
          {others.length === 0 && <Muted>Nobody else is a member yet. Invite someone from the admin page.</Muted>}
          {others.map((m) => {
            const on = album.shared_with.includes(m.handle);
            return (
              <View key={m.handle} style={local.share}>
                <Text style={local.shareName}>{m.display_name}</Text>
                <Switch
                  accessibilityLabel={`Share with ${m.display_name}`}
                  value={on}
                  disabled={busy !== null}
                  onValueChange={(next) =>
                    void change(`share:${m.handle}`, () =>
                      client.updateAlbum(album.id, { shared_with: toggleShare(album.shared_with, m.handle, next) }),
                    )
                  }
                />
              </View>
            );
          })}
          <Muted>
            Whoever it is shared with sees every memory in it, and can add their own. The archive&apos;s owner sees every
            album.
          </Muted>

          <Heading>Title</Heading>
          <Field label="Album title" value={title} onChangeText={setTitle} maxLength={MAX_ALBUM_TITLE} />
          <Button
            title="Rename"
            kind="secondary"
            busy={busy === 'rename'}
            disabled={busy !== null || cleanTitle === null || cleanTitle === album.title}
            onPress={() => cleanTitle !== null && void change('rename', () => client.updateAlbum(album.id, { title: cleanTitle }))}
          />
        </>
      )}
      {error !== null && <ErrorText>{error}</ErrorText>}
    </Screen>
  );
}

const local = StyleSheet.create({
  list: { gap: 8 },
  row: { flexDirection: 'row', alignItems: 'center', gap: 8, padding: 8, borderRadius: 6, backgroundColor: '#f2f4f7' },
  rowMain: { flex: 1, gap: 4, paddingVertical: 4 },
  title: { fontSize: 17, color: '#111' },
  meta: { fontSize: 14, color: '#555' },
  share: { flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', paddingVertical: 4 },
  shareName: { fontSize: 16, color: '#111' },
});
