// "Who and what is in it?": people and tags in one field, by typing (ADR 0025). It works on a
// copy; only Done writes it down.

import { useMemo, useRef, useState, type ComponentRef } from 'react';
import { Pressable, StyleSheet, Text, TextInput, View } from 'react-native';

import type { Memory } from '../api';
import { Icon } from '../components/Icon';
import { keyOf, often, plain, suggest, type Known } from '../model/find';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Button, Caption, ErrorText, Row, Sheet } from '../ui';

type Entry = Pick<Known, 'type' | 'name'>;

export function PeopleTagsSheet({ start, onClose, onDone, busy, error }: {
  start: Pick<Memory, 'people' | 'tags'>; onClose: () => void; onDone: (v: { people: string[]; tags: string[] }) => void; busy: boolean; error: string | null;
}) {
  const archive = useArchive();
  const [chosen, setChosen] = useState<Entry[]>(() => [...(start.people ?? []).map((name) => ({ type: 'person' as const, name })), ...(start.tags ?? []).map((name) => ({ type: 'tag' as const, name }))]);
  const [text, setText] = useState('');
  const input = useRef<ComponentRef<typeof TextInput>>(null);
  const keys = useMemo(() => new Set(chosen.map(keyOf)), [chosen]);
  const typed = text.trim();
  const rows = typed ? suggest(typed, archive.known, keys) : often(keys, archive.library, archive.known);
  const exact = archive.known.some((k) => plain(k.name) === plain(typed)) || chosen.some((k) => plain(k.name) === plain(typed));

  const add = (e: Entry) => {
    setChosen((c) => [...c, e.type === 'tag' ? { ...e, name: e.name.toLowerCase() } : e]);
    setText('');
    input.current?.focus();
  };
  return (
    <Sheet onClose={onClose}>
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10, marginBottom: 12 }}>
        <Text style={[serif(22), { flex: 1 }]} accessibilityRole="header">Who and what is in it?</Text>
        <Button small title="Done" busy={busy} onPress={() => onDone({ people: chosen.filter((c) => c.type === 'person').map((c) => c.name), tags: chosen.filter((c) => c.type === 'tag').map((c) => c.name) })} />
      </View>
      <View style={styles.field}>
        {chosen.map((c) => (
          <Pressable key={keyOf(c)} accessibilityRole="button" accessibilityLabel={`Remove ${c.name}`} onPress={() => setChosen((list) => list.filter((x) => keyOf(x) !== keyOf(c)))} style={styles.token}>
            <Text style={sans(15, '600')}>{c.type === 'tag' ? '#' : ''}{c.name}</Text><Icon name="x" size={13} />
          </Pressable>
        ))}
        <TextInput ref={input} autoFocus value={text} onChangeText={setText} placeholder="A name or a word" placeholderTextColor={C.ink2} autoCorrect={false} submitBehavior="submit" returnKeyType="next" accessibilityLabel="A name or a word"
          onSubmitEditing={() => { if (typed && rows[0]) add(rows[0]); }}
          onKeyPress={(e) => { if (e.nativeEvent.key === 'Backspace' && text === '') setChosen((c) => c.slice(0, -1)); }} style={styles.input} />
      </View>
      <View style={{ marginTop: 14 }}>
        <Caption>{typed ? (rows.length > 0 ? 'Tap one, or press Enter for the first' : 'Nobody and nothing by that name yet') : rows.length > 0 ? (chosen.length > 0 ? 'Often together' : 'Often in it') : 'Start typing'}</Caption>
        {rows.map((k) => <Row key={keyOf(k)} icon={k.type === 'person' ? 'people' : 'tag'} title={k.name} note={`in ${k.count}`} onPress={() => add(k)} />)}
        {typed !== '' && !exact && (
          <>
            <Row icon="plus" title={`“${typed}” is a new person`} onPress={() => add({ type: 'person', name: typed })} />
            <Row icon="plus" title={`“${typed.toLowerCase()}” is a new word`} last onPress={() => add({ type: 'tag', name: typed })} />
          </>
        )}
      </View>
      {error !== null && <ErrorText>{error}</ErrorText>}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  field: { flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', gap: 6, padding: 7, minHeight: 56, borderRadius: 16, borderWidth: 1.5, borderColor: C.ink },
  token: { flexDirection: 'row', alignItems: 'center', gap: 6, height: 40, paddingHorizontal: 11, borderRadius: 12, backgroundColor: NEUTRAL.patch },
  input: { flexGrow: 1, minWidth: 130, height: 44, fontFamily: 'Figtree', fontWeight: '600', fontSize: 16.5, color: C.ink, paddingVertical: 0, paddingHorizontal: 6 },
});
