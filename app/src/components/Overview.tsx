// The one overview (ADR 0025): every memory in one of four layouts, with the colour of its
// decade behind it. Choosing a range by holding and dragging, and the size of the pictures by
// two fingers, work on the computed rectangles (model/layout.ts), never on mounted views.

import { forwardRef, memo, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState, type ComponentRef, type ReactNode } from 'react';
import {
  Animated, Pressable, RefreshControl, ScrollView, StyleSheet, Text, View, useWindowDimensions,
  type NativeScrollEvent, type NativeSyntheticEvent,
} from 'react-native';
import { GestureDetector, usePanGesture, usePinchGesture, useSimultaneousGestures } from 'react-native-gesture-handler';
import Svg, { Defs, LinearGradient, Rect, Stop } from 'react-native-svg';

import QmemberUpload from '../../modules/qmember-upload';
import { displayTitle, formatDuration, formatRecordedDate, kindLabel, type Memory } from '../api';
import {
  bandsOf, COLUMNS, columnsAfterPinch, firstVisible, indexAt, layOut, rangeSelection, type Band, type Item, type Layout,
} from '../model/layout';
import { sortOf, whenOf } from '../model/time';
import { useArchive } from '../state/useArchive';
import { C, sans, serif, tintOf } from '../theme';
import { Icon } from './Icon';
import { Media } from './Media';

/** How near to the edge a finger makes the list move by itself, and how fast at most. */
const EDGE = 76;
const EDGE_SPEED = 0.8; // points per millisecond

export interface OverviewHandle {
  /** The first memory in view. */
  current(): Memory | null;
  /** Scrolls to the first memory at or before this time (model/time sortOf); null: those without a date. */
  jumpTo(sort: number | null): void;
}

export interface OverviewProps {
  memories: Memory[];
  layout: Layout;
  columns: number;
  onColumns: (n: number) => void;
  onOpen: (memory: Memory) => void;
  /** The chosen ones, or null while nothing is being chosen. */
  chosen: ReadonlySet<string> | null;
  /** Called by a hold, a drag, and a tap while choosing. Absent: nothing can be chosen. */
  onChoose?: (next: Set<string>) => void;
  headings?: boolean;
  fresh?: ReadonlySet<string>;
  /** Shows who added each one, in tiles. */
  showWho?: boolean;
  /** Without the marks for codes. */
  bare?: boolean;
  /** Fades memories that have a code, and marks those on the sheet (the QR codes tab). There a tap always chooses, so empty check boxes only show once something is chosen. */
  onSheet?: ReadonlySet<string>;
  /** Space a floating header covers, and the part of it that stays when folded. */
  top?: number;
  fold?: number;
  bottom?: number;
  /** Height of a bar that lies over the lower end. */
  covered?: number;
  /** Scrolls with the memories, above them. */
  header?: ReactNode;
  empty?: ReactNode;
  onScrollY?: (y: number, direction: 'up' | 'down') => void;
  onCurrent?: (memory: Memory) => void;
  refreshing?: boolean;
  onRefresh?: () => void;
}

const Fade = ({ from, to, height, width }: { from: string; to: string; height: number; width: number | string }) => (
  <Svg width={width} height={height}>
    <Defs><LinearGradient id="g" x1="0" y1="0" x2="0" y2="1"><Stop offset="0" stopColor={from} /><Stop offset="1" stopColor={to} /></LinearGradient></Defs>
    <Rect width="100%" height="100%" fill="url(#g)" />
  </Svg>
);

const BandView = memo(function BandView({ band, stripe }: { band: Band; stripe: boolean }) {
  const a = tintOf(band.from);
  const b = tintOf(band.decade);
  return (
    <View pointerEvents="none" style={{ position: 'absolute', left: 0, right: 0, top: band.top, height: band.height + 1, backgroundColor: b.wash }}>
      {band.fade > 1 && <Fade from={a.wash} to={b.wash} height={band.fade} width="100%" />}
      {stripe && (
        <View style={{ position: 'absolute', left: 0, top: 0, bottom: 0, width: 5, backgroundColor: b.mid }}>
          {band.fade > 1 && <Fade from={a.mid} to={b.mid} height={band.fade} width={5} />}
        </View>
      )}
    </View>
  );
});

