// The time that has memories, as rows of decades, years, seasons or months. What the finger is on
// is shown on the card above; only the card takes the time's colour.

import { useNavigation } from '@react-navigation/native';
import type { NativeStackNavigationProp } from '@react-navigation/native-stack';
import { useMemo, useState } from 'react';
import { Pressable, ScrollView, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { displayTitle } from '../api';
import { Thumb } from '../components/Media';
import { Quilt, tintIn } from '../components/Quilt';
import { carry, fullestOf, inPatch, patchName, patchSort, patchUnit, patchVague, quiltOf, zoomBy, type Patch, type Zoom } from '../model/quilt';
import { yearOf } from '../model/time';
import type { RootStackParamList } from '../navigation';
import { useArchive } from '../state/useArchive';
import { useViewSettings } from '../state/viewSettings';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Button, Muted, Segments } from '../ui';

const STEPS: { value: Zoom; label: string }[] = [{ value: 'decades', label: 'Decades' }, { value: 'years', label: 'Years' }, { value: 'seasons', label: 'Seasons' }, { value: 'months', label: 'Months' }];

export function YearsTab() {
  const navigation = useNavigation<NativeStackNavigationProp<RootStackParamList>>();
  const insets = useSafeAreaInsets();
  const archive = useArchive();
  const { zoom, setZoom } = useViewSettings();
  const rows = useMemo(() => quiltOf(archive.library, zoom, new Date()), [archive.library, zoom]);
  const [picked, setPicked] = useState<Patch | null>(null);
  // What was picked may be gone: a changed date, a memory removed.
  const patch = picked !== null && inPatch(rows, picked) !== null ? picked : fullestOf(rows);
  const list = (patch !== null && inPatch(rows, patch)) || [];
  const t = tintIn(rows, patch);
  const [oldest, newest] = useMemo(() => {
    const years = archive.library.flatMap((m) => yearOf(m) ?? []);
    return years.length > 0 ? [years.reduce((a, b) => Math.min(a, b)), years.reduce((a, b) => Math.max(a, b))] : [null, null];
  }, [archive.library]);

  /** Another closeness, at the same time. */
  const go = (next: Zoom | null, at: Patch | null = patch) => {
    if (next === null || next === zoom) return;
    if (at !== null) setPicked(carry(at, inPatch(rows, at) ?? [], quiltOf(archive.library, next, new Date())));
    setZoom(next);
  };
  const note = patch === null ? '' : list.length === 0 ? `Nothing from this ${patchUnit(patch)} yet` : patchVague(patch);
  const name = patch === null ? '' : patchName(patch);

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash, paddingTop: insets.top }}>
      <View style={{ height: 56, flexDirection: 'row', alignItems: 'baseline', gap: 10, paddingHorizontal: 16, paddingTop: 12 }}>
        <Text style={serif(27, 1.1)} accessibilityRole="header">Years</Text>
        {oldest !== null && <Text style={[sans(14), { color: C.ink2 }]}>{oldest === newest ? oldest : `${oldest} to ${newest}`}</Text>}
      </View>
      {patch === null ? <View style={{ padding: 24 }}><Muted center>Years appear here as soon as there are memories.</Muted></View> : (
        <>
          <View style={{ paddingHorizontal: 12, paddingBottom: 8 }}>
            <Segments wide label="Rows of" value={zoom} onChange={(z) => go(z)} options={STEPS} />
          </View>
          <View style={{ marginHorizontal: 12, marginBottom: 8, padding: 12, paddingRight: 0, borderRadius: 20, borderWidth: 1.5, borderColor: t.mid, backgroundColor: t.wash, minHeight: 142, gap: 10 }}>
            <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12, paddingRight: 12 }}>
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={[serif(name.length > 5 ? 23 : 38, name.length > 5 ? 1.25 : 1.1), { color: t.deep }]}>{name}</Text>
                {note !== '' && <Text style={[sans(13), { color: C.ink2 }]} numberOfLines={1}>{note}</Text>}
              </View>
              {list.length > 0 && <Button small title="Open" onPress={() => navigation.navigate('Home', { tab: 'library', jump: { sort: patchSort(patch, list), at: Date.now() } })} />}
            </View>
            <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 6, paddingRight: 12 }}>
              {list.slice(0, 12).map((m) => (
                <Pressable key={m.id} accessibilityRole="button" accessibilityLabel={displayTitle(m)} onPress={() => navigation.navigate('Memory', { memoryId: m.id })}>
                  <Thumb memory={m} uri={archive.url(m, 'thumb')} size={56} radius={11} />
                </Pressable>
              ))}
            </ScrollView>
          </View>
          <View style={{ flex: 1, paddingHorizontal: 10, paddingBottom: 6 }}>
            <Quilt rows={rows} zoom={zoom} current={patch} onOver={setPicked} onZoom={(step, at) => go(zoomBy(zoom, step), at ?? patch)} />
          </View>
        </>
      )}
    </View>
  );
}
