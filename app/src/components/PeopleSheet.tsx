// Who is in an album, how much each one added, and, for its owner, who it is shared with.

import { useState } from 'react';
import { Text } from 'react-native';

import { shareCandidates, toggleShare } from '../albums/albums';
import type { Album } from '../api';
import { describeError } from '../errorText';
import { useAppState } from '../state/AppState';
import { albumMemoriesOf, useArchive } from '../state/useArchive';
import { serif } from '../theme';
import { Avatar, Caption, ErrorText, Muted, Row, Sheet, Toggle } from '../ui';

export function PeopleSheet({ album, onClose, onPerson }: { album: Album; onClose: () => void; onPerson: (handle: string) => void }) {
  const app = useAppState();
  const archive = useArchive();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const memories = albumMemoriesOf(album, archive.library);
  // Everyone in it, and those who left but whose pictures stayed.
  const people = [...new Set([album.owner, ...album.shared_with, ...memories.map((m) => m.uploaded_by)])];
  const editable = archive.mayEdit(album);

  async function share(handle: string, on: boolean) {
    if (app.client === null || busy) return;
    setBusy(true);
    setError(null);
    try {
      app.applyAlbum(await app.client.updateAlbum(album.id, { shared_with: toggleShare(album.shared_with, handle, on) }));
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Sheet onClose={onClose}>
      <Text style={[serif(23), { marginBottom: 6 }]} accessibilityRole="header">Who is in “{album.title}”</Text>
      <Muted>{album.shelf
        ? 'Everyone here can look up what is in it, and add to it.'
        : 'Everyone here sees the whole album and can add to it. What somebody adds is also among their own memories.'} The archive’s owner sees every album.</Muted>
      <Caption>{'\n'}Tap somebody to see only what they added</Caption>
      {people.map((h) => {
        const n = memories.filter((m) => m.uploaded_by === h || m.also_uploaded_by?.includes(h)).length;
        return (
          <Row key={h} title={`${archive.personName(h)}${h === app.member?.handle ? ' (you)' : ''}`} left={<Avatar handle={h} name={archive.personName(h)} size={36} />}
            note={[h === album.owner ? 'started it' : '', n > 0 ? `${n} added` : 'nothing added yet'].filter(Boolean).join(' · ')} chevron={n > 0} onPress={n > 0 ? () => onPerson(h) : undefined} />
        );
      })}
      {editable && (
        <>
          <Caption>{'\n'}Share it with</Caption>
          {shareCandidates(album, app.members).map((m) => (
            <Toggle key={m.handle} title={m.display_name} value={album.shared_with.includes(m.handle)} onChange={(on) => void share(m.handle, on)} />
          ))}
          {shareCandidates(album, app.members).length === 0 && <Muted>Nobody else is in the family yet. The archive’s owner can invite people on the admin page.</Muted>}
        </>
      )}
      {error !== null && <ErrorText>{error}</ErrorText>}
    </Sheet>
  );
}