interface CellProps {
  item: Extract<Item, { type: 'memory' }>;
  layout: Layout;
  dense: boolean;
  uri: string | null;
  code: boolean;
  onSheet: boolean;
  fade: boolean;
  fresh: boolean;
  choosing: boolean;
  chosen: boolean;
  who?: string;
  onPress: (memory: Memory) => void;
}

const Cell = memo(function Cell({ item, layout, dense, uri, code, onSheet, fade, fresh, choosing, chosen, who, onPress }: CellProps) {
  const { memory } = item;
  const t = tintOf(sortOf(memory) === null ? 'x' : Math.floor(sortOf(memory)! / 10) * 10);
  const [year, rest] = whenOf(memory);
  const title = memory.title !== '' ? memory.title : 'No title yet';
  const label = [displayTitle(memory), formatRecordedDate(memory), kindLabel(memory) ?? '', code ? 'has a QR code' : '', onSheet ? 'on the sheet' : ''].filter(Boolean).join(', ');
  const mark = code ? <View style={[styles.mark, dense && styles.markSmall]}><Icon name="qrs" size={dense ? 13 : 16} color={C.plum} /></View>
    : onSheet ? <View style={[styles.mark, dense && styles.markSmall, { backgroundColor: C.plum }]}><Icon name="sheet" size={13} color={C.onPlum} /></View> : null;
  const check = choosing && (
    <View style={[styles.check, dense && styles.checkSmall, chosen && { backgroundColor: C.plum, borderColor: '#fff8ef' }]}>
      {chosen && <Icon name="check" size={dense ? 12 : 15} color={C.onPlum} />}
    </View>
  );
  const press = {
    accessibilityRole: 'button' as const, accessibilityLabel: label, onPress: () => onPress(memory),
    accessibilityState: choosing ? { selected: chosen } : undefined,
    style: { position: 'absolute' as const, left: item.x, top: item.y, width: item.w, height: item.h },
  };
  const veil = chosen && <View pointerEvents="none" style={styles.veil} />;

  if (layout === 'list') {
    const details = [
      memory.kind === 'image' ? '' : `${memory.kind === 'audio' ? 'Recording' : memory.kind === 'video' ? 'Video' : 'Document'} ${formatDuration(memory.duration_seconds)}`.trim(),
      (memory.people ?? []).slice(0, 2).join(', ') + ((memory.people?.length ?? 0) > 2 ? ` +${memory.people!.length - 2}` : ''),
      who ? `by ${who}` : '',
    ].filter(Boolean).join(' · ');
    return (
      <Pressable {...press} style={[press.style, styles.listRow, chosen && { backgroundColor: 'rgba(83,48,68,0.12)' }]}>
        <View style={styles.listWhen}>
          {item.first && <Text style={[serif(19, 1.1), { color: t.deep }]} numberOfLines={1}>{year}</Text>}
          {rest !== '' && <Text style={[sans(12.5, '600'), { color: C.ink2 }]} numberOfLines={1}>{rest}</Text>}
        </View>
        <View style={styles.listThumb}><Media memory={memory} uri={uri} />{check}</View>
        <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
          <Text style={[sans(15.5, '600', 1.25), memory.title === '' && { color: C.ink2 }]} numberOfLines={2}>{title}{fresh ? '  · new' : ''}</Text>
          {details !== '' && <Text style={[sans(13), { color: C.ink2 }]} numberOfLines={1}>{details}</Text>}
        </View>
        {code && <View style={[styles.markInline, { backgroundColor: t.patch }]}><Icon name="qrs" size={16} color={t.deep} /></View>}
      </Pressable>
    );
  }
  if (layout === 'tiles') {
    const long = formatRecordedDate(memory);
    const short = `${rest} ${year}`.trim();
    return (
      <Pressable {...press} style={[press.style, styles.tile]}>
        <View style={styles.tileMedia}><Media memory={memory} uri={uri} size="medium" />{veil}{mark}{check}{fresh && <Text style={styles.fresh}>new</Text>}</View>
        <Text style={[sans(14.5, '600', 1.25), styles.tileTitle, memory.title === '' && { color: C.ink2 }]} numberOfLines={1}>{title}</Text>
        <Text style={[sans(12.5), styles.tileDate]} numberOfLines={1}>
          <Text style={{ fontWeight: '600', color: t.deep }}>{year === '?' ? 'No date yet' : item.w < 140 && short.length < long.length ? short : long}</Text>
          {who ? ` · ${who}` : ''}
        </Text>
      </Pressable>
    );
  }
  return (
    <Pressable {...press} style={[press.style, { borderRadius: 5, overflow: 'hidden', backgroundColor: fade ? C.card : t.patch }, fresh && { borderWidth: 2.5, borderColor: C.coral }]}>
      <View style={[StyleSheet.absoluteFill, fade && { opacity: 0.34 }]}>
        <Media memory={memory} uri={uri} size={item.w < 88 ? 'small' : 'large'} words={layout === 'gallery' && item.w >= 88 && !choosing} badge={layout === 'gallery' && !dense} />
      </View>
      {veil}{mark}{check}
    </Pressable>
  );
});

