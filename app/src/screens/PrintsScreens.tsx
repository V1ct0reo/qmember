// What was printed: right after a sheet, and all earlier ones.

import { Pressable, ScrollView, Text, View } from 'react-native';

import type { Print } from '../api';
import { Icon } from '../components/Icon';
import { Thumb } from '../components/Media';
import { useLabelActions } from '../labels/LabelActions';
import { dayText } from '../model/time';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { useArchive, type Archive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Button, Muted, TopBar } from '../ui';
import { useTargetWords } from './SheetScreen';

const shelvesOf = (p: Print, archive: Archive) => [...new Set(p.items.flatMap((i) => (i.shelf_id ? (archive.albumById.get(i.shelf_id)?.title ?? []) : [])))];
const labels = (n: number) => `${n} ${n === 1 ? 'label' : 'labels'}`;

function Strip({ print, max, open }: { print: Print; max: number; open: (t: Print['items'][number]['target']) => void }) {
  const archive = useArchive();
  const wordsOf = useTargetWords();
  const show = print.items.slice(0, print.items.length > max ? max - 1 : max);
  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 6 }}>
      {show.map((i) => {
        const w = wordsOf(i.target);
        return (
          <Pressable key={i.target.id} accessibilityRole="button" accessibilityLabel={i.title ?? w.title} onPress={() => open(i.target)}>
            {w.memory ? <Thumb memory={w.memory} uri={archive.url(w.memory, 'thumb')} size={46} radius={11} /> : <View style={{ width: 46, height: 46, borderRadius: 11, backgroundColor: NEUTRAL.patch }} />}
          </Pressable>
        );
      })}
      {print.items.length > max && <View style={{ width: 46, height: 46, borderRadius: 11, backgroundColor: C.soft, alignItems: 'center', justifyContent: 'center' }}><Text style={sans(14, '700')}>+{print.items.length - max + 1}</Text></View>}
    </View>
  );
}

export function PrintedScreen({ route, navigation }: ScreenProps<'Printed'>) {
  const { prints } = useAppState();
  const archive = useArchive();
  const { printAgain } = useLabelActions();
  const print = prints.find((p) => p.id === route.params.printId);
  const home = () => navigation.popTo('Home', { tab: 'codes' });
  if (!print) return <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}><TopBar onBack={home} /></View>;
  const shelves = shelvesOf(print, archive);
  const n = print.items.length;
  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar onBack={home} />
      <ScrollView contentContainerStyle={{ padding: 20, gap: 16, alignItems: 'stretch' }}>
        <View style={{ alignItems: 'center', gap: 8 }}>
          <View style={{ width: 68, height: 68, borderRadius: 24, backgroundColor: C.ok, alignItems: 'center', justifyContent: 'center' }}><Icon name="check" size={34} color="#fff" /></View>
          <Text style={[serif(32), { textAlign: 'center' }]} accessibilityRole="header">{labels(n)} printed</Text>
          {shelves.length > 0 && <Muted center>For {shelves.map((s) => `“${s}”`).join(' and ')}.</Muted>}
          {print.note && <Muted center>“{print.note}”</Muted>}
        </View>
        <View style={{ alignItems: 'center' }}><Strip print={print} max={18} open={(t) => (t.scope === 'group' ? navigation.push('Album', { albumId: t.id }) : navigation.push('Memory', { memoryId: t.id }))} /></View>
        <Muted center>{n === 1 ? 'It has a code now, and says' : 'They all have a code now, and say'} when it was printed. The sheet is empty again.</Muted>
        <Button title="Done" onPress={home} />
        <Button title="Didn’t come out right? Print again" icon="print" kind="secondary" onPress={() => printAgain(print)} />
      </ScrollView>
    </View>
  );
}

export function PrintsScreen({ navigation }: ScreenProps<'Prints'>) {
  const { prints } = useAppState();
  const archive = useArchive();
  const { printAgain } = useLabelActions();
  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title="Earlier prints" onBack={() => navigation.goBack()} />
      <ScrollView contentContainerStyle={{ padding: 14, gap: 12, paddingBottom: 40 }}>
        {prints.length === 0 && <Muted center>{'\n'}Nothing has been printed yet.</Muted>}
        {prints.map((p) => {
          const shelves = shelvesOf(p, archive);
          return (
            <View key={p.id} style={{ backgroundColor: C.card, borderRadius: 18, borderWidth: 1, borderColor: C.line, padding: 14, gap: 10 }}>
              <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
                <View style={{ flex: 1 }}>
                  <Text style={serif(18)}>{dayText(p.printed_at)}</Text>
                  <Text style={[sans(13.5), { color: C.ink2 }]}>{[labels(p.items.length), shelves.length > 0 ? `for ${shelves.join(', ')}` : '', `by ${archive.person(p.printed_by)}`].filter(Boolean).join(' · ')}</Text>
                </View>
                <Button small kind="secondary" title="Print again" onPress={() => printAgain(p)} />
              </View>
              {p.note && <Text style={sans(15)}>“{p.note}”</Text>}
              <Strip print={p} max={6} open={(t) => (t.scope === 'group' ? navigation.push('Album', { albumId: t.id }) : navigation.push('Memory', { memoryId: t.id }))} />
            </View>
          );
        })}
      </ScrollView>
    </View>
  );
}
