// "Memories": every memory this person can see (`library` in the code). Scrolling down folds the header to one line
// that names the year in view; tapping it opens all years.

import { useNavigation } from '@react-navigation/native';
import type { NativeStackNavigationProp } from '@react-navigation/native-stack';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Animated, Pressable, StyleSheet, Text, useWindowDimensions, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import type { Memory } from '../api';
import { Icon } from '../components/Icon';
import type { IconName } from '../components/iconPaths';
import { LayoutSwitch } from '../components/LayoutSwitch';
import { Overview, type OverviewHandle } from '../components/Overview';
import { Quilt } from '../components/Quilt';
import { DOCK_HEIGHT, SelectionBar, SelectionDock, type useSelection } from '../components/Selection';
import { patchDecade, patchName, patchOf, patchSort, quiltLines, quiltOf, type Patch } from '../model/quilt';
import { decadeOf, whenOf } from '../model/time';
import type { RootStackParamList } from '../navigation';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { useViewSettings } from '../state/viewSettings';
import { C, NEUTRAL, sans, serif, tintOf } from '../theme';
import { Avatar, Button, ErrorText, IconButton, LinkText, Muted, Row, Segments, Sheet, Toggle } from '../ui';

const FULL = 116;
const SLIM = 52;
const KINDS: { kind: string; label: string; icon: IconName }[] = [
  { kind: 'all', label: 'Everything', icon: 'lib' },
  { kind: 'image', label: 'Photos', icon: 'photo' },
  { kind: 'video', label: 'Videos', icon: 'video' },
  { kind: 'audio', label: 'Recordings', icon: 'mic' },
  { kind: 'document', label: 'Documents', icon: 'doc' },
];

