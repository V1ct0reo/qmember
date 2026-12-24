// A new album, or the name and line of one that exists.

import { useState } from 'react';
import { Text, View } from 'react-native';

import { cleanAlbumTitle, MAX_ALBUM_DESCRIPTION, MAX_ALBUM_TITLE } from '../albums/albums';
import type { Album } from '../api';
import { describeError } from '../errorText';
import { useAppState } from '../state/AppState';
import { serif } from '../theme';
import { Button, ErrorText, Field, Sheet } from '../ui';

export function AlbumForm({ album, shelf, onClose, onDone }: { album?: Album; shelf?: boolean; onClose: () => void; onDone: (album: Album) => void }) {
  const app = useAppState();
  const isShelf = album?.shelf ?? shelf ?? false;
  const [title, setTitle] = useState(album?.title ?? '');
  const [about, setAbout] = useState(album?.description ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const clean = cleanAlbumTitle(title);

  async function save() {
    if (clean === null || app.client === null) return;
    setBusy(true);
    setError(null);
    try {
      const saved = album
        ? await app.client.updateAlbum(album.id, { title: clean, description: about.trim() })
        : await app.client.createAlbum({ title: clean, ...(about.trim() ? { description: about.trim() } : {}), ...(isShelf ? { shelf: true } : {}) });
      app.applyAlbum(saved);
      onDone(saved);
    } catch (e) {
      setError(describeError(e));
      setBusy(false);
    }
  }

  return (
    <Sheet onClose={onClose}>
      <View style={{ gap: 14 }}>
        <Text style={serif(23)} accessibilityRole="header">{album ? (isShelf ? 'This album on the shelf' : 'This album') : isShelf ? 'An album on your shelf' : 'A new album'}</Text>
        <Field label="Name" value={title} onChangeText={setTitle} maxLength={MAX_ALBUM_TITLE} autoFocus={!album} placeholder={isShelf ? 'Grandma’s blue album' : 'Summer at the lake'} />
        <Field label="A line about it, if you like" value={about} onChangeText={setAbout} maxLength={MAX_ALBUM_DESCRIPTION} placeholder={isShelf ? 'Blue linen, second shelf' : ''} />
        {error !== null && <ErrorText>{error}</ErrorText>}
        <Button title={album ? 'Keep it' : isShelf ? 'Put it on the shelf' : 'Make it'} busy={busy} disabled={clean === null} onPress={() => void save()} />
      </View>
    </Sheet>
  );
}
