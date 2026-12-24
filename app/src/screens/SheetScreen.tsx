// The sheet of labels: what is on it, one look for all, print (ADR 0025).

import { useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, useWindowDimensions, View } from 'react-native';

import type { SheetItem } from '../api';
import { Icon } from '../components/Icon';
import { Thumb } from '../components/Media';
import { describeError } from '../errorText';
import { TestCodesNote, useLabelActions } from '../labels/LabelActions';
import { A4, StagedLabel } from '../labels/LabelView';
import { useRendered } from '../labels/useRendered';
import { keyOf, lastLook, pagesOf, removeItem, restoreItem, roomOf, setWords } from '../model/sheet';
import { formatRecordedDate, type Target } from '../api';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { albumMemoriesOf, useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Button, Dock, ErrorText, Field, IconButton, Muted, Sheet, TopBar, useToast } from '../ui';

export function useTargetWords() {
  const archive = useArchive();
  return (t: Target) => {
    if (t.scope === 'group') {
      const a = archive.albumById.get(t.id);
      const list = a ? albumMemoriesOf(a, archive.library) : [];
      return { title: a?.title ?? 'An album', sub: 'The whole album', memory: list.find((m) => m.poster) ?? list[0] };
    }
    const m = archive.byId.get(t.id);
    return { title: m?.title ?? '', sub: m ? formatRecordedDate(m) : '', memory: m };
  };
}

function WordsOfLabel({ item, onClose, onOff }: { item: SheetItem; onClose: () => void; onOff: () => void }) {
  const { sheet, changeSheet } = useAppState();
  const words = useTargetWords()(item.target);
  const [title, setTitle] = useState(item.title ?? words.title);
  const [line, setLine] = useState(item.line ?? '');
  const own = { title: title.trim() === words.title ? undefined : title.trim(), line: line.trim() || undefined };
  const { labels, error, retry } = useRendered([{ target: item.target, ...own, format: sheet.format, look: sheet.look ?? lastLook(sheet) }]);
  const close = () => { changeSheet((s) => setWords(s, item.target, own)); onClose(); };
  return (
    <Sheet onClose={close}>
      <View style={{ gap: 12 }}>
        <Text style={serif(23)} accessibilityRole="header">This label</Text>
        <StagedLabel label={labels[0]} format={sheet.format} maxWidth={300} maxHeight={210} error={error} retry={retry} />
        <Field label="Title" value={title} onChangeText={setTitle} maxLength={200} />
        <Field label="A line of your own" value={line} onChangeText={setLine} maxLength={200} placeholder="In your words" />
        <Muted>These words are only on the label. The memory keeps its own.</Muted>
        <View style={{ flexDirection: 'row', gap: 8 }}>
          <Button title="Take it off" kind="secondary" style={{ flex: 1 }} onPress={() => { onClose(); onOff(); }} />
          <Button title="Done" style={{ flex: 1 }} onPress={close} />
        </View>
      </View>
    </Sheet>
  );
}