export const Overview = memo(forwardRef<OverviewHandle, OverviewProps>(function Overview(props, ref) {
  const { memories, layout, columns, onColumns, onOpen, chosen, onChoose, headings, fresh, showWho, bare, onSheet, top = 0, fold = 0, bottom = 24, covered = 0, header, empty, onScrollY, onCurrent, refreshing, onRefresh } = props;
  const archive = useArchive();
  const window = useWindowDimensions();
  const [size, setSize] = useState({ width: window.width, height: window.height });
  const [headerH, setHeaderH] = useState(0);
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const y = useRef(0);
  // What is mounted: 500 above and 800 below the screen, renewed every 250.
  const [slice, setSlice] = useState(0);

  const { items, bands, height } = useMemo(() => {
    const laid = layOut(memories, { layout, columns, width: size.width, headings, fresh, bottom });
    const h = Math.max(laid.height, size.height - top - headerH);
    return { items: laid.items, bands: layout === 'mini' ? [] : bandsOf(laid.items, h), height: h };
  }, [memories, layout, columns, size, headings, fresh, bottom, top, headerH]);
  const offset = top + headerH; // where the items begin inside the scrolled content

  // Live values for the gestures, which outlive a render.
  const now = useRef({ items, offset, memories, chosen, onChoose, columns, layout, size, fold, covered });
  now.current = { items, offset, memories, chosen, onChoose, columns, layout, size, fold, covered };

  const drag = useRef<{ before: ReadonlySet<string>; anchor: number; at: number; x: number; y: number; startY: number; moved: boolean; timer: ReturnType<typeof setInterval>; last: number } | null>(null);
  const tell = useRef({ onScrollY, onCurrent });
  tell.current = { onScrollY, onCurrent };
  const report = useCallback((value: number, before: number) => {
    tell.current.onScrollY?.(value, value > before ? 'down' : 'up');
    const s = Math.floor(value / 250);
    setSlice((old) => (old === s ? old : s));
    if (tell.current.onCurrent) {
      const it = firstVisible(now.current.items, value - now.current.offset + now.current.fold);
      if (it) tell.current.onCurrent(it.memory);
    }
  }, []);
  const onScroll = useCallback((e: NativeSyntheticEvent<NativeScrollEvent>) => {
    // While a drag moves the list itself, these reports lag behind and would pull it back.
    if (drag.current) return;
    const value = e.nativeEvent.contentOffset.y;
    const before = y.current;
    y.current = value;
    report(value, before);
  }, [report]);

  const scrollTo = useCallback((value: number) => {
    const max = Math.max(0, now.current.offset + heightRef.current - now.current.size.height);
    const target = Math.max(0, Math.min(max, value));
    scroll.current?.scrollTo({ y: target, animated: false });
    const before = y.current;
    y.current = target;
    report(target, before);
  }, [report]);
  const heightRef = useRef(height);
  heightRef.current = height;

  /* Staying at the same memory when the layout or the number of columns changes. */
  const anchor = useRef<{ id: string; part: number; at: number } | null>(null);
  const settle = useRef(false);
  const again = useRef<ReturnType<typeof setTimeout> | null>(null);
  const lastShape = useRef(`${layout} ${columns}`);
  const shape = `${layout} ${columns}`;
  if (lastShape.current !== shape) {
    lastShape.current = shape;
    settle.current = true;
  }
  const keepFirst = useRef(layout);
  const shown = useRef(items); // as last drawn
  useEffect(() => {
    if (!settle.current) return;
    settle.current = false;
    const a = anchor.current;
    anchor.current = null;
    if (!a) return;
    const it = items.find((i) => i.type === 'memory' && i.memory.id === a.id);
    if (!it) return;
    // The new height has to reach the native view first, or it would stop at the old end. And
    // while the fingers of a pinch are still being lifted, the native view ignores a scroll, so
    // it is told once more.
    const target = offset + it.y + a.part * it.h - a.at;
    requestAnimationFrame(() => scrollTo(target));
    again.current = setTimeout(() => scrollTo(target), 90);
  }, [items, offset, scrollTo, shape]);
  useEffect(() => () => { if (again.current) clearTimeout(again.current); }, []);
  if (keepFirst.current !== layout) {
    // Another layout: the first memory in view stays the first.
    keepFirst.current = layout;
    const seen = y.current > 40 ? firstVisible(shown.current, y.current - offset + fold) : null;
    if (anchor.current === null && seen) anchor.current = { id: seen.memory.id, part: 0, at: fold + 6 };
  }
  useEffect(() => {
    shown.current = items;
  }, [items]);

  useImperativeHandle(ref, () => ({
    current: () => firstVisible(now.current.items, y.current - now.current.offset + now.current.fold)?.memory ?? null,
    jumpTo(sort) {
      const list = now.current.items;
      const i = list.findIndex((x) => x.type === 'memory' && (sort === null ? sortOf(x.memory) === null : sortOf(x.memory) !== null && sortOf(x.memory)! <= sort));
      const target = i >= 0 ? i : list.length - 1;
      if (target < 0) return;
      const before = list[target - 1];
      const from = before && before.type !== 'memory' && before.y <= list[target].y ? before.y : list[target].y;
      scrollTo(now.current.offset + from - now.current.fold - 6);
    },
  }), [scrollTo]);

  /* ---------- hold and drag ---------- */
  const reach = useCallback(() => {
    const d = drag.current;
    if (!d) return;
    const i = indexAt(now.current.items, d.x, d.y + y.current - now.current.offset);
    if (i < 0 || i === d.at) return;
    d.at = i;
    now.current.onChoose?.(rangeSelection(now.current.memories.map((m) => m.id), d.before, d.anchor, i));
  }, []);
  const endDrag = useCallback(() => {
    if (drag.current) clearInterval(drag.current.timer);
    drag.current = null;
  }, []);
  useEffect(() => endDrag, [endDrag]);

  const pan = usePanGesture({
    enabled: onChoose !== undefined,
    runOnJS: true,
    maxPointers: 1,
    activateAfterLongPress: chosen === null ? 420 : 280,
    onActivate: (e) => {
      const i = indexAt(now.current.items, e.x, e.y + y.current - now.current.offset);
      if (i < 0 || e.y + y.current < now.current.offset) return;
      void QmemberUpload.holdFeedback().catch(() => undefined);
      const timer = setInterval(() => {
        const d = drag.current;
        if (!d) return;
        const t = Date.now();
        const ms = Math.min(100, t - d.last);
        d.last = t;
        if (!d.moved) return;
        const topEdge = now.current.fold + EDGE;
        const bottomEdge = now.current.size.height - now.current.covered - EDGE;
        const v = d.y < topEdge ? (d.y - topEdge) / EDGE : d.y > bottomEdge ? (d.y - bottomEdge) / EDGE : 0;
        if (v === 0) return;
        scrollTo(y.current + Math.max(-1, Math.min(1, v)) * ms * EDGE_SPEED);
        reach();
      }, 16);
      drag.current = { before: now.current.chosen ?? new Set(), anchor: i, at: -1, x: e.x, y: e.y, startY: e.y, moved: false, timer, last: Date.now() };
      reach();
    },
    onUpdate: (e) => {
      const d = drag.current;
      if (!d) return;
      d.x = e.x;
      d.y = e.y;
      if (Math.abs(e.y - d.startY) > 10) d.moved = true;
      reach();
    },
    onFinalize: endDrag,
  });

  /* ---------- two fingers ---------- */
  const [zoom] = useState(() => new Animated.Value(1));
  const [origin, setOrigin] = useState<[number, number]>([0, 0]);
  const scaleNow = useRef(1);
  const pinching = useRef<{ x: number; y: number } | null>(null);
  const pinch = usePinchGesture({
    enabled: layout !== 'list',
    runOnJS: true,
    onActivate: (e) => {
      if (drag.current) return;
      pinching.current = { x: e.focalX, y: e.focalY };
      setOrigin([e.focalX, e.focalY + y.current - offset]);
    },
    onUpdate: (e) => {
      if (!pinching.current || layout === 'list') return;
      const r = COLUMNS[layout];
      scaleNow.current = Math.max((columns / r.max) * 0.9, Math.min((columns / r.min) * 1.1, e.scale));
      zoom.setValue(scaleNow.current);
    },
    onFinalize: () => {
      const p = pinching.current;
      pinching.current = null;
      if (!p || layout === 'list') return;
      const next = columnsAfterPinch(columns, scaleNow.current, COLUMNS[layout]);
      const at = p.y + y.current - offset;
      const it = items.find((i) => i.type === 'memory' && i.index === indexAt(items, p.x, at));
      if (next !== columns && it?.type === 'memory') {
        anchor.current = { id: it.memory.id, part: Math.max(0, Math.min(1, (at - it.y) / it.h)), at: p.y };
        zoom.setValue((scaleNow.current * next) / columns);
        onColumns(next);
      }
      Animated.timing(zoom, { toValue: 1, duration: 200, useNativeDriver: false }).start();
      scaleNow.current = 1;
    },
  });
  const gesture = useSimultaneousGestures(pan, pinch);

  const press = useRef<(m: Memory) => void>(() => undefined);
  press.current = (m) => {
    if (chosen === null) return onOpen(m);
    const next = new Set(chosen);
    if (!next.delete(m.id)) next.add(m.id);
    onChoose?.(next);
  };
  const onPress = useCallback((m: Memory) => press.current(m), []);

  const from = slice * 250 - offset - 500;
  const to = slice * 250 - offset + size.height + 1050;
  const dense = layout === 'gallery' ? columns >= 5 : layout === 'mini';
  const choosing = chosen !== null && (onSheet === undefined || chosen.size > 0);

  return (
    <GestureDetector gesture={gesture}>
      <View style={{ flex: 1 }} collapsable={false} onLayout={(e) => {
        const { width, height: h } = e.nativeEvent.layout;
        if (Math.abs(width - size.width) > 0.5 || Math.abs(h - size.height) > 0.5) setSize({ width, height: h });
      }}>
        <ScrollView ref={scroll} onScroll={onScroll} scrollEventThrottle={16} showsVerticalScrollIndicator={false} keyboardShouldPersistTaps="handled"
          refreshControl={onRefresh && <RefreshControl refreshing={!!refreshing} onRefresh={onRefresh} progressViewOffset={top} colors={[C.plum]} />}>
          {/* The first decade's colour also lies under the floating header. */}
          <View style={{ height: top, backgroundColor: bands[0] ? tintOf(bands[0].decade).wash : undefined }} />
          {header && <View onLayout={(e) => setHeaderH(e.nativeEvent.layout.height)}>{header}</View>}
          <Animated.View style={{ height, transform: [{ scale: zoom }], transformOrigin: [origin[0], origin[1], 0] }}>
            {bands.map((b, i) => (b.top < to && b.top + b.height > from ? <BandView key={i} band={b} stripe={layout === 'list'} /> : null))}
            {memories.length === 0 && <View style={styles.empty}>{typeof empty === 'string' ? <Text style={[sans(15.5), { color: C.ink2, textAlign: 'center' }]}>{empty}</Text> : empty}</View>}
            {items.map((it) => {
              if (it.y + it.h < from || it.y > to) return null;
              const box = { position: 'absolute' as const, left: it.x, top: it.y, width: it.w, height: it.h };
              if (it.type === 'heading') {
                const t = tintOf(it.decade);
                return (
                  <View key={`h${it.decade}`} style={[box, styles.heading]}>
                    <Text style={[serif(25, 1.1), { color: t.deep }]} accessibilityRole="header">{it.decade === 'x' ? 'No date yet' : `The ${it.decade}s`}</Text>
                    <Text style={[sans(13.5), { color: t.deep, flexShrink: 1 }]} numberOfLines={1}>{it.decade === 'x' ? 'Somebody may know' : `${it.count} ${it.count === 1 ? 'memory' : 'memories'}`}</Text>
                  </View>
                );
              }
              if (it.type === 'year') {
                const t = tintOf(it.decade);
                return (
                  <View key={`y${it.year ?? it.decade}-${it.y}-${it.x}`} style={[box, styles.year, { backgroundColor: t.patch }]}>
                    <Text style={[serif(Math.min(27, it.w * 0.25), 1.1), { color: t.deep }]}>{it.year ?? (it.decade === 'x' ? '?' : `${it.decade}s`)}</Text>
                    {it.year === null && it.w > 80 && <Text style={[sans(12, '600'), { color: t.deep }]}>{it.decade === 'x' ? 'no date yet' : 'some time'}</Text>}
                  </View>
                );
              }
              const m = it.memory;
              const code = archive.hasCode(m.id);
              return (
                <Cell key={m.id} item={it} layout={layout} dense={dense} uri={archive.url(m, it.w > 230 && layout !== 'list' ? 'poster' : 'thumb')} code={code && !bare}
                  fade={onSheet !== undefined && code} onSheet={!!onSheet?.has(m.id)} fresh={!!fresh?.has(m.id)} choosing={choosing} chosen={!!chosen?.has(m.id)}
                  who={showWho || layout === 'list' ? archive.personName(m.uploaded_by) : undefined} onPress={onPress} />
              );
            })}
          </Animated.View>
        </ScrollView>
      </View>
    </GestureDetector>
  );
}));

