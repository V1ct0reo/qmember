// "Which album?": one tap puts a memory in or takes it out again, with undo (api.md §3.10).

import { useState } from 'react';
import { Text, View } from 'react-native';

import type { Album, Memory } from '../api';
import { cleanAlbumTitle, MAX_ALBUM_TITLE } from '../albums/albums';
import { describeError } from '../errorText';
import { useAppState } from '../state/AppState';
import { albumMemoriesOf, useArchive } from '../state/useArchive';
import { C, serif } from '../theme';
import { Button, ErrorText, Field, Muted, Row, Sheet, useToast } from '../ui';
import { Icon } from './Icon';
import { Thumb } from './Media';

/** Puts memories into (or out of) an album, one request each, and says how it went. */
export function useMembership() {
  const app = useAppState();
  return async (album: Album, ids: string[], put: boolean): Promise<{ done: string[]; failed: unknown }> => {
    const done: string[] = [];
    let failed: unknown = null;
    for (const id of ids) {
      if (app.client === null) break;
      try {
        app.applyAlbum(await (put ? app.client.addToAlbum(album.id, id) : app.client.removeFromAlbum(album.id, id)));
        done.push(id);
      } catch (e) {
        failed = e;
        break;
      }
    }
    // A membership also changes the memories' `groups`.
    void app.refresh().catch(() => undefined);
    return { done, failed };
  };
}

export function AddToAlbumSheet({ memoryIds, onClose, onDone }: { memoryIds: string[]; onClose: () => void; onDone: () => void }) {
  const app = useAppState();
  const archive = useArchive();
  const toast = useToast();
  const change = useMembership();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [name, setName] = useState<string | null>(null);

  const memories = memoryIds.flatMap((id) => archive.byId.get(id) ?? []);
  const addable = memories.filter(archive.mayAdd);
  const many = memories.length > 1;

  async function tap(album: Album) {
    const inside = memories.filter((m) => album.memory_ids.includes(m.id));
    const takeOut = inside.length === memories.length;
    if (takeOut && !archive.mayEdit(album)) {
      setError(`Only ${archive.person(album.owner) === 'you' ? 'you' : archive.personName(album.owner)} can take something out of “${album.title}”.`);
      return;
    }
    const ids = (takeOut ? inside : addable.filter((m) => !album.memory_ids.includes(m.id))).map((m) => m.id);
    if (ids.length === 0) return;
    setBusy(true);
    setError(null);
    const { done, failed } = await change(album, ids, !takeOut);
    setBusy(false);
    if (failed !== null) {
      setError(`${done.length > 0 ? `${done.length} of ${ids.length} are done. ` : ''}${describeError(failed)}`);
      return;
    }
    // Undoing an addition takes it out again, which only the album's owner may.
    const undo = takeOut || archive.mayEdit(album) ? () => void change(album, done, takeOut) : undefined;
    toast(takeOut ? `${many ? `${done.length} taken` : 'Taken'} out of “${album.title}”` : `${many ? `${done.length} added` : 'Added'} to “${album.title}”`, undo);
    onDone();
  }

  async function make() {
    const title = cleanAlbumTitle(name ?? '');
    if (title === null || app.client === null) return;
    setBusy(true);
    setError(null);
    try {
      const album = await app.client.createAlbum({ title });
      app.applyAlbum(album);
      setBusy(false);
      await tap(album);
    } catch (e) {
      setBusy(false);
      setError(describeError(e));
    }
  }

  const cover = (album: Album): Memory | undefined => {
    const list = albumMemoriesOf(album, archive.library);
    return list.find((m) => m.poster) ?? list[0];
  };
  const albumRow = (album: Album) => {
    const n = memories.filter((m) => album.memory_ids.includes(m.id)).length;
    const c = cover(album);
    return (
      <Row key={album.id} title={album.title} sub={album.shelf ? 'On the shelf' : undefined} note={n === 0 ? undefined : n === memories.length ? 'in it' : `${n} in it`} checked={n === memories.length}
        onPress={busy ? undefined : () => void tap(album)}
        left={c ? <Thumb memory={c} uri={archive.url(c, 'thumb')} size={46} radius={11} /> : <View style={{ width: 46, height: 46, borderRadius: 11, backgroundColor: C.soft }} />} />
    );
  };

  return (
    <Sheet onClose={onClose}>
      <Text style={[serif(23), { marginBottom: 6 }]} accessibilityRole="header">{many ? `Which album for these ${memories.length}?` : 'Which album?'}</Text>
      {addable.length < memories.length && (
        <Muted>{addable.length === 0
          ? `You can put your own memories into an album. ${many ? 'These were' : 'This one was'} added by somebody else.`
          : `${memories.length - addable.length} of them were added by somebody else and stay out.`}</Muted>
      )}
      {error !== null && <ErrorText>{error}</ErrorText>}
      {name !== null ? (
        <View style={{ gap: 12, marginTop: 8 }}>
          <Field label="Name of the new album" value={name} onChangeText={setName} autoFocus maxLength={MAX_ALBUM_TITLE} />
          <Button title={many ? 'Make it and put these in' : 'Make it and put this in'} busy={busy} disabled={cleanAlbumTitle(name) === null} onPress={() => void make()} />
        </View>
      ) : (
        <>
          {/* Nothing to add: only the albums it is in, which their owner may take it out of. */}
          {[...archive.shared, ...archive.shelf].filter((a) => addable.length > 0 || memories.some((m) => m.groups.includes(a.id))).map(albumRow)}
          {addable.length > 0 && <Row last title="A new album" onPress={() => setName('')} left={<View style={{ width: 46, height: 46, borderRadius: 11, backgroundColor: C.soft, alignItems: 'center', justifyContent: 'center' }}><Icon name="plus" /></View>} />}
        </>
      )}
    </Sheet>
  );
}
