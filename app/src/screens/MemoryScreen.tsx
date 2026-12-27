// One memory: a card that turns over in place. Everything below it is the same on both sides,
// and the turn button never moves (ADR 0025).

import { useMemo, useRef, useState, type ComponentRef } from 'react';
import { Animated, Easing, Linking, Pressable, ScrollView, StyleSheet, Text, useWindowDimensions, View } from 'react-native';

import { displayTitle, formatRecordedDate, type Draft, type MemoryPatch } from '../api';
import { AddToAlbumSheet } from '../components/AddToAlbum';
import { Icon } from '../components/Icon';
import { Thumb } from '../components/Media';
import { describeError } from '../errorText';
import { useLabelActions } from '../labels/LabelActions';
import { Back, type Line } from '../memory/Back';
import { DateSheet } from '../memory/DateSheet';
import { Front } from '../memory/Front';
import { PeopleTagsSheet } from '../memory/PeopleTags';
import { WordsSheet } from '../memory/WordsSheet';
import { cardSize } from '../model/card';
import { similar } from '../model/find';
import { isOnSheet, memoryTarget } from '../model/sheet';
import { datePatch, dayText, decadeOf, whenOf } from '../model/time';
import type { ScreenProps } from '../navigation';
import { useShareOut } from '../share/ShareOut';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { C, sans, serif, tintOf } from '../theme';
import { Button, Dock, ErrorText, IconButton, Muted, Row, Screen, Sheet, TopBar } from '../ui';