const styles = StyleSheet.create({
  empty: { position: 'absolute', top: 30, left: 28, right: 28, alignItems: 'center', gap: 12 },
  heading: { flexDirection: 'row', alignItems: 'baseline', gap: 10, paddingHorizontal: 16, paddingTop: 20 },
  year: { borderRadius: 5, justifyContent: 'flex-end', padding: 9 },
  listRow: { flexDirection: 'row', alignItems: 'center', gap: 12, paddingRight: 14 },
  listWhen: { width: 70, paddingLeft: 15, gap: 2 },
  listThumb: { width: 62, height: 62, borderRadius: 13, overflow: 'hidden' },
  tile: { backgroundColor: C.card, borderRadius: 17, padding: 6, borderWidth: 1, borderColor: C.line },
  tileMedia: { flex: 1, borderRadius: 12, overflow: 'hidden' },
  tileTitle: { height: 24, paddingTop: 5, paddingHorizontal: 5 },
  tileDate: { height: 20, paddingHorizontal: 5, color: C.ink2 },
  mark: { position: 'absolute', right: 5, top: 5, width: 23, height: 23, borderRadius: 8, backgroundColor: 'rgba(255,251,246,0.92)', alignItems: 'center', justifyContent: 'center' },
  markSmall: { right: 3, top: 3, width: 18, height: 18, borderRadius: 6 },
  markInline: { width: 24, height: 24, borderRadius: 8, alignItems: 'center', justifyContent: 'center' },
  check: { position: 'absolute', left: 6, top: 6, width: 24, height: 24, borderRadius: 9, borderWidth: 1.5, borderColor: 'rgba(62,41,51,0.45)', backgroundColor: 'rgba(255,251,246,0.8)', alignItems: 'center', justifyContent: 'center' },
  checkSmall: { left: 4, top: 4, width: 19, height: 19, borderRadius: 7 },
  veil: { position: 'absolute', left: 0, right: 0, top: 0, bottom: 0, backgroundColor: 'rgba(83,48,68,0.28)', borderWidth: 3, borderColor: C.plum },
  fresh: { ...sans(11.5, '700', 1.2), position: 'absolute', left: 7, bottom: 7, color: '#fff', backgroundColor: C.alert, borderRadius: 7, paddingHorizontal: 7, paddingVertical: 3, overflow: 'hidden' },
});
