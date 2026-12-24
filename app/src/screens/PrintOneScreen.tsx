// One label, now, on photo or label paper.

import { useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import type { LabelFormat } from '../api';
import { TestCodesNote, useLabelActions } from '../labels/LabelActions';
import { Safety, StagedLabel } from '../labels/LabelView';
import { RealSize } from '../labels/RealSize';
import { useRendered } from '../labels/useRendered';
import { FORMATS, keyOf, lastLook, PAPERS } from '../model/sheet';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { C, NEUTRAL, sans } from '../theme';
import { Button, Caption, Dock, TopBar, useToast } from '../ui';

export function PrintOneScreen({ route, navigation }: ScreenProps<'PrintOne'>) {
  const { sheet, changeSheet } = useAppState();
  const { print } = useLabelActions();
  const toast = useToast();
  const { target } = route.params;
  const [real, setReal] = useState(false);
  const format = sheet.paper;
  const look = lastLook(sheet);
  // Words somebody already wrote for this label on the sheet.
  const words = sheet.items.find((i) => keyOf(i.target) === keyOf(target));
  const item = { target, title: words?.title, line: words?.line };
  const { labels, error, retry } = useRendered([{ ...item, format, look }]);
  const setPaper = (paper: LabelFormat) => changeSheet((s) => ({ ...s, paper }));
  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title="Print one label" onBack={() => navigation.goBack()} />
      <ScrollView contentContainerStyle={{ padding: 16, gap: 12 }}>
        <StagedLabel label={labels[0]} format={format} maxWidth={330} maxHeight={360} error={error} retry={retry} />
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
          <View style={{ flex: 1 }}><Safety label={labels[0]} /></View>
          <Button small kind="line" icon="ruler" title="Real size" onPress={() => setReal(true)} />
        </View>
        <Caption>Paper in the printer</Caption>
        <View style={{ flexDirection: 'row', gap: 8 }} accessibilityRole="radiogroup">
          {PAPERS.map((id) => {
            const f = FORMATS[id];
            const on = id === format;
            return (
              <Pressable key={id} accessibilityRole="radio" accessibilityState={{ selected: on }} accessibilityLabel={`${f.name}, ${f.width} by ${f.height} millimetres`} onPress={() => setPaper(id)} style={[styles.paper, on && { borderColor: C.plum, backgroundColor: NEUTRAL.patch }]}>
                <View style={{ height: 50, justifyContent: 'flex-end' }}><View style={{ width: f.width * 0.62, height: f.height * 0.62, backgroundColor: '#fff', borderWidth: 1, borderColor: C.ink2, borderRadius: 2 }} /></View>
                <Text style={[sans(13, '600', 1.2), { textAlign: 'center' }]} numberOfLines={2}>{f.name}</Text>
                <Text style={[sans(11.5, '400', 1.2), { color: C.ink2 }]}>{f.width} × {f.height}</Text>
              </Pressable>
            );
          })}
        </View>
        <TestCodesNote />
      </ScrollView>
      <Dock>
        <Button title="Change the look" icon="look" kind="secondary" style={{ flex: 1.2 }} onPress={() => navigation.navigate('Compose', { target })} />
        <Button title="Print" icon="print" style={{ flex: 1 }} disabled={!labels[0] || labels[0].problem !== null}
          onPress={() => print({ items: [item], format, look, fromSheet: false, done: () => { navigation.goBack(); toast('Printed. It says so under the memory.'); } })} />
      </Dock>
      {real && <RealSize label={labels[0]} format={format} onClose={() => setReal(false)} />}
    </View>
  );
}

const styles = StyleSheet.create({
  paper: { flex: 1, alignItems: 'center', gap: 5, borderRadius: 14, borderWidth: 2, borderColor: 'transparent', backgroundColor: C.soft, paddingVertical: 10, paddingHorizontal: 2 },
});
