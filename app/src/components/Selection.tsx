// Choosing several memories, the same everywhere: a bar with the count above, what can be done
// with them below, and Android's back stops it.

import { useCallback, useEffect, useState } from 'react';
import { BackHandler, Text, View } from 'react-native';
import { useIsFocused } from '@react-navigation/native';
import { StatusBar } from 'expo-status-bar';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useLabelActions } from '../labels/LabelActions';
import { memoryTarget } from '../model/sheet';
import { useArchive } from '../state/useArchive';
import { C, sans } from '../theme';
import { Button, Dock, IconButton, Muted } from '../ui';
import { useShareOut } from '../share/ShareOut';
import { AddToAlbumSheet } from './AddToAlbum';

export function useSelection() {
  const [chosen, setChosen] = useState<Set<string> | null>(null);
  const focused = useIsFocused();
  const stop = useCallback(() => setChosen(null), []);
  const active = chosen !== null;
  useEffect(() => {
    if (!active || !focused) return;
    const sub = BackHandler.addEventListener('hardwareBackPress', () => { stop(); return true; });
    return () => sub.remove();
  }, [active, focused, stop]);
  return { chosen, setChosen, stop, start: useCallback(() => setChosen(new Set()), []) };
}

/** What the dock below covers of a list that runs under it. */
export const DOCK_HEIGHT = 74;

export function SelectionBar({ count, onStop }: { count: number; onStop: () => void }) {
  const insets = useSafeAreaInsets();
  return (
    <>
    <StatusBar style="light" />
    <View style={{ position: 'absolute', left: 0, right: 0, top: 0, height: 56 + insets.top, paddingTop: insets.top, backgroundColor: C.plum, flexDirection: 'row', alignItems: 'center', gap: 4, paddingLeft: 4, elevation: 6 }}>
      <IconButton name="x" label="Stop choosing" color={C.onPlum} onPress={onStop} />
      <Text style={[sans(17, '700'), { color: C.onPlum }]} accessibilityLiveRegion="polite">{count > 0 ? `${count} chosen` : 'Choose memories'}</Text>
    </View>
    </>
  );
}

/** `codesOnly`: they were chosen for QR codes, so no album is offered. */
export function SelectionDock({ chosen, onDone, codesOnly }: { chosen: ReadonlySet<string>; onDone: () => void; codesOnly?: boolean }) {
  const { makeCode, addToSheet } = useLabelActions();
  const archive = useArchive();
  const [albums, setAlbums] = useState(false);
  const { share, sheet } = useShareOut();
  const ids = [...chosen];
  const labels = archive.has('labels');
  const codes = () => {
    if (ids.length === 1 && !codesOnly) makeCode(memoryTarget(ids[0]));
    // In the library's order, whatever order they were chosen in.
    else addToSheet(archive.library.filter((m) => chosen.has(m.id)).map((m) => ({ target: memoryTarget(m.id) })));
    onDone();
  };
  return (
    <>
      <Dock>
        {ids.length === 0 ? <View style={{ flex: 1, minHeight: 50, justifyContent: 'center' }}><Muted center>Tap them, or hold one and drag over several.</Muted></View> : codesOnly ? (
          <Button title={ids.length === 1 ? 'Add it to the sheet' : `Add ${ids.length} to the sheet`} icon="sheet" style={{ flex: 1 }} onPress={codes} />
        ) : (
          <>
            <IconButton name="share" label="Share them with another app" onPress={() => share(archive.library.filter((m) => chosen.has(m.id)))} />
            {archive.has('albums') && <Button title="Album" label="Add to album" icon="album" kind="secondary" style={{ flex: 1 }} onPress={() => setAlbums(true)} />}
            {labels && <Button title={ids.length === 1 ? 'QR code' : 'QR codes'} icon="qr" style={{ flex: 1 }} onPress={codes} />}
          </>
        )}
      </Dock>
      {sheet}
      {albums && <AddToAlbumSheet memoryIds={ids} onClose={() => setAlbums(false)} onDone={() => { setAlbums(false); onDone(); }} />}
    </>
  );
}
