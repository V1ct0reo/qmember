// The years that have memories. Sliding over the quilt shows each year on the card above; only
// the card takes the year's colour.

import { useNavigation } from '@react-navigation/native';
import type { NativeStackNavigationProp } from '@react-navigation/native-stack';
import { useMemo, useState } from 'react';
import { Pressable, ScrollView, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { displayTitle, type Memory } from '../api';
import { Thumb } from '../components/Media';
import { Quilt } from '../components/Quilt';
import { patchDecade, patchName, patchOf, patchSort, type Patch } from '../model/quilt';
import type { RootStackParamList } from '../navigation';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif, tintOf } from '../theme';
import { Button, Muted } from '../ui';

const WORDS: Record<string, [string, string]> = { image: ['photo', 'photos'], video: ['video', 'videos'], audio: ['recording', 'recordings'], document: ['document', 'documents'] };

export function YearsTab() {
  const navigation = useNavigation<NativeStackNavigationProp<RootStackParamList>>();
  const insets = useSafeAreaInsets();
  const archive = useArchive();
  const by = useMemo(() => {
    const map = new Map<Patch, Memory[]>();
    for (const m of archive.library) map.set(patchOf(m), [...(map.get(patchOf(m)) ?? []), m]);
    return map;
  }, [archive.library]);
  // The fullest year; without one, the fullest decade or the undated. Null only when there is nothing.
  const fullest = useMemo(() => [...by].sort(([p, a], [q, b]) => Number(typeof q === 'number') - Number(typeof p === 'number') || b.length - a.length)[0]?.[0] ?? null, [by]);
  const [picked, setPicked] = useState<Patch | null>(null);
  const patch = picked ?? fullest;
  const list = patch === null ? [] : (by.get(patch) ?? []);
  const t = tintOf(patch === null ? 'x' : patchDecade(patch));
  const kinds = Object.keys(WORDS).flatMap((k) => {
    const n = list.filter((m) => m.kind === k).length;
    return n > 0 ? [`${n} ${WORDS[k][n === 1 ? 0 : 1]}`] : [];
  }).join(', ');
  const dated = [...by.keys()].filter((p): p is number => typeof p === 'number');
  const [oldest, newest] = [Math.min(...dated), Math.max(...dated)];

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash, paddingTop: insets.top }}>
      <View style={{ height: 56, flexDirection: 'row', alignItems: 'baseline', gap: 10, paddingHorizontal: 16, paddingTop: 12 }}>
        <Text style={serif(27, 1.1)} accessibilityRole="header">Years</Text>
        {dated.length > 0 && <Text style={[sans(14), { color: C.ink2 }]}>{oldest === newest ? oldest : `${oldest} to ${newest}`}</Text>}
      </View>
      {patch === null ? <View style={{ padding: 24 }}><Muted center>Years appear here as soon as there are memories.</Muted></View> : (
        <>
          <View style={{ marginHorizontal: 12, marginBottom: 8, padding: 12, paddingRight: 0, borderRadius: 20, borderWidth: 1.5, borderColor: t.mid, backgroundColor: t.wash, minHeight: 142, gap: 10 }}>
            <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12, paddingRight: 12 }}>
              <Text style={[serif(patch === 'x' ? 26 : 38, 1.1), { color: t.deep }]}>{patchName(patch)}</Text>
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={sans(14.5, '600')}>{list.length === 0 ? 'Nothing from this year yet' : `${list.length} ${list.length === 1 ? 'memory' : 'memories'}`}</Text>
                {kinds !== '' && <Text style={[sans(12.5), { color: C.ink2 }]} numberOfLines={2}>{typeof patch === 'string' && patch !== 'x' ? 'some time in these years: ' : ''}{kinds}</Text>}
              </View>
              {list.length > 0 && <Button small title="Open" onPress={() => navigation.navigate('Home', { tab: 'library', jump: { sort: patchSort(patch), at: Date.now() } })} />}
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
            <Quilt memories={archive.library} current={patch} onOver={setPicked} />
          </View>
        </>
      )}
    </View>
  );
}