export function MemoryScreen({ route, navigation }: ScreenProps<'Memory'>) {
  const app = useAppState();
  const archive = useArchive();
  const { makeCode } = useLabelActions();
  const { share, sheet } = useShareOut();
  const window = useWindowDimensions();
  const memory = archive.byId.get(route.params.memoryId);
  const [turned, setTurned] = useState(false);
  const [open, setOpen] = useState<Line | 'albums' | 'more' | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [turn] = useState(() => new Animated.Value(0));
  const turning = useRef(false);
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const alike = useMemo(() => (memory ? similar(memory, archive.library) : []), [memory, archive.library]);

  if (!memory) {
    return (
      <Screen>
        <TopBar onBack={() => navigation.goBack()} />
        <ErrorText>This memory is no longer available to you.</ErrorText>
      </Screen>
    );
  }

  const size = cardSize(memory, window);
  const t = tintOf(decadeOf(memory));
  const target = memoryTarget(memory.id);
  const writes = archive.has('memory_edit');
  const albums = memory.groups.flatMap((g) => archive.albumById.get(g) ?? []);
  const code = archive.codes.get(`memory:${memory.id}`);
  const codeShelf = code?.item.shelf_id ? archive.albumById.get(code.item.shelf_id) : undefined;
  const [year, rest] = whenOf(memory);
  const n = app.sheet.items.length;

  function flip() {
    if (turning.current) return;
    turning.current = true;
    scroll.current?.scrollTo({ y: 0, animated: true });
    // Half way the faces are swapped; two live faces and hidden backs are unreliable on Android.
    Animated.timing(turn, { toValue: 1, duration: 190, easing: Easing.in(Easing.quad), useNativeDriver: true }).start(() => {
      setTurned((v) => !v);
      turn.setValue(-1);
      requestAnimationFrame(() => Animated.timing(turn, { toValue: 0, duration: 266, easing: Easing.out(Easing.quad), useNativeDriver: true }).start(() => { turning.current = false; }));
    });
  }

  async function write({ draft, ...patch }: MemoryPatch & { draft?: Draft }) {
    if (app.client === null || !memory) return;
    setBusy(true);
    setError(null);
    try {
      // A proposed title is accepted, so the server can note where it came from.
      if (draft !== undefined) app.applyMemory(await app.client.decideDraft(memory.id, draft.id, { state: 'accepted', title: patch.title }));
      app.applyMemory(await app.client.updateMemory(memory.id, patch));
      setOpen(null);
    } catch (e) {
      setError(describeError(e)); // the sheet stays open: nothing typed is lost
    } finally {
      setBusy(false);
    }
  }
  const close = () => { setOpen(null); setError(null); };
  const original = archive.url(memory, 'original');

  return (
    <View style={{ flex: 1, backgroundColor: t.wash }}>
      <TopBar ground={t.wash} onBack={() => navigation.goBack()}>
        {n > 0 && <IconButton name="sheet" label={`The sheet, ${n} ${n === 1 ? 'label' : 'labels'}`} badge={n} onPress={() => navigation.navigate('Sheet')} />}
        {original && <IconButton name="share" label="Share with another app" onPress={() => share([memory])} />}
        <IconButton name="more" label="More" onPress={() => setOpen('more')} />
      </TopBar>
      <ScrollView ref={scroll} contentContainerStyle={{ paddingTop: 6, paddingBottom: 28 }}>
        {/* The writing on the back is fitted before anybody turns the card, so the turn doesn't wait for it. */}
        {!turned && (
          <View style={{ position: 'absolute', left: -3000, opacity: 0 }} pointerEvents="none" importantForAccessibility="no-hide-descendants">
            <Back memory={memory} size={size} canWrite={false} onLine={() => undefined} />
          </View>
        )}
        <Animated.View style={{ alignSelf: 'center', transform: [{ perspective: 1100 }, { rotateY: turn.interpolate({ inputRange: [-1, 0, 1], outputRange: ['-90deg', '0deg', '90deg'] }) }] }}>
          {turned ? <Back memory={memory} size={size} canWrite={writes} onLine={(l) => { setError(null); setOpen(l); }} /> : <Front memory={memory} size={size} />}
        </Animated.View>
        <Text style={[sans(13, '600'), { color: t.deep, height: 28, textAlign: 'center', paddingTop: 7 }]}>{turned && writes ? 'Tap a line to change it' : ''}</Text>
        <View style={styles.info}>
          <View style={[styles.date, { backgroundColor: t.patch }]}>
            <Text style={[serif(year === '?' ? 16 : 22, 1.1), { color: t.deep }]}>{year === '?' ? 'No date' : year}</Text>
            <Text style={[sans(12.5, '600', 1.2), { color: t.deep }]}>{year === '?' ? 'yet' : rest || 'the year'}</Text>
          </View>
          <Text style={[serif(23, 1.2), { flex: 1 }, memory.title === '' && { color: C.ink2 }]} accessibilityRole="header">{memory.title || 'No title yet'}</Text>
        </View>
        {archive.has('albums') && (
          <View style={styles.albums}>
            {albums.map((a) => (
              <Pressable key={a.id} accessibilityRole="button" accessibilityLabel={`In the album ${a.title}`} onPress={() => navigation.push('Album', { albumId: a.id })} style={[styles.album, { backgroundColor: t.patch }]}>
                <Icon name={a.shelf ? 'shelf' : 'album'} size={18} /><Text style={[sans(14.5, '600'), { flexShrink: 1 }]} numberOfLines={1}>{a.title}</Text>
              </Pressable>
            ))}
            <Pressable accessibilityRole="button" accessibilityLabel={albums.length > 0 ? 'Add to another album' : 'Add to an album'} onPress={() => setOpen('albums')} style={[styles.album, { borderWidth: 1.5, borderColor: t.mid }]}>
              <Icon name="plus" size={18} /><Text style={sans(14.5, '600')}>{albums.length > 0 ? 'Another' : 'Add to an album'}</Text>
            </Pressable>
          </View>
        )}
        {code && (
          <Pressable disabled={!codeShelf} accessibilityRole={codeShelf ? 'button' : 'text'} onPress={() => codeShelf && navigation.push('Album', { albumId: codeShelf.id })} style={styles.code}>
            <Icon name="qrs" size={18} color={C.ink2} />
            <Text style={[sans(13.5), { color: C.ink2, flex: 1 }]}>
              QR code printed {dayText(code.print.printed_at)}{codeShelf ? <> · for <Text style={{ textDecorationLine: 'underline' }}>{codeShelf.title}</Text></> : null}{code.print.note ? `\n“${code.print.note}”` : ''}
            </Text>
          </Pressable>
        )}
        {alike.length > 0 && (
          <>
            <Text style={[serif(19), { marginTop: 18, marginLeft: 16 }]} accessibilityRole="header">Similar memories</Text>
            <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 8, paddingHorizontal: 16, paddingTop: 8 }}>
              {alike.map(({ memory: m, why }) => (
                <Pressable key={m.id} accessibilityRole="button" accessibilityLabel={`${displayTitle(m)}, ${why}`} onPress={() => navigation.push('Memory', { memoryId: m.id })} style={{ width: 92, gap: 4 }}>
                  <Thumb memory={m} uri={archive.url(m, 'thumb')} size={92} radius={12} />
                  <Text style={[sans(12.5), { color: t.deep }]} numberOfLines={2}>{why}</Text>
                </Pressable>
              ))}
            </ScrollView>
          </>
        )}
      </ScrollView>
      <Dock>
        <Button title="Turn over" icon="turn" kind="secondary" tint={t} style={{ flex: 1 }} label={turned ? 'Turn over, now the back' : 'Turn over, now the front'} onPress={flip} />
        {archive.has('labels') && (isOnSheet(app.sheet, target)
          ? <Button title="On the sheet" icon="check" kind="line" style={{ flex: 1 }} onPress={() => navigation.navigate('Sheet')} />
          : <Button title="QR code" icon="qr" style={{ flex: 1 }} onPress={() => makeCode(target)} />)}
      </Dock>

      {(open === 'title' || open === 'story') && <WordsSheet memory={memory} first={open} busy={busy} error={error} onClose={close} onDone={(v) => void write(v)} onCompare={() => { close(); navigation.navigate('AiCompare', { memoryId: memory.id }); }} />}
      {open === 'date' && <DateSheet memory={memory} busy={busy} error={error} onClose={close} onUse={(d) => void write(datePatch(d))} />}
      {open === 'people' && <PeopleTagsSheet start={memory} busy={busy} error={error} onClose={close} onDone={(v) => void write(v)} />}
      {sheet}
      {open === 'albums' && <AddToAlbumSheet memoryIds={[memory.id]} onClose={close} onDone={close} />}
      {open === 'more' && (
        <Sheet onClose={close}>
          {original && <Row icon="save" title="Save the original" sub="Opens in the browser, which downloads it" onPress={() => { close(); void Linking.openURL(original).catch(() => undefined); }} />}
          <View style={{ paddingVertical: 12, gap: 4 }}>
            <Muted>{[formatRecordedDate(memory), memory.original_filename].filter(Boolean).join(' · ')}</Muted>
            {memory.title_origin && <Muted>The title began as a proposal of {memory.title_origin.model}.</Muted>}
            <Muted>Added by {archive.person(memory.uploaded_by)} on {dayText(memory.ingested_at)}. {memory.backed_up_at ? 'Backed up away from home.' : 'Not yet backed up away from home.'}</Muted>
            <Muted>To remove a memory, ask the archive’s owner: it is done on the admin page.</Muted>
          </View>
        </Sheet>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  info: { flexDirection: 'row', alignItems: 'center', gap: 14, paddingHorizontal: 16 },
  date: { minWidth: 76, minHeight: 58, borderRadius: 15, paddingHorizontal: 11, paddingVertical: 7, alignItems: 'center', justifyContent: 'center' },
  albums: { flexDirection: 'row', flexWrap: 'wrap', gap: 8, paddingHorizontal: 16, marginTop: 14 },
  album: { flexDirection: 'row', alignItems: 'center', gap: 7, minHeight: 44, borderRadius: 14, paddingHorizontal: 12, maxWidth: '100%' },
  code: { flexDirection: 'row', gap: 9, paddingHorizontal: 18, paddingTop: 12, minHeight: 44, alignItems: 'flex-start' },
});
