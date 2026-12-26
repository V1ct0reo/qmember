// The four tabs and the plus. The library stays mounted, so it keeps its place.

import { useFocusEffect, useIsFocused } from '@react-navigation/native';
import { useCallback, useEffect, useState } from 'react';
import { ActivityIndicator, AppState, BackHandler, Pressable, StyleSheet, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Icon } from '../components/Icon';
import type { IconName } from '../components/iconPaths';
import { SelectionBar, SelectionDock, useSelection } from '../components/Selection';
import type { ScreenProps, Tab } from '../navigation';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Body, Button, LinkText, Screen } from '../ui';
import { AlbumsTab } from './AlbumsTab';
import { CodesTab } from './CodesTab';
import { libraryNotice } from './libraryNotice';
import { LibraryTab } from './LibraryTab';
import { YearsTab } from './YearsTab';

const TABS: { tab: Tab; label: string; icon: IconName }[] = [
  { tab: 'library', label: 'Memories', icon: 'lib' },
  { tab: 'years', label: 'Years', icon: 'quilt' },
  { tab: 'albums', label: 'Albums', icon: 'album' },
  { tab: 'codes', label: 'QR codes', icon: 'qr' },
];

export function HomeScreen({ navigation, route }: ScreenProps<'Home'>) {
  const app = useAppState();
  const archive = useArchive();
  const insets = useSafeAreaInsets();
  const focused = useIsFocused();
  const [tab, setTab] = useState<Tab>('library');
  const [seen, setSeen] = useState<ReadonlySet<Tab>>(new Set(['library']));
  const [refreshing, setRefreshing] = useState(false);
  const [failure, setFailure] = useState<{ error: unknown } | null>(null);
  const library = useSelection();
  const [forCodes, setForCodes] = useState<Set<string> | null>(null);

  const open = useCallback((t: Tab) => {
    setTab(t);
    setSeen((s) => (s.has(t) ? s : new Set([...s, t])));
  }, []);
  useEffect(() => {
    if (route.params?.tab) open(route.params.tab);
  }, [route.params, open]);

  const { refresh, client, pairing } = app;
  const load = useCallback(async (visible: boolean) => {
    if (client === null || pairing === null) return;
    if (visible) setRefreshing(true);
    try {
      await refresh();
      setFailure(null);
    } catch (e) {
      // Unreachable: keep the last list and say so (a queued state, api.md §1.2). 401: pause
      // and prompt re-pairing; keep everything local (api.md §2.3).
      setFailure({ error: e });
    } finally {
      setRefreshing(false);
    }
  }, [client, pairing, refresh]);
  useFocusEffect(useCallback(() => { void load(false); }, [load]));
  // Coming back from another app: what was shared from there has arrived meanwhile.
  useEffect(() => {
    if (!focused) return;
    const sub = AppState.addEventListener('change', (state) => { if (state === 'active') void load(false); });
    return () => sub.remove();
  }, [focused, load]);

  // Back: from another tab to the library first, then out of the app.
  useEffect(() => {
    if (!focused || (tab === 'library' && forCodes === null)) return;
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      if (tab === 'codes' && forCodes !== null) setForCodes(null);
      else open('library');
      return true;
    });
    return () => sub.remove();
  }, [focused, tab, forCodes, open]);

  if (app.loading) return <View style={styles.center}><ActivityIndicator color={C.plum} /></View>;

  if (app.serverOrigin === null || app.pairing === null) {
    const paired = app.serverOrigin !== null;
    return (
      <View style={{ flex: 1, backgroundColor: NEUTRAL.wash, paddingTop: insets.top + 40 }}>
        <Screen>
          <Text style={serif(32)}>{paired ? 'One more step' : 'Welcome'}</Text>
          <Body>{paired
            ? 'This phone isn’t connected to your family’s archive yet. If you got an invite link, open it on this phone, or paste it on the next screen.'
            : 'Qmember keeps your family’s photos, voices, films and letters at home. Got an invite link? Open it on this phone, or paste it here.'}</Body>
          <Button title={paired ? 'Connect this phone' : 'Paste an invite link'} icon="link" onPress={() => navigation.navigate('Pair')} />
          <LinkText title={paired ? 'Change the server address' : 'Enter a server address'} onPress={() => navigation.navigate('Server')} />
        </Screen>
      </View>
    );
  }

  const notice = failure === null ? null : libraryNotice(failure.error, app.memories.length > 0);
  const choosing = tab === 'library' ? library.chosen !== null : tab === 'codes' && forCodes !== null;
  const tabs = TABS.filter((t) => (t.tab === 'albums' ? app.health === null || archive.has('albums') : t.tab === 'codes' ? archive.has('labels') : true));
  const button = (t: (typeof TABS)[number]) => {
    const on = tab === t.tab;
    const n = t.tab === 'codes' ? app.sheet.items.length : 0;
    return (
      <Pressable key={t.tab} accessibilityRole="tab" accessibilityState={{ selected: on }} accessibilityLabel={n > 0 ? `${t.label}, ${n} on the sheet` : t.label} onPress={() => open(t.tab)} style={styles.tab}>
        <View style={styles.tabIcon}>
          {/* Mounted when needed: a background that is switched on later loses its round corners. */}
          {on && <View style={[StyleSheet.absoluteFill, { borderRadius: 12, backgroundColor: NEUTRAL.patch }]} />}
          <Icon name={t.icon} size={23} color={on ? C.ink : C.ink2} />
          {n > 0 && <View style={styles.badge}><Text style={[sans(12, '700', 1.2), { color: C.onPlum }]} allowFontScaling={false}>{n}</Text></View>}
        </View>
        <Text style={[sans(12, '600', 1.2), { color: on ? C.ink : C.ink2 }]} numberOfLines={1} maxFontSizeMultiplier={1.2}>{t.label}</Text>
      </Pressable>
    );
  };
  const half = Math.ceil(tabs.length / 2);

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <View style={{ flex: 1 }}>
        <View style={[StyleSheet.absoluteFill, tab !== 'library' && { display: 'none' }]}>
          <LibraryTab jump={route.params?.jump} selection={library} notice={notice} refreshing={refreshing} onRefresh={() => void load(true)} />
        </View>
        {tab === 'years' && <YearsTab />}
        {tab === 'albums' && <AlbumsTab />}
        {seen.has('codes') && <View style={[StyleSheet.absoluteFill, tab !== 'codes' && { display: 'none' }]}><CodesTab chosen={forCodes} onChoose={setForCodes} /></View>}
      </View>
      {tab === 'codes' && forCodes !== null && <SelectionBar count={forCodes.size} onStop={() => setForCodes(null)} />}
      {tab === 'codes' && forCodes !== null ? <SelectionDock chosen={forCodes} codesOnly onDone={() => setForCodes(null)} /> : !choosing && (
        <View style={[styles.nav, { height: 68 + insets.bottom, paddingBottom: insets.bottom }]} accessibilityRole="tablist">
          {tabs.slice(0, half).map(button)}
          <Pressable accessibilityRole="button" accessibilityLabel="Add a memory" onPress={() => navigation.navigate('Capture')} style={({ pressed }) => [styles.add, pressed && { opacity: 0.8 }]}><Icon name="plus" size={26} color={C.onPlum} /></Pressable>
          {tabs.slice(half).map(button)}
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  center: { flex: 1, alignItems: 'center', justifyContent: 'center', backgroundColor: NEUTRAL.wash },
  nav: { flexDirection: 'row', alignItems: 'center', backgroundColor: C.card, borderTopWidth: 1, borderTopColor: C.line, paddingHorizontal: 6 },
  tab: { flex: 1, height: 60, alignItems: 'center', justifyContent: 'center', gap: 2 },
  tabIcon: { width: 40, height: 31, borderRadius: 12, alignItems: 'center', justifyContent: 'center' },
  badge: { position: 'absolute', left: 33, top: -6, minWidth: 20, height: 20, paddingHorizontal: 5, borderRadius: 8, backgroundColor: C.plum, alignItems: 'center', justifyContent: 'center' },
  add: { width: 54, height: 54, borderRadius: 19, backgroundColor: C.plum, alignItems: 'center', justifyContent: 'center', marginHorizontal: 6 },
});
