// Memories from the library for an album: one's own (the archive's owner: any), because nobody
// passes on what was only shared with them (api.md §3.10).

import { useMemo, useState } from 'react';
import { View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { addableMemories } from '../albums/albums';
import { useMembership } from '../components/AddToAlbum';
import { Overview } from '../components/Overview';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { useViewSettings } from '../state/viewSettings';
import { NEUTRAL } from '../theme';
import { Button, Dock, ErrorText, Muted, TopBar, useToast } from '../ui';

export function PickMemoriesScreen({ route, navigation }: ScreenProps<'PickMemories'>) {
  const app = useAppState();
  const archive = useArchive();
  const view = useViewSettings();
  const insets = useSafeAreaInsets();
  const toast = useToast();
  const change = useMembership();
  const album = archive.albumById.get(route.params.albumId);
  const [chosen, setChosen] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const memories = useMemo(() => (album ? addableMemories(album, archive.library, app.member) : []), [album, archive.library, app.member]);
  if (!album) return <View style={{ flex: 1 }}><TopBar onBack={() => navigation.goBack()} /><ErrorText>This album is no longer available to you.</ErrorText></View>;

  async function add() {
    if (!album) return;
    setBusy(true);
    setError(null);
    const { done, failed } = await change(album, archive.library.filter((m) => chosen.has(m.id)).map((m) => m.id), true);
    setBusy(false);
    if (failed !== null) return setError(`${done.length} are in. ${describeError(failed)}`);
    toast(`${done.length} added to “${album.title}”`);
    navigation.goBack();
  }
  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title={`Add to “${album.title}”`} onBack={() => navigation.goBack()} />
      <View style={{ flex: 1 }}>
        <Overview memories={memories} layout="gallery" columns={view.columns('gallery')} onColumns={(n) => view.setColumns('gallery', n)} headings bare chosen={chosen} onChoose={setChosen} onOpen={() => undefined}
          header={<View style={{ paddingHorizontal: 16, paddingBottom: 8 }}><Muted>Tap them, or hold one and drag over several.</Muted></View>}
          empty="Everything you added yourself is in this album already." bottom={24 + insets.bottom} />
      </View>
      <Dock column>
        {error !== null && <ErrorText>{error}</ErrorText>}
        <Button title={chosen.size > 0 ? `Add ${chosen.size} to the album` : 'Choose some memories'} disabled={chosen.size === 0} busy={busy} onPress={() => void add()} />
      </Dock>
    </View>
  );
}
