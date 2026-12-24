// The label editor. The label stays in view with its millimetres; four tabs below it. The same
// one changes the look of a whole sheet: then the words belong to each label.

import { useState, type ReactNode } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';
import Svg, { Circle, G, Path, Rect } from 'react-native-svg';

import type { LabelFormat, Look, SheetItem } from '../api';
import { Icon } from '../components/Icon';
import { Slider } from '../components/Slider';
import { useLabelActions } from '../labels/LabelActions';
import { A4, LabelView, Safety, StagedLabel } from '../labels/LabelView';
import { RealSize } from '../labels/RealSize';
import { useRendered } from '../labels/useRendered';
import { FORMATS, INKS, isOnSheet, LABEL_COLOURS, lastLook, PAPERS, perPage, setLook, SHEETS, TEMPLATES } from '../model/sheet';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { C, NEUTRAL, sans } from '../theme';
import { Button, Caption, Dock, ErrorText, Field, Muted, Toggle, TopBar } from '../ui';
import { useTargetWords } from './SheetScreen';

type Tab = 'templates' | 'code' | 'words' | 'frame';
const TABS: { tab: Tab; label: string }[] = [{ tab: 'templates', label: 'Templates' }, { tab: 'code', label: 'Code' }, { tab: 'words', label: 'Words' }, { tab: 'frame', label: 'Frame' }];

/* ---------- the small pictures on the choices ---------- */

const DOTS: [number, number][] = [[0, 0], [1, 0], [2, 1], [0, 2], [1, 2], [1, 1]];
const DotPicture = ({ kind }: { kind: Look['dots'] }) => (
  <Svg width={30} height={30} viewBox="0 0 3 3">{DOTS.map(([x, y]) => <Rect key={`${x}${y}`} x={x + (kind === 'square' ? 0 : 0.04)} y={y + (kind === 'square' ? 0 : 0.04)} width={kind === 'square' ? 1 : 0.92} height={kind === 'square' ? 1 : 0.92} rx={kind === 'round' ? 0.46 : kind === 'soft' ? 0.27 : 0} fill={C.ink} />)}</Svg>
);
const EyePicture = ({ kind }: { kind: Look['eyes'] }) => {
  const r = { square: [0, 0, 0], round: [2, 1.1, 0.9], circle: [3.5, 2.5, 1.5] }[kind];
  return <Svg width={30} height={30} viewBox="0 0 7 7"><Rect width={7} height={7} rx={r[0]} fill={C.ink} /><Rect x={1} y={1} width={5} height={5} rx={r[1]} fill={C.card} /><Rect x={2} y={2} width={3} height={3} rx={r[2]} fill={C.ink} /></Svg>;
};
const ICON_PATHS: Record<string, string> = {
  heart: 'M12 20.5s-7.5-4.6-7.5-10A4.2 4.2 0 0 1 12 8a4.2 4.2 0 0 1 7.5 2.5c0 5.4-7.5 10-7.5 10z',
  note: 'M9.5 4.5 19 3v12.2a3 3 0 1 1-2-2.8V6.7l-5.5.9v9.1a3 3 0 1 1-2-2.8z', play: 'M7.5 4.5v15l12.5-7.5z',
  star: 'm12 3 2.7 5.7 6.3.8-4.6 4.3 1.2 6.2-5.6-3.1L6.4 20l1.2-6.2L3 9.5l6.3-.8z',
};
const IconPicture = ({ kind }: { kind: Look['icon'] }) => (
  <Svg width={28} height={28} viewBox="0 0 24 24">
    {kind === '' ? <G fill="none" stroke={C.ink} strokeWidth={1.6}><Circle cx={12} cy={12} r={8} /><Path d="m6.5 17.5 11-11" /></G>
      : kind === 'flower' ? <G fill={C.ink}>{[[12, 6.3], [17.4, 10.2], [15.3, 16.6], [8.7, 16.6], [6.6, 10.2]].map(([x, y]) => <Circle key={x + y} cx={x} cy={y} r={3.7} />)}<Circle cx={12} cy={12} r={2.4} fill={C.card} /></G>
        : <Path d={ICON_PATHS[kind]} fill={C.ink} />}
  </Svg>
);
const LayoutPicture = ({ kind }: { kind: Look['layout'] }) => {
  const [code, ...lines] = ({ auto: [[2, 3, 12, 12], [17, 5, 10, 2], [17, 9, 8, 1.5], [4, 18, 22, 1.5]], side: [[2, 4, 14, 14], [19, 6, 9, 2], [19, 10, 7, 1.5], [19, 13.5, 8, 1.5]], stack: [[9, 1, 12, 12], [7, 15, 16, 2], [10, 18.5, 10, 1.5]], only: [[7, 2, 16, 16], [10, 19.5, 10, 1.5]] } as Record<string, number[][]>)[kind];
  return <Svg width={38} height={28} viewBox="0 0 30 22"><Rect x={code[0]} y={code[1]} width={code[2]} height={code[3]} rx={1} fill={C.ink} />{lines.map((l, i) => <Rect key={i} x={l[0]} y={l[1]} width={l[2]} height={l[3]} fill={C.ink} opacity={0.5} />)}</Svg>;
};
const FramePicture = ({ kind }: { kind: Look['frame'] }) => (
  <View style={[{ width: 38, height: 26, borderRadius: 3, backgroundColor: '#fff', borderColor: C.ink2, borderWidth: kind === 'none' ? 0 : kind === 'soft' ? 4 : kind === 'band' ? 0.5 : 1.5 }, kind === 'stitch' && { borderStyle: 'dashed' }, kind === 'soft' && { borderColor: C.ink3 }]}>
    {kind === 'band' && <View style={{ height: 6, backgroundColor: C.ink2 }} />}
  </View>
);

