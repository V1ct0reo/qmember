// QR codes: the sheet in progress, and every memory as a small tile. Those with a code step
// back, so the others stand out. Here a tap chooses right away.

import { useNavigation } from '@react-navigation/native';
import type { NativeStackNavigationProp } from '@react-navigation/native-stack';
import { useMemo, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Icon } from '../components/Icon';
import { Overview } from '../components/Overview';
import { A4 } from '../labels/LabelView';
import { TestCodesNote } from '../labels/LabelActions';
import { useRendered } from '../labels/useRendered';
import { lastLook, pagesOf, perPage, roomText } from '../model/sheet';
import type { RootStackParamList } from '../navigation';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { useViewSettings } from '../state/viewSettings';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Button, Muted, Segments } from '../ui';

const NONE: ReadonlySet<string> = new Set();

export function CodesTab({ chosen, onChoose }: { chosen: Set<string> | null; onChoose: (s: Set<string> | null) => void }) {
  const navigation = useNavigation<NativeStackNavigationProp<RootStackParamList>>();
  const insets = useSafeAreaInsets();
  const archive = useArchive();
  const view = useViewSettings();
  const { sheet } = useAppState();
  const [without, setWithout] = useState(false);
  const missing = useMemo(() => archive.library.filter((m) => !archive.hasCode(m.id)), [archive]);
  const onSheet = useMemo(() => new Set(sheet.items.map((i) => i.target.id)), [sheet.items]);
  const from = (pagesOf(sheet) - 1) * perPage(sheet.format);
  const look = sheet.look ?? lastLook(sheet);
  const { labels } = useRendered(sheet.items.slice(from).map((i) => ({ target: i.target, title: i.title, line: i.line, format: sheet.format, look })));
  const n = sheet.items.length;

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash, paddingTop: insets.top }}>
      <View style={{ height: 60, flexDirection: 'row', alignItems: 'center', paddingHorizontal: 16 }}>
        <Text style={[serif(27, 1.1), { flex: 1 }]} accessibilityRole="header">QR codes</Text>
        <Button small kind="secondary" title="Earlier prints" onPress={() => navigation.navigate('Prints')} />
      </View>
      <View style={{ flex: 1 }}>
        <Overview memories={without ? missing : archive.library} layout="mini" columns={view.columns('mini')} onColumns={(c) => view.setColumns('mini', c)} onOpen={(m) => onChoose(new Set([m.id]))}
          chosen={chosen ?? NONE} onChoose={(s) => onChoose(s.size > 0 ? s : null)} onSheet={onSheet} bottom={24} empty="Every memory has a code."
          header={
            <View style={{ paddingHorizontal: 14, gap: 10, paddingBottom: 10 }}>
              <Pressable accessibilityRole="button" disabled={n === 0} onPress={() => navigation.navigate('Sheet')} style={styles.card}>
                {n > 0 ? <A4 labels={labels} format={sheet.format} width={74} /> : <View style={styles.blank} />}
                <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
                  <Text style={serif(20)}>{n > 0 ? 'The sheet' : 'The sheet is empty'}</Text>
                  <Text style={[sans(13.5), { color: C.ink2 }]}>{n > 0 ? `${n} ${n === 1 ? 'label' : 'labels'}, ${roomText(sheet)}` : 'Tap the memories that should get a code. They wait here until you print.'}</Text>
                  {n > 0 && <Text style={[sans(14, '700'), { color: C.plum }]}>Look at it or print it</Text>}
                </View>
                {n > 0 && <Icon name="next" size={20} color={C.plum} />}
              </Pressable>
              <TestCodesNote />
              <Segments label="Which memories" value={without ? 'without' : 'all'} onChange={(v) => setWithout(v === 'without')}
                options={[{ value: 'all', label: 'All' }, { value: 'without', label: `Without a code  ${missing.length}` }]} />
              <Muted>Hold one and drag to choose several.</Muted>
            </View>
          } />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  card: { flexDirection: 'row', alignItems: 'center', gap: 14, padding: 12, borderRadius: 20, backgroundColor: C.card, borderWidth: 1, borderColor: C.line },
  blank: { width: 52, height: 74, backgroundColor: '#fff', borderWidth: 1, borderStyle: 'dashed', borderColor: C.ink3 },
});