export function LibraryTab({ jump, selection, notice, refreshing, onRefresh }: {
  jump?: { sort: number | null; at: number };
  selection: ReturnType<typeof useSelection>;
  notice: { kind: 'offline' | 'error'; text: string; repair?: boolean } | null;
  refreshing: boolean; onRefresh: () => void;
}) {
  const navigation = useNavigation<NativeStackNavigationProp<RootStackParamList>>();
  const insets = useSafeAreaInsets();
  const { width } = useWindowDimensions();
  const app = useAppState();
  const archive = useArchive();
  const view = useViewSettings();
  const [mine, setMine] = useState(false);
  const [kind, setKind] = useState('all');
  const [noCode, setNoCode] = useState(false);
  const [filters, setFilters] = useState(false);
  const [years, setYears] = useState(false);
  const [now, setNow] = useState<Memory | null>(null);
  const overview = useRef<OverviewHandle>(null);
  const { chosen, setChosen, stop, start } = selection;

  const scope = useMemo(() => (mine ? archive.library.filter(archive.mine) : archive.library), [archive, mine]);
  const memories = useMemo(() => scope.filter((m) => (kind === 'all' || m.kind === kind) && (!noCode || !archive.hasCode(m.id))), [scope, kind, noCode, archive]);

  // Folding: transform only.
  const [fold] = useState(() => new Animated.Value(0));
  const folded = useRef(false);
  const setFolded = useCallback((to: boolean) => {
    if (folded.current === to) return;
    folded.current = to;
    Animated.timing(fold, { toValue: to ? 1 : 0, duration: 240, useNativeDriver: true }).start();
  }, [fold]);
  const lastY = useRef(0);
  const onScrollY = useCallback((y: number) => {
    if (y < 60) setFolded(false);
    else if (Math.abs(y - lastY.current) > 6) setFolded(y > lastY.current);
    if (Math.abs(y - lastY.current) > 6) lastY.current = y;
  }, [setFolded]);

  useEffect(() => {
    if (!jump) return;
    setMine(false);
    setKind('all');
    setNoCode(false);
    // After the filters are off and the list is laid out.
    const t = setTimeout(() => { overview.current?.jumpTo(jump.sort); setFolded(true); }, 60);
    return () => clearTimeout(t);
  }, [jump, setFolded]);

  const filterName = [kind === 'all' ? '' : KINDS.find((k) => k.kind === kind)!.label, noCode ? 'No code' : ''].filter(Boolean).join(', ');
  const top = FULL + insets.top;
  const layout = view.layouts.library;
  const [year, rest] = now ? whenOf(now) : ['', ''];
  const t = tintOf(now ? decadeOf(now) : 'x');

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <Overview ref={overview} memories={memories} layout={layout} columns={view.columns(layout)} onColumns={(n) => view.setColumns(layout, n)}
        onOpen={(m) => navigation.navigate('Memory', { memoryId: m.id })} chosen={chosen} onChoose={setChosen}
        headings top={top} fold={SLIM + insets.top} bottom={chosen ? 110 : 24} covered={chosen ? DOCK_HEIGHT + insets.bottom : 0} onScrollY={onScrollY} onCurrent={setNow} refreshing={refreshing} onRefresh={onRefresh}
        header={notice && (
          <View style={{ padding: 14, backgroundColor: C.card, gap: 6 }}>
            {notice.kind === 'offline' ? <Muted>{notice.text}</Muted> : <ErrorText>{notice.text}</ErrorText>}
            {notice.repair && <Button small title="Pair again" onPress={() => navigation.navigate('Pair')} />}
          </View>
        )}
        empty={archive.library.length === 0 ? (
          refreshing || notice ? null : (
            <>
              <Text style={[serif(21), { textAlign: 'center' }]}>Nothing here yet</Text>
              <Muted center>Add the first memory: a photo, a voice, an old letter.</Muted>
              <Button title="Add a memory" icon="plus" onPress={() => navigation.navigate('Capture')} />
            </>
          )
        ) : (
          <>
            <Muted center>Nothing matches.</Muted>
            <LinkText center title="Show everything again" onPress={() => { setMine(false); setKind('all'); setNoCode(false); }} />
          </>
        )} />

      <Animated.View pointerEvents="box-none" style={[styles.bar, { height: top, paddingTop: insets.top, transform: [{ translateY: fold.interpolate({ inputRange: [0, 1], outputRange: [0, -top] }) }] }]}>
        <View style={styles.line}>
          <Text style={serif(27, 1.1)} accessibilityRole="header">Memories</Text>
          <Pressable accessibilityRole="search" accessibilityLabel="Search" onPress={() => navigation.navigate('Find')} style={styles.search}>
            <Icon name="search" size={20} color={C.ink2} />
            <Text style={[sans(14.5), { color: C.ink2, flexShrink: 1 }]} numberOfLines={1}>{width < 400 ? '' : 'Search '}<Text style={{ fontWeight: '600' }}>{memories.length}</Text></Text>
          </Pressable>
          <Button small kind="secondary" title="Select" onPress={start} />
          {app.member && (
            <Pressable accessibilityRole="button" accessibilityLabel="You and your server" onPress={() => navigation.navigate('Server')} hitSlop={8}>
              <Avatar handle={app.member.handle} name={app.member.display_name} size={34} />
            </Pressable>
          )}
        </View>
        <View style={styles.line}>
          <Segments label="Whose memories" value={mine ? 'mine' : 'all'} onChange={(v) => setMine(v === 'mine')} options={[{ value: 'all', label: 'Everyone’s' }, { value: 'mine', label: 'Mine' }]} />
          <Pressable accessibilityRole="button" accessibilityLabel={`Show only some${filterName ? `, now ${filterName}` : ''}`} onPress={() => setFilters(true)} style={[styles.filter, filterName !== '' && { backgroundColor: C.plum }]}>
            <Icon name="filter" size={19} color={filterName ? C.onPlum : C.ink2} />
            {filterName !== '' && <Text style={[sans(14, '600'), { color: C.onPlum, flexShrink: 1 }]} numberOfLines={1}>{filterName}</Text>}
          </Pressable>
          <View style={{ flex: 1 }} />
          <LayoutSwitch place="library" />
        </View>
      </Animated.View>

      <Animated.View style={[styles.slim, { height: SLIM + insets.top, paddingTop: insets.top, transform: [{ translateY: fold.interpolate({ inputRange: [0, 1], outputRange: [-(SLIM + insets.top), 0] }) }] }]}>
        <IconButton name="search" label="Search" onPress={() => navigation.navigate('Find')} />
        <Pressable accessibilityRole="button" accessibilityLabel={`${year === '?' ? 'No date' : year}. Go to another year`} onPress={() => setYears(true)} style={[styles.year, { backgroundColor: t.patch }]}>
          <Text style={[serif(year === '?' ? 17 : 22, 1.1), { color: t.deep }]}>{year === '?' ? 'No date yet' : year}</Text>
          {rest !== '' && year !== '?' && !/^(around|some time)$/.test(rest) && <Text style={[sans(14, '600'), { color: t.deep }]}>{rest}</Text>}
          <Icon name="down" size={17} color={t.deep} />
        </Pressable>
        <View style={{ flex: 1 }} />
        <LayoutSwitch place="library" />
      </Animated.View>

      {chosen && <SelectionBar count={chosen.size} onStop={stop} />}
      {chosen && <View style={styles.dock}><SelectionDock chosen={chosen} onDone={stop} /></View>}

      {filters && (
        <Sheet onClose={() => setFilters(false)}>
          <Text style={[serif(23), { marginBottom: 6 }]} accessibilityRole="header">Show</Text>
          {KINDS.map((k) => (
            <Row key={k.kind} title={k.label} icon={k.icon} note={String(k.kind === 'all' ? scope.length : scope.filter((m) => m.kind === k.kind).length)} checked={kind === k.kind} onPress={() => { setKind(k.kind); setFilters(false); }} />
          ))}
          {archive.has('labels') && <Toggle title="Only those without a QR code" value={noCode} onChange={setNoCode} />}
        </Sheet>
      )}
      {years && <YearSheet memories={memories} here={now} onClose={() => setYears(false)} onPick={(p) => { setYears(false); overview.current?.jumpTo(patchSort(p)); setFolded(true); }} />}
    </View>
  );
}