function Options<T extends string>({ options, value, onChange, label }: { options: { value: T; name: string; picture?: ReactNode }[]; value: T; onChange: (v: T) => void; label: string }) {
  return (
    <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 8 }} accessibilityRole="radiogroup" accessibilityLabel={label} style={{ marginHorizontal: -16 }} contentInset={{ left: 16 }}>
      <View style={{ width: 8 }} />
      {options.map((o) => {
        const on = o.value === value;
        return (
          <Pressable key={o.value} accessibilityRole="radio" accessibilityState={{ selected: on }} accessibilityLabel={o.name} onPress={() => onChange(o.value)} style={[styles.option, on && styles.on]}>
            {o.picture}<Text style={sans(13, '600', 1.2)}>{o.name}</Text>
          </Pressable>
        );
      })}
      <View style={{ width: 8 }} />
    </ScrollView>
  );
}

function Swatches({ colours, value, onChange, label }: { colours: [string, string][]; value: string; onChange: (v: string) => void; label: string }) {
  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 8 }} accessibilityRole="radiogroup" accessibilityLabel={label}>
      {colours.map(([v, name]) => (
        <Pressable key={v} accessibilityRole="radio" accessibilityState={{ selected: v === value }} accessibilityLabel={name} onPress={() => onChange(v)}
          style={[styles.swatch, { backgroundColor: v === 'decade' ? NEUTRAL.patch : v }, v === value && { borderWidth: 3, borderColor: C.plum }]}>
          {v === 'decade' && <Text style={sans(11.5, '700', 1.2)}>auto</Text>}
        </Pressable>
      ))}
    </View>
  );
}

