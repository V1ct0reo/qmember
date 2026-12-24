// One album, shared or on the shelf. With `by` only what one person added: a step of its own,
// so back shows the whole album again.

import { useCallback, useMemo, useRef, useState } from 'react';
import { Animated, Pressable, StyleSheet, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { AlbumForm } from '../components/AlbumForm';
import { Icon } from '../components/Icon';
import { LayoutSwitch } from '../components/LayoutSwitch';
import { Overview } from '../components/Overview';
import { PeopleSheet } from '../components/PeopleSheet';
import { DOCK_HEIGHT, SelectionBar, SelectionDock, useSelection } from '../components/Selection';
import { useLabelActions } from '../labels/LabelActions';
import { decadeOf } from '../model/time';
import type { ScreenProps } from '../navigation';
import { albumMemoriesOf, useArchive } from '../state/useArchive';
import { useViewSettings } from '../state/viewSettings';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Avatar, Button, ErrorText, IconButton, Muted, Row, Screen, Sheet, TopBar } from '../ui';
import { countText, yearSpan } from './AlbumsTab';

const ROW1 = 56;
const ROW2 = 52;

export function AlbumScreen({ route, navigation }: ScreenProps<'Album'>) {
  const insets = useSafeAreaInsets();
  const archive = useArchive();
  const view = useViewSettings();
  const { makeCode } = useLabelActions();
  const { by } = route.params;
  const album = archive.albumById.get(route.params.albumId);
  const selection = useSelection();
  const { chosen, setChosen, stop } = selection;
  const [forCodes, setForCodes] = useState(false);
  const [open, setOpen] = useState<'people' | 'codes' | 'edit' | null>(null);

  const memories = useMemo(() => {
    const all = album ? albumMemoriesOf(album, archive.library) : [];
    return by ? all.filter((m) => m.uploaded_by === by || m.also_uploaded_by?.includes(by)) : all;
  }, [album, archive.library, by]);

  const [fold] = useState(() => new Animated.Value(0));
  const last = useRef(0);
  const folded = useRef(false);
  const onScrollY = useCallback((y: number) => {
    if (Math.abs(y - last.current) < 6) return;
    const to = y > 60 && y > last.current;
    last.current = y;
    if (to === folded.current) return;
    folded.current = to;
    Animated.timing(fold, { toValue: to ? 1 : 0, duration: 240, useNativeDriver: true }).start();
  }, [fold]);

  if (!album) {
    return (
      <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
        <TopBar title="Album" onBack={() => navigation.goBack()} />
        <Screen><ErrorText>This album is no longer available to you.</ErrorText></Screen>
      </View>
    );
  }

  const people = [album.owner, ...album.shared_with];
  const layout = view.layouts.album;
  const several = new Set(memories.map(decadeOf)).size > 1;
  const labels = archive.has('labels');
  const source = album.source_id ? archive.albumById.get(album.source_id) : undefined;
  const hasCode = archive.codes.has(`group:${album.id}`);

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <Overview memories={memories} layout={layout} columns={view.columns(layout)} onColumns={(n) => view.setColumns(layout, n)}
        onOpen={(m) => navigation.push('Memory', { memoryId: m.id })} chosen={chosen} onChoose={setChosen} headings={several} showWho={!by && !album.shelf} bare={album.shelf}
        top={ROW1 + ROW2 + insets.top} fold={ROW1 + insets.top} bottom={by && !chosen ? 24 : 110} covered={chosen ? DOCK_HEIGHT + insets.bottom : 0} onScrollY={onScrollY}
        header={source && !by ? (
          <Pressable accessibilityRole="button" onPress={() => navigation.push('Album', { albumId: source.id })} style={styles.source}>
            <Icon name="album" size={20} /><Text style={[sans(14.5, '600'), { flex: 1 }]}>Made from “{source.title}”</Text><Icon name="next" size={18} color={C.plum} />
          </Pressable>
        ) : undefined}
        empty={album.shelf ? 'Nothing in it yet. Add memories, or say that a QR code is for this album when you print it.' : 'Nobody has added anything here yet. Be the first.'} />

      <Animated.View style={[styles.row2, { top: ROW1 + insets.top, transform: [{ translateY: fold.interpolate({ inputRange: [0, 1], outputRange: [0, -ROW2] }) }] }]}>
        <Text style={[sans(14, '600'), { color: C.ink2, flex: 1 }]} numberOfLines={2}>
          {[countText(memories.length), yearSpan(memories), !by && hasCode ? 'has a QR code' : ''].filter(Boolean).join(' · ')}
        </Text>
        <LayoutSwitch place="album" />
      </Animated.View>
      <View style={[styles.row1, { height: ROW1 + insets.top, paddingTop: insets.top }]}>
        <IconButton name="back" label="Back" onPress={() => navigation.goBack()} />
        {by ? (
          <>
            <Avatar handle={by} name={archive.personName(by)} size={34} />
            <View style={{ flex: 1, minWidth: 0, paddingLeft: 6 }}>
              <Text style={serif(20, 1.15)} numberOfLines={1} accessibilityRole="header">From {archive.personName(by)}</Text>
              <Text style={[sans(12.5), { color: C.ink2 }]} numberOfLines={1}>in “{album.title}”</Text>
            </View>
          </>
        ) : (
          <>
            <Pressable style={{ flex: 1, minWidth: 0 }} disabled={!archive.mayEdit(album)} accessibilityRole={archive.mayEdit(album) ? 'button' : 'header'} accessibilityLabel={archive.mayEdit(album) ? `${album.title}. Change the name` : album.title} onPress={() => setOpen('edit')}>
              <Text style={serif(21, 1.15)} numberOfLines={1}>{album.title}</Text>
              {album.description ? <Text style={[sans(12.5), { color: C.ink2 }]} numberOfLines={1}>{album.description}</Text> : null}
            </Pressable>
            <Pressable accessibilityRole="button" accessibilityLabel={`${people.length} ${people.length === 1 ? 'person' : 'people'} in this album`} onPress={() => setOpen('people')} style={styles.faces}>
              {people.slice(0, 3).map((h, i) => <View key={h} style={i > 0 && { marginLeft: -7 }}><Avatar handle={h} name={archive.personName(h)} size={26} ring={NEUTRAL.wash} /></View>)}
              {people.length > 3 && <View style={[styles.more, { marginLeft: -7 }]}><Text style={[sans(12.5, '700', 1.2), { color: NEUTRAL.deep }]}>+{people.length - 3}</Text></View>}
              {people.length === 1 && archive.mayEdit(album) && <Icon name="plus" size={18} color={C.ink2} />}
            </Pressable>
          </>
        )}
      </View>

      {!chosen && !by && (
        <View pointerEvents="box-none" style={[styles.float, { bottom: 16 + insets.bottom }]}>
          <Button title={album.shelf ? 'Add to it' : 'Add yours'} icon="plus" style={styles.lift} onPress={() => navigation.navigate('Capture', { albumId: album.id })} />
          {labels && <Button title="QR codes" icon="qr" kind="line" style={styles.lift} onPress={() => setOpen('codes')} />}
        </View>
      )}
      {chosen && <SelectionBar count={chosen.size} onStop={stop} />}
      {chosen && <View style={{ position: 'absolute', left: 0, right: 0, bottom: 0 }}><SelectionDock chosen={chosen} onDone={stop} codesOnly={forCodes} /></View>}

      {open === 'edit' && <AlbumForm album={album} onClose={() => setOpen(null)} onDone={() => setOpen(null)} />}
      {open === 'people' && <PeopleSheet album={album} onClose={() => setOpen(null)} onPerson={(h) => { setOpen(null); navigation.push('Album', { albumId: album.id, by: h }); }} />}
      {open === 'codes' && (
        <Sheet onClose={() => setOpen(null)}>
          <Text style={[serif(23), { marginBottom: 6 }]} accessibilityRole="header">QR codes for “{album.title}”</Text>
          <Row icon="qr" title="One code for the whole album" sub="Whoever scans it sees all of it, also what is added later" chevron onPress={() => { setOpen(null); makeCode({ scope: 'group', id: album.id }); }} />
          {memories.length > 0 && <Row icon="check" title="Codes for some memories" sub="Choose them here in the album" chevron last={album.shelf || !archive.has('shelves')} onPress={() => { setOpen(null); setForCodes(true); selection.start(); }} />}
          {!album.shelf && archive.has('shelves') && <Row icon="shelf" last title="Turn it into an album for your shelf" sub="A real one. Its codes go on the sheet" chevron onPress={() => { setOpen(null); navigation.navigate('ToShelf', { albumId: album.id }); }} />}
          {memories.length === 0 && <Muted>There is nothing in it yet, so there is nothing to scan.</Muted>}
        </Sheet>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  row1: { position: 'absolute', left: 0, right: 0, top: 0, flexDirection: 'row', alignItems: 'center', gap: 4, paddingLeft: 4, paddingRight: 10, backgroundColor: NEUTRAL.wash },
  row2: { position: 'absolute', left: 0, right: 0, height: ROW2, flexDirection: 'row', alignItems: 'center', gap: 8, paddingLeft: 16, paddingRight: 12, backgroundColor: NEUTRAL.wash, borderBottomWidth: 1, borderBottomColor: C.line },
  faces: { flexDirection: 'row', alignItems: 'center', height: 44, paddingHorizontal: 4 },
  more: { height: 30, minWidth: 30, borderRadius: 11, backgroundColor: NEUTRAL.patch, borderWidth: 2, borderColor: NEUTRAL.wash, alignItems: 'center', justifyContent: 'center', paddingHorizontal: 3 },
  float: { position: 'absolute', left: 0, right: 0, flexDirection: 'row', justifyContent: 'center', gap: 8 },
  lift: { elevation: 5 },
  source: { flexDirection: 'row', alignItems: 'center', gap: 10, margin: 12, padding: 12, borderRadius: 14, backgroundColor: C.card, borderWidth: 1, borderColor: C.line },
});