function YearSheet({ memories, here, onClose, onPick }: { memories: Memory[]; here: Memory | null; onClose: () => void; onPick: (p: Patch) => void }) {
  const at = here ? patchOf(here) : undefined;
  const [over, setOver] = useState<Patch | null>(at ?? null);
  const counts = useMemo(() => {
    const c = new Map<Patch, number>();
    for (const m of memories) c.set(patchOf(m), (c.get(patchOf(m)) ?? 0) + 1);
    return c;
  }, [memories]);
  const rows = useMemo(() => quiltLines(quiltOf(memories, new Date().getFullYear())), [memories]);
  const n = over === null ? 0 : (counts.get(over) ?? 0);
  const t = tintOf(over === null ? 'x' : patchDecade(over));
  return (
    <Sheet onClose={onClose} scroll={false}>
      <View style={{ paddingHorizontal: 12, gap: 10 }}>
        <View style={{ flexDirection: 'row', alignItems: 'baseline', gap: 10, paddingHorizontal: 6 }}>
          <Text style={[serif(32, 1.1), { color: t.deep }]}>{over === null ? 'All years' : patchName(over)}</Text>
          <Text style={[sans(14.5, '600'), { color: C.ink2 }]}>{over === at ? 'You are here' : n > 0 ? `${n} ${n === 1 ? 'memory' : 'memories'}` : 'Nothing yet'}</Text>
        </View>
        <Quilt memories={memories} current={over} here={at} onOver={setOver} onPick={onPick} height={rows * 50} />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  bar: { position: 'absolute', left: 0, right: 0, top: 0, backgroundColor: NEUTRAL.wash, borderBottomWidth: 1, borderBottomColor: C.line, paddingHorizontal: 12 },
  line: { flexDirection: 'row', alignItems: 'center', gap: 8, height: 56 },
  search: { flex: 1, minWidth: 0, height: 44, borderRadius: 14, borderWidth: 1, borderColor: C.line, backgroundColor: C.card, flexDirection: 'row', alignItems: 'center', gap: 6, paddingHorizontal: 10 },
  filter: { minWidth: 50, height: 50, borderRadius: 14, backgroundColor: C.soft, flexDirection: 'row', alignItems: 'center', justifyContent: 'center', gap: 6, paddingHorizontal: 11, maxWidth: 120 },
  slim: { position: 'absolute', left: 0, right: 0, top: 0, backgroundColor: NEUTRAL.wash, borderBottomWidth: 1, borderBottomColor: C.line, flexDirection: 'row', alignItems: 'center', gap: 4, paddingLeft: 4, paddingRight: 12 },
  year: { height: 42, borderRadius: 13, paddingHorizontal: 11, flexDirection: 'row', alignItems: 'center', gap: 7 },
  dock: { position: 'absolute', left: 0, right: 0, bottom: 0 },
});
