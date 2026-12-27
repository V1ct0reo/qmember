// Search: words, names, years. It runs on the list the app already has.

import { useMemo, useRef, useState, type ComponentRef } from 'react';
import { Keyboard, StyleSheet, Text, TextInput, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Icon } from '../components/Icon';
import { LayoutSwitch } from '../components/LayoutSwitch';
import { Overview } from '../components/Overview';
import { DOCK_HEIGHT, SelectionBar, SelectionDock, useSelection } from '../components/Selection';
import { parseQuery, search, suggest } from '../model/find';
import type { ScreenProps } from '../navigation';
import { useArchive } from '../state/useArchive';
import { useViewSettings } from '../state/viewSettings';
import { C, NEUTRAL, sans } from '../theme';
import { IconButton, LinkText, Muted, Row, Segments } from '../ui';
import { ByMeaning } from '../ai/ByMeaning';

const KIND_NAMES: Record<string, string> = { image: 'photos', video: 'videos', audio: 'recordings', document: 'documents' };

export function FindScreen({ navigation }: ScreenProps<'Find'>) {
  const insets = useSafeAreaInsets();
  const archive = useArchive();
  const view = useViewSettings();
  const [text, setText] = useState('');
  const [typing, setTyping] = useState(false);
  const input = useRef<ComponentRef<typeof TextInput>>(null);
  // Back from a memory, the field has the focus but the keyboard isn't connected to it, and what
  // is typed would be lost. Taking the focus away and giving it back connects them.
  const clear = () => {
    setText('');
    input.current?.blur();
    setTimeout(() => input.current?.focus(), 80);
  };
  const [mine, setMine] = useState(false);
  const [meaning, setMeaning] = useState(false);
  const { chosen, setChosen, stop } = useSelection();

  const all = useMemo(() => search(text, archive.library, archive.names), [text, archive]);
  const found = useMemo(() => (mine ? all.filter(archive.mine) : all), [all, archive, mine]);
  const pool = mine ? archive.library.filter(archive.mine).length : archive.library.length;
  const q = parseQuery(text);
  const looking = [...[...q.kinds].map((k) => KIND_NAMES[k] ?? k), ...q.words.map((w) => `“${w}…”`)].join(' + ');
  const last = /(\S+)$/.exec(text)?.[1] ?? '';
  const ideas = !meaning && typing && last.length > 1 ? suggest(last, archive.known, new Set()).slice(0, 4) : [];
  const layout = view.layouts.find;
  const more = mine ? all.length - found.length : 0;

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <View style={[styles.head, { paddingTop: insets.top + 6 }]}>
        <View style={{ flexDirection: 'row', alignItems: 'center' }}>
          <IconButton name="back" label="Back" onPress={() => navigation.goBack()} />
          <View style={styles.field}>
            <Icon name="search" size={20} />
            <TextInput ref={input} autoFocus value={text} onChangeText={(v) => { setText(v); setTyping(true); }} onSubmitEditing={() => setTyping(false)} returnKeyType="search" autoCorrect={false}
              placeholder={meaning ? 'What can be seen in it' : 'A word, a name, a year'} placeholderTextColor={C.ink2} accessibilityLabel="Search" style={styles.input} />
            {text !== '' && <IconButton name="x" size={18} label="Clear" onPress={clear} />}
          </View>
        </View>
        {archive.has('ai') && (
          <View style={{ paddingLeft: 10, paddingTop: 8, paddingBottom: meaning ? 10 : 2 }}>
            <Segments wide label="How to search" value={meaning ? 'meaning' : 'words'} onChange={(v) => { setMeaning(v === 'meaning'); stop(); }} options={[{ value: 'words', label: 'By words' }, { value: 'meaning', label: 'By what is in the picture' }]} />
          </View>
        )}
        {!meaning && <View style={{ flexDirection: 'row', alignItems: 'center', height: 54, paddingLeft: 10 }}>
          <Segments label="Whose memories" value={mine ? 'mine' : 'all'} onChange={(v) => setMine(v === 'mine')} options={[{ value: 'all', label: 'Everyone’s' }, { value: 'mine', label: 'Mine' }]} />
          <View style={{ flex: 1 }} />
          <LayoutSwitch place="find" />
        </View>}
        {!meaning && <Text style={[sans(13.5), { color: C.ink2, paddingHorizontal: 10, paddingBottom: 8 }]}>
          {text.trim() === '' ? 'Search titles, people, tags, years and albums.' : `${found.length} of ${pool}${mine ? ' of your own' : ''}${looking ? ` · looking for ${looking}` : ''}`}
        </Text>}
      </View>
      {ideas.length > 0 && (
        <View style={{ backgroundColor: C.card, paddingHorizontal: 16 }}>
          {ideas.map((k, i) => (
            <Row key={`${k.type}${k.name}`} last={i === ideas.length - 1} icon={k.type === 'person' ? 'people' : 'tag'} title={k.name} note={`in ${k.count}`}
              onPress={() => { setText(`${text.replace(/\S+$/, '')}${k.name} `); setTyping(false); Keyboard.dismiss(); }} />
          ))}
        </View>
      )}
      {meaning ? <ByMeaning text={text} onOpen={(m) => { Keyboard.dismiss(); navigation.navigate('Memory', { memoryId: m.id }); }} onSettings={() => navigation.navigate('Ai')} onPeople={() => navigation.navigate('People')} /> : <View style={{ flex: 1 }}>
        <Overview memories={found} layout={layout} columns={view.columns(layout)} onColumns={(n) => view.setColumns(layout, n)} headings={layout === 'gallery'}
          onOpen={(m) => { Keyboard.dismiss(); navigation.navigate('Memory', { memoryId: m.id }); }} chosen={chosen} onChoose={setChosen} bottom={chosen ? 110 : 40 + insets.bottom} covered={chosen ? DOCK_HEIGHT + insets.bottom : 0}
          header={more > 0 ? <View style={{ paddingHorizontal: 16 }}><LinkText title={`${more} more from the others`} onPress={() => setMine(false)} /></View> : undefined}
          empty={text.trim() === '' ? <Muted center>For example “lake 1987”, a name, or “recording”.</Muted> : <Muted center>Nothing for “{text.trim()}”. Try fewer words, or a year.</Muted>} />
      </View>}
      {chosen && <SelectionBar count={chosen.size} onStop={stop} />}
      {chosen && <View style={{ position: 'absolute', left: 0, right: 0, bottom: 0 }}><SelectionDock chosen={chosen} onDone={stop} /></View>}
    </View>
  );
}

const styles = StyleSheet.create({
  head: { backgroundColor: NEUTRAL.wash, borderBottomWidth: 1, borderBottomColor: C.line, paddingRight: 12, paddingLeft: 4 },
  field: { flex: 1, height: 48, borderRadius: 14, borderWidth: 1.5, borderColor: C.ink, backgroundColor: C.card, flexDirection: 'row', alignItems: 'center', gap: 6, paddingLeft: 12, paddingRight: 2 },
  input: { flex: 1, minWidth: 0, fontFamily: 'Figtree', fontWeight: '600', fontSize: 16.5, color: C.ink, paddingVertical: 0 },
});