export function ComposeScreen({ route, navigation }: ScreenProps<'Compose'>) {
  const { sheet, changeSheet } = useAppState();
  const { print, addToSheet } = useLabelActions();
  const wordsOf = useTargetWords();
  const { target } = route.params;
  const whole = target === undefined;
  const [tab, setTab] = useState<Tab>('templates');
  const [look, setLookHere] = useState<Look>(() => (whole ? (sheet.look ?? lastLook(sheet)) : lastLook(sheet)));
  const [format, setFormat] = useState<LabelFormat>(whole ? sheet.format : sheet.paper);
  const subject = target ?? sheet.items[0]?.target;
  const own = subject ? wordsOf(subject) : { title: '', sub: '' };
  const onSheet = sheet.items.find((i) => target && i.target.id === target.id);
  const [title, setTitle] = useState(onSheet?.title ?? own.title);
  const [line, setLine] = useState(onSheet?.line ?? '');
  const [real, setReal] = useState(false);
  const change = (l: Partial<Look>) => setLookHere((old) => ({ ...old, ...l, template: l.template ?? '' }));

  const words = whole ? { title: sheet.items[0]?.title, line: sheet.items[0]?.line } : { title: title.trim() === own.title ? undefined : title.trim(), line: line.trim() || undefined };
  const { labels, error, retry } = useRendered(subject ? [{ target: subject, ...words, format, look }] : []);
  const page = useRendered(whole ? sheet.items.slice(0, perPage(format)).map((i) => ({ target: i.target, title: i.title, line: i.line, format, look })) : []);
  const samples = useRendered(subject && tab === 'templates' ? TEMPLATES.map((t) => ({ target: subject, ...words, format: 'roll', look: { ...t.look, size: 0.95, show_code: false, layout: t.look.layout === 'only' ? 'only' : 'side' } })) : []);
  const label = labels[0] ?? null;

  if (!subject) return <View style={{ flex: 1 }}><TopBar onBack={() => navigation.goBack()} /><ErrorText>There is nothing on the sheet.</ErrorText></View>;

  /** Whatever way one leaves with it: this is the look used last. */
  const remember = () => changeSheet((s) => ({ ...s, last_look: look, paper: whole ? s.paper : format }));
  const item: SheetItem = { target: subject, ...words };
  const useForAll = () => { changeSheet((s) => ({ ...setLook(s, look), format })); navigation.goBack(); };
  const add = () => { remember(); navigation.goBack(); addToSheet([item], look); };
  const printNow = () => { remember(); print({ items: [item], format, look, fromSheet: false, done: () => navigation.goBack() }); };
  const unsafe = label?.problem !== null && label !== null;

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title={whole ? 'The look of the sheet' : 'Your label'} onBack={() => { if (!whole) remember(); navigation.goBack(); }}>
        <Button small kind="secondary" icon="ruler" title="Real size" onPress={() => setReal(true)} />
      </TopBar>
      <View style={{ paddingHorizontal: 12, gap: 6 }}>
        {whole ? (
          <View style={{ flexDirection: 'row', gap: 10, alignItems: 'center', backgroundColor: C.labelBack, borderRadius: 18, justifyContent: 'center', paddingRight: 10 }}>
            <View style={{ flex: 1 }}><StagedLabel label={label} format={format} maxWidth={196} maxHeight={200} error={error} retry={retry} /></View>
            <A4 labels={page.labels} format={format} width={128} />
          </View>
        ) : <StagedLabel label={label} format={format} maxWidth={320} maxHeight={228} error={error} retry={retry} />}
        <Safety label={label} onFix={() => change({ ink: '#2b1f26', paper: look.paper === 'decade' ? '#ffffff' : look.paper, size: Math.max(look.size, 0.75) })} />
      </View>
      <View style={styles.tabs} accessibilityRole="tablist">
        {TABS.map((t) => (
          <Pressable key={t.tab} accessibilityRole="tab" accessibilityState={{ selected: tab === t.tab }} onPress={() => setTab(t.tab)} style={[styles.tab, tab === t.tab && styles.tabOn]}>
            <Text style={[sans(14.5, '600', 1.2), { color: tab === t.tab ? C.ink : C.ink2 }]}>{t.label}</Text>
          </Pressable>
        ))}
      </View>
      <ScrollView style={{ flex: 1, backgroundColor: C.card }} contentContainerStyle={{ padding: 16, gap: 10, paddingBottom: 30 }} keyboardShouldPersistTaps="handled">
        {tab === 'templates' && (
          <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10 }}>
            {TEMPLATES.map((t, i) => {
              const on = look.template === t.id;
              return (
                <Pressable key={t.id} accessibilityRole="button" accessibilityState={{ selected: on }} onPress={() => setLookHere({ ...t.look, size: look.size })} style={[styles.template, on && styles.on]}>
                  <LabelView label={samples.labels[i] ?? null} format="roll" scale={2.7} />
                  <Text style={sans(13.5, '600')}>{t.name}</Text>
                </Pressable>
              );
            })}
          </View>
        )}
        {tab === 'code' && (
          <>
            <Caption>Dots</Caption>
            <Options label="Dots" value={look.dots} onChange={(dots) => change({ dots })} options={(['square', 'soft', 'round'] as const).map((v, i) => ({ value: v, name: ['Square', 'Soft', 'Round'][i], picture: <DotPicture kind={v} /> }))} />
            <Caption>Corners</Caption>
            <Options label="Corners" value={look.eyes} onChange={(eyes) => change({ eyes })} options={(['square', 'round', 'circle'] as const).map((v, i) => ({ value: v, name: ['Square', 'Soft', 'Round'][i], picture: <EyePicture kind={v} /> }))} />
            <Caption>In the middle</Caption>
            <Options label="In the middle" value={look.icon} onChange={(icon) => change({ icon })} options={(['', 'heart', 'flower', 'note', 'play', 'star'] as const).map((v) => ({ value: v, name: v === '' ? 'Nothing' : v[0].toUpperCase() + v.slice(1), picture: <IconPicture kind={v} /> }))} />
            <Caption>Ink</Caption>
            <Swatches label="Ink" colours={INKS} value={look.ink} onChange={(ink) => change({ ink })} />
            <Caption>Size: {label ? `${Math.round(label.code_mm)} mm` : '…'}</Caption>
            <Slider label="Width of the code" text={label ? `${Math.round(label.code_mm)} millimetres` : ''} value={look.size} onChange={(size) => setLookHere((l) => ({ ...l, size: Math.round(size * 20) / 20 }))} />
          </>
        )}
        {tab === 'words' && (
          <>
            {whole ? <Muted>Each label keeps its own words. To change them, tap the label on the sheet.</Muted> : (
              <>
                <Field label="Title" value={title} onChangeText={setTitle} maxLength={200} placeholder="No title" />
                <Field label="A line of your own" value={line} onChangeText={setLine} maxLength={200} placeholder="In your words" />
              </>
            )}
            <Caption>Lettering</Caption>
            <Options label="Lettering" value={look.font} onChange={(font) => change({ font })} options={[
              { value: 'serif', name: 'Soft', picture: <Text style={{ fontFamily: 'Fraunces', fontWeight: '600', fontSize: 22, color: C.ink }}>Aa</Text> },
              { value: 'sans', name: 'Plain', picture: <Text style={{ fontFamily: 'Figtree', fontWeight: '600', fontSize: 22, color: C.ink }}>Aa</Text> },
            ]} />
            <Caption>Also printed</Caption>
            <Toggle title="The date" value={look.show_date} onChange={(show_date) => change({ show_date })} />
            <Toggle title="The address, to type in" sub="For when the code is scratched" value={look.show_code} onChange={(show_code) => change({ show_code })} />
          </>
        )}
        {tab === 'frame' && (
          <>
            <Caption>{whole ? 'Size of the labels' : 'Paper in the printer'}</Caption>
            <Options label={whole ? 'Size of the labels' : 'Paper in the printer'} value={format} onChange={setFormat} options={(whole ? SHEETS : PAPERS).map((id) => ({
              value: id, name: whole ? `${perPage(id)} a page` : FORMATS[id].name,
              picture: <View style={{ width: FORMATS[id].width * 0.4, height: FORMATS[id].height * 0.4, backgroundColor: '#fff', borderWidth: 1, borderColor: C.ink2, borderRadius: 2 }} />,
            }))} />
            <Caption>Arrangement</Caption>
            <Options label="Arrangement" value={look.layout} onChange={(layout) => change({ layout })} options={(['auto', 'side', 'stack', 'only'] as const).map((v, i) => ({ value: v, name: ['Fitting', 'Beside', 'Below', 'Code only'][i], picture: <LayoutPicture kind={v} /> }))} />
            <Caption>Frame</Caption>
            <Options label="Frame" value={look.frame} onChange={(frame) => change({ frame })} options={(['none', 'line', 'stitch', 'soft', 'band'] as const).map((v, i) => ({ value: v, name: ['None', 'Line', 'Stitched', 'Soft band', 'Header'][i], picture: <FramePicture kind={v} /> }))} />
            <Caption>Label colour</Caption>
            <Swatches label="Label colour" colours={LABEL_COLOURS} value={look.paper} onChange={(paper) => change({ paper })} />
          </>
        )}
      </ScrollView>
      <Dock>
        {whole ? <Button title={sheet.items.length > 1 ? `Use it for all ${sheet.items.length}` : 'Use it'} icon="check" style={{ flex: 1 }} disabled={unsafe} onPress={useForAll} /> : (
          <>
            <Button title="Print now" icon="print" kind="secondary" style={{ flex: 1 }} disabled={unsafe || !label} onPress={printNow} />
            <Button title={target && isOnSheet(sheet, target) ? 'On the sheet' : 'Add to sheet'} icon={target && isOnSheet(sheet, target) ? 'check' : 'sheet'} style={{ flex: 1 }} disabled={unsafe} onPress={add} />
          </>
        )}
      </Dock>
      {real && <RealSize label={label} format={format} onClose={() => setReal(false)} />}
    </View>
  );
}

const styles = StyleSheet.create({
  option: { minWidth: 72, minHeight: 74, borderRadius: 14, backgroundColor: C.soft, alignItems: 'center', justifyContent: 'center', gap: 6, paddingHorizontal: 10, paddingVertical: 8, borderWidth: 2, borderColor: 'transparent' },
  on: { borderColor: C.plum, backgroundColor: NEUTRAL.patch },
  swatch: { width: 46, height: 46, borderRadius: 15, borderWidth: 1, borderColor: 'rgba(62,41,51,0.25)', alignItems: 'center', justifyContent: 'center' },
  template: { width: '47%', flexGrow: 1, borderRadius: 16, backgroundColor: C.soft, alignItems: 'center', gap: 7, padding: 10, borderWidth: 2, borderColor: 'transparent' },
  tabs: { flexDirection: 'row', paddingHorizontal: 8, marginTop: 4 },
  tab: { flex: 1, height: 46, alignItems: 'center', justifyContent: 'center', borderTopLeftRadius: 14, borderTopRightRadius: 14 },
  tabOn: { backgroundColor: C.card },
});
