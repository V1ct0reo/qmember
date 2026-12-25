// All years at a glance: one row per decade that has memories, one patch per year (ADR 0025).
// The patches are narrow, so it is a surface to slide a finger over; what it is on is shown above.

import { useMemo, useRef, type ComponentRef } from 'react';
import { Image, PanResponder, StyleSheet, Text, View } from 'react-native';

import type { Memory } from '../api';
import { fullness, patchDecade, quiltLines, quiltOf, type Patch } from '../model/quilt';
import { useArchive } from '../state/useArchive';
import { C, sans, serif, tintOf } from '../theme';
import { Icon } from './Icon';
import { Thumb } from './Media';

const LABEL_W = 56;
const SOME_W = 1.25;
/** With few decades the rows stay patches instead of stretching over the screen. */
const ROW_MAX = 84;
const HEIGHTS = ['0%', '50%', '62%', '76%', '88%', '100%'] as const;

export function Quilt({ memories, current, here, onOver, onPick, height }: {
  memories: Memory[]; current: Patch | null;
  /** Where the library is now. */
  here?: Patch; onOver: (p: Patch) => void; onPick?: (p: Patch) => void; height?: number;
}) {
  const archive = useArchive();
  const q = useMemo(() => quiltOf(memories, new Date().getFullYear()), [memories]);
  const box = useRef({ w: 1, h: 1 });
  const view = useRef<ComponentRef<typeof View>>(null);
  const origin = useRef({ x: 0, y: 0 });
  const last = useRef<Patch | null>(null);
  const live = useRef({ q, onOver, onPick });
  live.current = { q, onOver, onPick };

  const at = (pageX: number, pageY: number): Patch | null => {
    const { rows } = live.current.q;
    const n = quiltLines(live.current.q);
    if (n === 0) return null;
    const r = Math.max(0, Math.min(n - 1, Math.floor(((pageY - origin.current.y) / box.current.h) * n)));
    if (r === rows.length) return 'x';
    const x = pageX - origin.current.x - LABEL_W;
    const unit = (box.current.w - LABEL_W) / (10 + SOME_W);
    const i = Math.max(0, Math.min(10, Math.floor(x / unit)));
    const row = rows[r];
    return i === 10 ? `d${row.decade}` : (row.years[Math.min(i, row.years.length - 1)].year);
  };
  const pan = useMemo(() => {
    const move = (e: { nativeEvent: { pageX: number; pageY: number } }) => {
      const p = at(e.nativeEvent.pageX, e.nativeEvent.pageY);
      if (p !== null && p !== last.current) {
        last.current = p;
        live.current.onOver(p);
      }
    };
    return PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onMoveShouldSetPanResponder: () => true,
      onPanResponderTerminationRequest: () => false,
      onPanResponderGrant: (e) => { last.current = null; move(e); },
      onPanResponderMove: move,
      onPanResponderRelease: () => { if (last.current !== null) live.current.onPick?.(last.current); },
    });
  }, []);

  const picture = (list: Memory[], t: ReturnType<typeof tintOf>) => {
    const m = list.find((x) => x.poster);
    const uri = m ? archive.url(m, 'thumb') : null;
    return uri ? <Image source={{ uri }} style={StyleSheet.absoluteFill} /> : (
      <View style={[StyleSheet.absoluteFill, { alignItems: 'center', justifyContent: 'center' }]}><Icon name={list[0].kind === 'audio' ? 'mic' : 'doc'} size={13} color={t.deep} /></View>
    );
  };
  const patch = (key: Patch, text: string, list: Memory[], grow: number, dashed?: boolean) => {
    const t = tintOf(patchDecade(key));
    const on = current === key;
    return (
      <View key={key} accessible accessibilityRole="button" accessibilityLabel={`${dashed ? `Some time in the ${text}` : key}, ${list.length === 0 ? 'nothing yet' : `${list.length} ${list.length === 1 ? 'memory' : 'memories'}`}`}
        accessibilityState={{ selected: on }} accessibilityActions={[{ name: 'activate' }]} onAccessibilityAction={() => { onOver(key); onPick?.(key); }}
        style={[styles.patch, { flex: grow }, dashed && { borderLeftWidth: 1, borderLeftColor: t.mid }, here === key && { backgroundColor: C.card, borderWidth: 1.5, borderColor: C.ink2 }, on && { backgroundColor: C.card, borderWidth: 2, borderColor: C.ink }]}>
        <View style={{ flex: 1, justifyContent: 'flex-end' }}>
          {list.length > 0 && <View style={{ height: HEIGHTS[fullness(list.length)], borderRadius: 5, overflow: 'hidden', backgroundColor: t.mid }}>{picture(list, t)}</View>}
        </View>
        <Text style={[sans(10.5, list.length > 0 ? '700' : '400', 1.25), { color: t.deep, textAlign: 'center' }]} numberOfLines={1} allowFontScaling={false}>{text}</Text>
      </View>
    );
  };

  return (
    <View ref={view} {...pan.panHandlers} collapsable={false} style={[{ paddingHorizontal: 0 }, height ? { height } : { flex: 1, maxHeight: quiltLines(q) * ROW_MAX }]}
      onLayout={(e) => {
        box.current = { w: e.nativeEvent.layout.width, h: e.nativeEvent.layout.height };
        view.current?.measureInWindow((x, y) => { origin.current = { x, y }; });
      }}
      onTouchStart={() => view.current?.measureInWindow((x, y) => { origin.current = { x, y }; })}>
      {q.rows.map((r) => {
        const t = tintOf(r.decade);
        const missing = 10 - r.years.length;
        return (
          <View key={r.decade} style={[styles.row, { backgroundColor: t.patch }]}>
            <View style={styles.label}>
              <Text style={[serif(14.5, 1.1), { color: t.deep }]} numberOfLines={1} allowFontScaling={false}>{r.decade}s</Text>
              <Text style={[sans(11.5, '600', 1.2), { color: t.deep }]} allowFontScaling={false}>{r.count}</Text>
            </View>
            {r.years.map((y) => patch(y.year, String(y.year).slice(2), y.memories, 1))}
            {missing > 0 && <View style={{ flex: missing }} />}
            {patch(`d${r.decade}`, `’${String(r.decade).slice(2)}s`, r.some, SOME_W, true)}
          </View>
        );
      })}
      {q.undated.length > 0 && (
        <View style={[styles.row, { borderWidth: current === 'x' ? 2 : 1.5, borderColor: current === 'x' ? C.ink : tintOf('x').mid }]}>
          <View style={styles.label}>
            <Text style={[serif(12.5, 1.1), { color: tintOf('x').deep }]} numberOfLines={1} allowFontScaling={false}>No date</Text>
            <Text style={[sans(11.5, '600', 1.2), { color: tintOf('x').deep }]} allowFontScaling={false}>{q.undated.length}</Text>
          </View>
          <View style={{ flexDirection: 'row', gap: 4, alignItems: 'center' }}>
            {q.undated.slice(0, 5).map((m) => <Thumb key={m.id} memory={m} uri={archive.url(m, 'thumb')} size={38} radius={8} />)}
          </View>
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flex: 1, flexDirection: 'row', gap: 0, borderRadius: 12, paddingVertical: 3, paddingRight: 0, marginBottom: 4, overflow: 'hidden' },
  label: { width: LABEL_W, paddingLeft: 9, justifyContent: 'center' },
  patch: { borderRadius: 7, paddingHorizontal: 1.5 },
});
