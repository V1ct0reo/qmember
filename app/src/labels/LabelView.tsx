import { memo, useRef, type ReactNode } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { SvgXml } from 'react-native-svg';

import type { LabelFormat, RenderedLabel } from '../api';
import { describeError } from '../errorText';
import { FORMATS } from '../model/sheet';
import { C, sans } from '../theme';
import { LinkText, Muted } from '../ui';
import { Icon } from '../components/Icon';

const Drawn = memo(function Drawn({ svg, width, height }: { svg: string; width: number; height: number }) {
  return <SvgXml xml={svg} width={width} height={height} />;
});

/** One label, or an empty piece of paper of its size while it is being drawn. */
export function LabelView({ label, format, scale }: { label: RenderedLabel | null; format: LabelFormat; scale: number }) {
  const f = FORMATS[format];
  // While a new version is on its way, the last one stays: no flicker while a slider moves.
  const last = useRef<{ label: RenderedLabel; format: LabelFormat } | null>(null);
  if (label) last.current = { label, format };
  const show = label ?? (last.current?.format === format ? last.current.label : null);
  return (
    <View style={{ width: f.width * scale, height: f.height * scale, backgroundColor: show ? undefined : '#fff' }}>
      {show && <Drawn svg={show.svg} width={f.width * scale} height={f.height * scale} />}
    </View>
  );
}

/** The label with its true size written on the edges, as large as the box allows. */
export function StagedLabel({ label, format, maxWidth, maxHeight, error, retry }: {
  label: RenderedLabel | null; format: LabelFormat; maxWidth: number; maxHeight: number; error?: unknown; retry?: () => void;
}) {
  const f = FORMATS[format];
  const scale = Math.min((maxWidth - 34) / f.width, (maxHeight - 26) / f.height);
  if (error && !label) {
    return (
      <View style={[styles.stage, { height: maxHeight, justifyContent: 'center', paddingHorizontal: 20 }]}>
        <Muted center>{describeError(error)}</Muted>
        {retry && <LinkText title="Try again" onPress={retry} center />}
      </View>
    );
  }
  return (
    <View style={styles.stage}>
      <View style={{ paddingLeft: 30, paddingRight: 30 }}>
        <View style={[styles.across, { width: f.width * scale }]}><Text style={styles.size}>{Math.round(f.width)} mm</Text></View>
        <View>
          <View style={[styles.down, { height: f.height * scale }]}><Text style={[styles.size, { width: 60, transform: [{ rotate: '-90deg' }] }]}>{Math.round(f.height)} mm</Text></View>
          <View style={styles.shadow}><LabelView label={label} format={format} scale={scale} /></View>
        </View>
      </View>
    </View>
  );
}

/** Says whether a label can be scanned for good; the server decides (api.md §3.14). */
export function Safety({ label, onFix }: { label: RenderedLabel | null; onFix?: () => void }) {
  if (!label) return <View style={{ minHeight: 32 }} />;
  const bad = label.problem === 'contrast' ? 'Too pale to last.' : label.problem === 'too_small' ? 'The dots are too fine for a small printer.' : label.problem ? 'This look can’t be printed.' : null;
  return (
    <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8, minHeight: 32 }}>
      <Icon name={bad ? 'x' : 'check'} size={18} color={bad ? C.alert : C.ok} />
      <Text style={[sans(14, '600'), { color: bad ? C.alert : C.ok, flexShrink: 1 }]}>{bad ?? `Scans well. The code is ${Math.round(label.code_mm)} mm wide.`}</Text>
      {bad && onFix && <LinkText title="Make it safe" onPress={onFix} />}
    </View>
  );
}

/** One A4 page of the sheet, drawn at any width. */
export function A4({ labels, format, page = 0, width, fresh, onLabel, onFree }: {
  labels: (RenderedLabel | null)[]; format: LabelFormat; page?: number; width: number;
  /** Places (in the whole list) that have just been added. */
  fresh?: ReadonlySet<number>;
  onLabel?: (index: number) => void; onFree?: () => void;
}) {
  const f = FORMATS[format];
  const k = width / 210;
  const per = f.columns * f.rows;
  const left = ((210 - f.columns * f.width) / 2) * k;
  const top = ((297 - f.rows * f.height) / 2) * k;
  const cells: ReactNode[] = [];
  for (let i = 0; i < per; i++) {
    const at = page * per + i;
    const used = at < labels.length;
    const box = { position: 'absolute' as const, left: left + (i % f.columns) * f.width * k, top: top + Math.floor(i / f.columns) * f.height * k, width: f.width * k, height: f.height * k };
    const inside = used ? <LabelView label={labels[at]} format={format} scale={k} /> : onFree && at === labels.length ? <Icon name="plus" size={26} color={C.plum} /> : null;
    const border = <View pointerEvents="none" style={[StyleSheet.absoluteFill, styles.cut, fresh?.has(at) && { borderColor: C.plum, borderStyle: 'solid', borderWidth: 2 }]} />;
    cells.push(
      used && onLabel ? (
        <Pressable key={i} accessibilityRole="button" accessibilityLabel={`Label ${at + 1}, change its words`} onPress={() => onLabel(at)} style={box}>{inside}{border}</Pressable>
      ) : !used && onFree && at === labels.length ? (
        <Pressable key={i} accessibilityRole="button" accessibilityLabel="Add more" onPress={onFree} style={[box, { alignItems: 'center', justifyContent: 'center' }]}>{inside}{border}</Pressable>
      ) : <View key={i} style={box}>{inside}{border}</View>,
    );
  }
  return <View style={[styles.a4, { width, height: 297 * k }]}>{cells}</View>;
}

const styles = StyleSheet.create({
  stage: { alignSelf: 'stretch', alignItems: 'center', backgroundColor: C.labelBack, borderRadius: 18, paddingTop: 8, paddingBottom: 14 },
  across: { height: 20, alignItems: 'center', borderBottomWidth: 1, borderBottomColor: C.ink3, marginBottom: 6 },
  down: { position: 'absolute', left: -32, width: 26, borderRightWidth: 1, borderRightColor: C.ink3, alignItems: 'center', justifyContent: 'center' },
  size: { ...sans(12.5, '600', 1.2), color: C.ink2, textAlign: 'center' },
  shadow: { backgroundColor: '#fff', elevation: 3, borderRadius: 2 },
  a4: { backgroundColor: '#fff', elevation: 3, borderRadius: 2, overflow: 'hidden' },
  cut: { borderWidth: 0.75, borderStyle: 'dashed', borderColor: 'rgba(62,41,51,0.28)' },
});