export function SheetScreen({ navigation }: ScreenProps<'Sheet'>) {
  const { sheet, changeSheet, health } = useAppState();
  const archive = useArchive();
  const window = useWindowDimensions();
  const toast = useToast();
  const { print } = useLabelActions();
  const wordsOf = useTargetWords();
  const [open, setOpen] = useState<SheetItem | null>(null);
  const look = sheet.look ?? lastLook(sheet);
  const { labels, error, retry } = useRendered(sheet.items.map((i) => ({ target: i.target, title: i.title, line: i.line, format: sheet.format, look })));
  const n = sheet.items.length;
  const pages = pagesOf(sheet);
  const width = Math.min(300, window.width - 60);
  const choose = () => navigation.popTo('Home', { tab: 'codes' });
  const bad = labels.findIndex((l) => l !== null && l.problem !== null);

  const off = (item: SheetItem) => {
    const at = sheet.items.findIndex((i) => keyOf(i.target) === keyOf(item.target));
    changeSheet((s) => removeItem(s, item.target));
    toast(`“${item.title ?? (wordsOf(item.target).title || 'The label')}” is off the sheet`, () => changeSheet((s) => restoreItem(s, item, at)));
  };

  if (n === 0) {
    return (
      <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
        <TopBar title="The sheet" onBack={() => navigation.goBack()} />
        <View style={{ flex: 1, alignItems: 'center', justifyContent: 'center', gap: 14, padding: 28 }}>
          <View style={styles.blank} />
          <Text style={serif(24)}>Nothing on it yet</Text>
          <Muted center>Choose the memories that should get a QR code. They wait here until you print.</Muted>
          <Button title="Choose memories" icon="qr" onPress={choose} />
        </View>
      </View>
    );
  }
  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title="The sheet" onBack={() => navigation.goBack()}>
        <Text style={[sans(14, '600'), { color: C.ink2, paddingRight: 8 }]}>{n} {n === 1 ? 'label' : 'labels'}, {roomOf(sheet) > 0 ? `room for ${roomOf(sheet)}` : 'full'}</Text>
      </TopBar>
      <ScrollView contentContainerStyle={{ paddingBottom: 28, gap: 12 }}>
        <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 16, paddingHorizontal: (window.width - width) / 2, paddingVertical: 10 }}>
          {Array.from({ length: pages }, (_, p) => <A4 key={p} labels={labels} format={sheet.format} page={p} width={width} onLabel={(i) => setOpen(sheet.items[i])} onFree={choose} />)}
        </ScrollView>
        {pages > 1 && <Muted center>{pages} pages · swipe</Muted>}
        <View style={{ paddingHorizontal: 16, gap: 10 }}>
          {error !== null && labels.some((l) => l === null) && <View style={{ gap: 6 }}><ErrorText>{describeError(error)}</ErrorText><Button small kind="secondary" title="Try again" onPress={retry} /></View>}
          {bad >= 0 && <ErrorText>Label {bad + 1} could not be scanned reliably like this. Choose another look or a larger label.</ErrorText>}
          <TestCodesNote />
          {health?.printing?.gate === 'backup' && <Muted center>A label can be printed once its memory is backed up away from home.</Muted>}
          <Text style={serif(20)} accessibilityRole="header">On this sheet</Text>
          <View style={styles.list}>
            {sheet.items.map((item, i) => {
              const w = wordsOf(item.target);
              const shelf = item.shelf_id ? archive.albumById.get(item.shelf_id) : undefined;
              return (
                <View key={keyOf(item.target)} style={[styles.row, i === n - 1 && { borderBottomWidth: 0 }]}>
                  <Pressable accessibilityRole="button" accessibilityLabel={`${item.title ?? w.title}. Change its words`} onPress={() => setOpen(item)} style={styles.item}>
                    {w.memory ? <Thumb memory={w.memory} uri={archive.url(w.memory, 'thumb')} size={48} radius={11} /> : <View style={{ width: 48, height: 48, borderRadius: 11, backgroundColor: NEUTRAL.patch }} />}
                    <View style={{ flex: 1, minWidth: 0 }}>
                      <Text style={sans(15.5, '600', 1.25)} numberOfLines={2}>{(item.title ?? w.title) || 'No title'}</Text>
                      <Text style={[sans(13), { color: C.ink2 }]} numberOfLines={1}>{w.sub}{shelf ? ` · for ${shelf.title}` : ''}</Text>
                    </View>
                  </Pressable>
                  <IconButton name="x" size={20} color={C.ink2} label={`Take ${item.title ?? w.title} off the sheet`} onPress={() => off(item)} />
                </View>
              );
            })}
          </View>
        </View>
      </ScrollView>
      <Dock>
        <Button title="Look" icon="look" kind="secondary" style={{ flex: 1 }} onPress={() => navigation.navigate('Compose', {})} />
        <Button title="Print" icon="print" style={{ flex: 1 }} disabled={bad >= 0} onPress={() => print({ items: sheet.items, format: sheet.format, look, fromSheet: true, done: (p) => navigation.replace('Printed', { printId: p.id }) })} />
      </Dock>
      {open && <WordsOfLabel key={keyOf(open.target)} item={open} onClose={() => setOpen(null)} onOff={() => off(open)} />}
    </View>
  );
}

const styles = StyleSheet.create({
  blank: { width: 120, height: 170, backgroundColor: '#fff', borderWidth: 1, borderStyle: 'dashed', borderColor: C.ink3 },
  list: { backgroundColor: C.card, borderRadius: 18, borderWidth: 1, borderColor: C.line, paddingLeft: 12 },
  row: { flexDirection: 'row', alignItems: 'center', borderBottomWidth: 1, borderBottomColor: C.line },
  item: { flex: 1, flexDirection: 'row', alignItems: 'center', gap: 12, minHeight: 62, paddingVertical: 6 },
});
