// Albums: the shared ones, and the real ones on the shelf. Both are shared with people the same
// way (ADR 0025).

import { useNavigation } from '@react-navigation/native';
import type { NativeStackNavigationProp } from '@react-navigation/native-stack';
import { useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import type { Album, Memory } from '../api';
import { AlbumForm } from '../components/AlbumForm';
import { Media } from '../components/Media';
import { decadeOf, yearOf, type Decade } from '../model/time';
import type { RootStackParamList } from '../navigation';
import { albumMemoriesOf, useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif, tintOf } from '../theme';
import { Avatar, Button, Muted, Segments } from '../ui';

/** "1954 to 2019", or "" when no year is known. */
export function yearSpan(memories: readonly Memory[]): string {
  const years = memories.flatMap((m) => yearOf(m) ?? []);
  if (years.length === 0) return '';
  const a = Math.min(...years);
  const b = Math.max(...years);
  return a === b ? String(a) : `${a} to ${b}`;
}

/** The decade most of them are from. */
export function mainDecade(memories: readonly Memory[]): Decade {
  const c = new Map<Decade, number>();
  for (const m of memories) c.set(decadeOf(m), (c.get(decadeOf(m)) ?? 0) + 1);
  return [...c].sort((a, b) => b[1] - a[1])[0]?.[0] ?? 'x';
}

export const countText = (n: number) => `${n} ${n === 1 ? 'memory' : 'memories'}`;

function Mosaic({ memories }: { memories: Memory[] }) {
  const archive = useArchive();
  const pictures = memories.filter((m) => m.poster);
  const show = (pictures.length >= 3 ? pictures : memories).slice(0, 3);
  const cell = (m: Memory | undefined, style: object) => (
    <View style={[{ overflow: 'hidden', backgroundColor: NEUTRAL.patch }, style]}>{m && <Media memory={m} uri={archive.url(m, 'thumb')} badge={false} />}</View>
  );
  return (
    <View style={styles.mosaic}>
      {cell(show[0], { flex: 2 })}
      {show.length > 1 && <View style={{ flex: 1, gap: 3 }}>{cell(show[1], { flex: 1 })}{show.length > 2 && cell(show[2], { flex: 1 })}</View>}
    </View>
  );
}

export function AlbumsTab() {
  const navigation = useNavigation<NativeStackNavigationProp<RootStackParamList>>();
  const insets = useSafeAreaInsets();
  const archive = useArchive();
  const [part, setPart] = useState<'shared' | 'shelf'>('shared');
  const [making, setMaking] = useState(false);
  const shelves = archive.has('shelves');
  const list = part === 'shared' || !shelves ? archive.shared : archive.shelf;

  const card = (a: Album) => {
    const memories = albumMemoriesOf(a, archive.library);
    const t = tintOf(mainDecade(memories));
    const people = [a.owner, ...a.shared_with];
    const codes = memories.filter((m) => archive.hasCode(m.id)).length;
    return (
      <Pressable key={a.id} accessibilityRole="button" onPress={() => navigation.navigate('Album', { albumId: a.id })} style={({ pressed }) => [styles.card, a.shelf && { borderLeftWidth: 9, borderLeftColor: t.mid }, pressed && { opacity: 0.8 }]}>
        <Mosaic memories={memories} />
        <View style={{ flex: 1, justifyContent: 'center', gap: 4, minWidth: 0 }}>
          <Text style={serif(19, 1.15)} numberOfLines={2}>{a.title}</Text>
          <Text style={[sans(13, '600'), { color: t.deep }]}>{[countText(memories.length), a.shelf ? (codes > 0 ? `${codes} with a code` : '') : yearSpan(memories)].filter(Boolean).join(' · ')}</Text>
          {a.shelf && a.description ? <Text style={[sans(13), { color: C.ink2 }]} numberOfLines={2}>{a.description}</Text> : null}
          {(!a.shelf || people.length > 1) && (
            <View style={{ flexDirection: 'row' }} accessibilityLabel={people.map(archive.personName).join(', ')}>
              {people.slice(0, 5).map((h, i) => <View key={h} style={i > 0 && { marginLeft: -6 }}><Avatar handle={h} name={archive.personName(h)} ring={C.card} /></View>)}
              {people.length > 5 && <Text style={[sans(12.5), { color: C.ink2, marginLeft: 6, alignSelf: 'center' }]}>+{people.length - 5}</Text>}
            </View>
          )}
        </View>
      </Pressable>
    );
  };

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash, paddingTop: insets.top }}>
      <View style={{ height: 60, flexDirection: 'row', alignItems: 'center', paddingHorizontal: 16 }}>
        <Text style={[serif(27, 1.1), { flex: 1 }]} accessibilityRole="header">Albums</Text>
        <Button small kind="secondary" icon="plus" title="New" onPress={() => setMaking(true)} />
      </View>
      {shelves && (
        <View style={{ paddingHorizontal: 14, paddingBottom: 8 }}>
          <Segments wide label="Which albums" value={part} onChange={setPart} options={[{ value: 'shared', label: 'Shared' }, { value: 'shelf', label: 'On the shelf' }]} />
        </View>
      )}
      <ScrollView contentContainerStyle={{ paddingHorizontal: 14, paddingTop: 6, paddingBottom: 30, gap: 12 }}>
        {part === 'shelf' && <Muted>The real ones, at home. So you can look something up without pulling the album out.</Muted>}
        {list.map(card)}
        {list.length === 0 && (
          <View style={{ paddingVertical: 40, gap: 14, alignItems: 'center' }}>
            <Text style={serif(21)}>{part === 'shelf' ? 'Nothing on the shelf yet' : 'No albums yet'}</Text>
            <Muted center>{part === 'shelf' ? 'Put a real album here and note what is in it.' : 'An album is a small selection you share with some of the family. Everyone in it can add to it.'}</Muted>
            <Button title={part === 'shelf' ? 'Put one on the shelf' : 'Make an album'} icon="plus" onPress={() => setMaking(true)} />
          </View>
        )}
      </ScrollView>
      {making && <AlbumForm shelf={part === 'shelf' && shelves} onClose={() => setMaking(false)} onDone={(a) => { setMaking(false); navigation.navigate('Album', { albumId: a.id }); }} />}
    </View>
  );
}

const styles = StyleSheet.create({
  card: { flexDirection: 'row', gap: 12, padding: 7, borderRadius: 20, backgroundColor: C.card, borderWidth: 1, borderColor: C.line },
  mosaic: { width: 132, height: 104, borderRadius: 14, overflow: 'hidden', flexDirection: 'row', gap: 3 },
});
