// All of time at a glance: rows of patches in four steps of closeness (model/quilt.ts), all on the
// same grid. A thin line with the longer time in it (a year over its seasons) parts them. Tap a
// patch or slide a finger over them; what it is on is shown by the screen. Two fingers go closer or
// farther and stay at the time between them. It scrolls when the rows don't fit.

import { useEffect, useMemo, useRef, useState } from 'react';
import { Animated, FlatList, Image, StyleSheet, Text, View } from 'react-native';
import { GestureDetector, useCompetingGestures, usePanGesture, usePinchGesture, useSimultaneousGestures, useTapGesture } from 'react-native-gesture-handler';

import type { Memory } from '../api';
import { DAY_MARKS, DAY_PATCHES, fullness, groupsOf, patchDecade, patchName, patchVague, rowWith, ZOOMS, type Patch, type QuiltCell, type QuiltRow, type Zoom } from '../model/quilt';
import { daysIn } from '../model/time';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif, tintOf, tintOfYear, type Tint } from '../theme';
import { Icon } from './Icon';

/** The grid: a label, six columns and, where a row needs it, a wider one for "some time". */
const LABEL_W = 66;
const END_W = 6;
const COLUMNS = 6;
const SOME_W = 1.2;
/** How the patches of a row share the columns. */
const PATCHES: Record<Zoom, { across: number; lines: number }> = {
  decades: { across: 5, lines: 2 }, years: { across: 6, lines: 2 }, seasons: { across: 3, lines: 1 }, months: { across: DAY_PATCHES, lines: 1 },
};
/** One line per decade, for a quick jump. */
const COMPACT = { across: 10, lines: 1 };
/** Lines share the height between these; below the first one the quilt scrolls. */
const LINE_MIN = 46;
const LINE_MAX = 60;
const COMPACT_MIN = 32;
const TEXT_H = 14;
/** Around the lines of a row, and between two rows. */
const PAD = 4;
const GAP = 4;
/** The line with a year in it. */
const RULE_H = 28;
const HEIGHTS = ['0%', '55%', '66%', '78%', '89%', '100%'] as const;
/** How far two fingers move for the first step, and for each further one in the same go. */
const FIRST_STEP = 1.25;
const NEXT_STEP = 1.6;

const rowTint = (r: QuiltRow): Tint => (r.year === null ? tintOf(r.decade) : tintOfYear(r.year));
/** The colour a patch has among these rows. */
export function tintIn(rows: readonly QuiltRow[], patch: Patch | null): Tint {
  const row = patch === null ? undefined : rows[rowWith(rows, patch)];
  if (patch === null || row === undefined) return NEUTRAL;
  // A decade over its years.
  return patch === row.under && patch.includes('d') ? tintOf(patchDecade(patch)) : rowTint(row);
}

/** What lies under each other: rows, and the lines that part them. */
interface Item { key: string; top: number; height: number; rule: { patch: Patch; n: number } | null; row: QuiltRow | null }
/** A row that knows nothing closer needs only one line. */
const heightOf = (r: QuiltRow, g: Grid) => (r.cells === null ? g.lineH + 2 * PAD + GAP : g.rowH);
function itemsOf(rows: QuiltRow[], grid: Grid): Item[] {
  const items: Item[] = [];
  let top = 0;
  const add = (i: Omit<Item, 'top'>) => { items.push({ ...i, top }); top += i.height; };
  for (const g of groupsOf(rows)) {
    if (g.under !== null) add({ key: `under ${g.under}`, height: RULE_H, rule: { patch: g.under, n: g.rows.reduce((n, r) => n + r.memories.length, 0) }, row: null });
    for (const row of g.rows) add({ key: row.patch, height: heightOf(row, grid), rule: null, row });
  }
  return items;
}

export interface QuiltProps {
  rows: QuiltRow[];
  zoom: Zoom;
  current: Patch | null;
  /** Where the library is now. */
  here?: Patch;
  onOver: (p: Patch) => void;
  /** Lifting the finger. */
  onPick?: (p: Patch) => void;
  /** Two fingers: closer (1) or farther (-1), at this patch; null: at the current one. Absent: one zoom only. */
  onZoom?: (step: 1 | -1, at: Patch | null) => void;
  height?: number;
  /** Decades in one line each. */
  compact?: boolean;
}

/** The sizes all rows share. */
interface Grid { across: number; lines: number; rowH: number; lineH: number; cellW: number; someW: number; pictureW: number }

export function Quilt({ rows, zoom, current, here, onOver, onPick, onZoom, height, compact = false }: QuiltProps) {
  const [box, setBox] = useState<{ w: number; h: number } | null>(null);
  const grid = useMemo((): Grid | null => {
    if (box === null) return null;
    const { across, lines } = compact ? COMPACT : PATCHES[zoom];
    const rules = groupsOf(rows).filter((g) => g.under !== null).length;
    const room = ((box.h - rules * RULE_H) / Math.max(1, rows.length) - 2 * PAD - GAP) / lines;
    const lineH = Math.max(compact ? COMPACT_MIN : LINE_MIN, Math.min(LINE_MAX, Math.floor(room)));
    const some = rows.some((r) => (r.cells?.at(-1)?.memories.length ?? 0) > 0);
    const column = (box.w - LABEL_W - END_W) / (COLUMNS + (some ? SOME_W : 0));
    const cellW = (column * COLUMNS) / across;
    return { across, lines, lineH, rowH: lineH * lines + 2 * PAD + GAP, cellW, someW: column * SOME_W, pictureW: Math.min(column, cellW) - 4 };
  }, [box, rows, zoom, compact]);
  const items = useMemo(() => (grid === null ? [] : itemsOf(rows, grid)), [rows, grid]);
  const total = items.length === 0 ? 0 : items[items.length - 1].top + items[items.length - 1].height;
  const scrolls = box !== null && total > box.h + 1;
  const y = useRef(0);

  const live = useRef({ items, grid, onOver, onPick, onZoom });
  live.current = { items, grid, onOver, onPick, onZoom };

  const at = (px: number, py: number): Patch | null => {
    const { items: all, grid: g } = live.current;
    if (g === null || all.length === 0) return null;
    const down = py + y.current;
    let i = all.findIndex((x) => down < x.top + x.height);
    if (i < 0) i = all.length - 1;
    // The line of the year that is being scrolled through stays at the top, over its rows.
    if (py < RULE_H && y.current > 0 && all[i].row?.under != null) while (i > 0 && all[i].rule === null) i--;
    const { rule, row, top } = all[i];
    if (rule !== null) return rule.patch;
    const x = px - LABEL_W;
    // The label stands for the whole row, and so does a row of pictures.
    if (row!.cells === null || x < 0) return row!.patch;
    const some = row!.cells[row!.cells.length - 1];
    const column = Math.floor(x / g.cellW);
    if (column >= g.across) return some.memories.length > 0 ? some.patch : row!.patch;
    const line = Math.max(0, Math.min(g.lines - 1, Math.floor((down - top - PAD) / g.lineH)));
    return row!.cells[Math.max(0, Math.min(line * g.across + column, row!.cells.length - 2))].patch;
  };
  const last = useRef<Patch | null>(null);
  const over = (px: number, py: number) => {
    const p = at(px, py);
    if (p === null || p === last.current) return;
    last.current = p;
    live.current.onOver(p);
  };
  const pick = () => { if (last.current !== null) live.current.onPick?.(last.current); };

  // While two fingers are down, and until the last one is lifted, nothing is picked.
  const pinching = useRef(false);
  const spoiled = useRef(false);
  const pan = usePanGesture({
    runOnJS: true,
    maxPointers: 1,
    // A quilt that scrolls leaves up and down to the scrolling.
    ...(scrolls ? { activeOffsetX: [-8, 8] as [number, number], failOffsetY: [-10, 10] as [number, number] } : { minDistance: 4 }),
    onBegin: () => { spoiled.current = pinching.current; },
    onActivate: (e) => { last.current = null; if (!spoiled.current) over(e.x, e.y); },
    onUpdate: (e) => { if (!spoiled.current) over(e.x, e.y); },
    onDeactivate: (e) => { if (!e.canceled && !spoiled.current) pick(); },
  });
  const tap = useTapGesture({
    runOnJS: true,
    maxDistance: 10,
    onActivate: (e) => { if (pinching.current || spoiled.current) return; last.current = null; over(e.x, e.y); pick(); },
  });

  const [pop] = useState(() => new Animated.Value(1));
  const pinched = useRef({ scale: 1, steps: 0 });
  const pinch = usePinchGesture({
    enabled: onZoom !== undefined,
    runOnJS: true,
    onActivate: () => { pinching.current = true; spoiled.current = true; pinched.current = { scale: 1, steps: 0 }; },
    onFinalize: () => { pinching.current = false; },
    onUpdate: (e) => {
      const ratio = e.scale / pinched.current.scale;
      const far = pinched.current.steps === 0 ? FIRST_STEP : NEXT_STEP;
      const step = ratio >= far ? 1 : ratio <= 1 / far ? -1 : 0;
      if (step === 0) return;
      // After the first step other rows are under the fingers: it stays with the time it started at.
      const from = pinched.current.steps === 0 ? at(e.focalX, e.focalY) : null;
      pinched.current = { scale: e.scale, steps: pinched.current.steps + 1 };
      live.current.onZoom?.(step, from);
    },
  });
  const gesture = useSimultaneousGestures(pinch, useCompetingGestures(pan, tap));

  // A change of closeness: the new rows grow or shrink into place, around the same time.
  const before = useRef(zoom);
  useEffect(() => {
    if (before.current === zoom) return;
    const closer = ZOOMS.indexOf(zoom) > ZOOMS.indexOf(before.current);
    before.current = zoom;
    pop.setValue(closer ? 0.93 : 1.05);
    Animated.timing(pop, { toValue: 1, duration: 190, useNativeDriver: true }).start();
  }, [zoom, pop]);
  const start = current === null ? undefined : items.find((i) => i.rule?.patch === current || i.row?.patch === current || i.row?.cells?.some((c) => c.patch === current));
  // A row comes to the middle; a line with a year near the top, as its rows are below it.
  const first = box === null || !scrolls || start === undefined ? 0 : Math.max(0, Math.min(total - box.h, start.rule !== null ? start.top - box.h / 6 : start.top + (start.height - box.h) / 2));

  return (
    <GestureDetector gesture={gesture}>
      <View collapsable={false} style={height ? { height } : { flex: 1 }} onLayout={(e) => {
        const { width: w, height: h } = e.nativeEvent.layout;
        setBox((b) => (b !== null && Math.abs(b.w - w) < 0.5 && Math.abs(b.h - h) < 0.5 ? b : { w, h }));
      }}>
        {grid !== null && (
          <Animated.View style={{ flex: 1, transform: [{ scale: pop }] }}>
            <Items key={zoom} items={items} grid={grid} scrolls={scrolls} first={first} current={current} here={here}
              onY={(v) => { y.current = v; }} onPress={(p) => { onOver(p); onPick?.(p); }} />
          </Animated.View>
        )}
      </View>
    </GestureDetector>
  );
}

function Items({ items, grid, scrolls, first, current, here, onY, onPress }: {
  items: Item[]; grid: Grid; scrolls: boolean; first: number; current: Patch | null; here?: Patch; onY: (y: number) => void; onPress: (p: Patch) => void;
}) {
  const list = useRef<FlatList<Item>>(null);
  const [from] = useState(first);
  useEffect(() => {
    onY(from);
    if (from > 0) list.current?.scrollToOffset({ offset: from, animated: false });
    // Only once: afterwards the finger decides.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const rules = useMemo(() => (scrolls ? items.flatMap((x, i) => (x.rule ? [i] : [])) : []), [items, scrolls]);
  return (
    <FlatList ref={list} data={items} keyExtractor={(i) => i.key} stickyHeaderIndices={rules} extraData={[current, here, grid]} scrollEnabled={scrolls} showsVerticalScrollIndicator={false}
      contentOffset={{ x: 0, y: from }} initialNumToRender={items.filter((i) => i.top < from + 900).length} windowSize={7}
      getItemLayout={(_, index) => ({ length: items[index].height, offset: items[index].top, index })} onScroll={(e) => onY(e.nativeEvent.contentOffset.y)} scrollEventThrottle={16}
      renderItem={({ item }) => (item.row === null
        ? <Rule patch={item.rule!.patch} n={item.rule!.n} on={current === item.rule!.patch} onPress={onPress} />
        : <RowView row={item.row} grid={grid} current={current} here={here} onPress={onPress} />)} />
  );
}

const countText = (n: number) => (n === 0 ? 'nothing yet' : `${n} ${n === 1 ? 'memory' : 'memories'}`);
const button = (patch: Patch, n: number, on: boolean, press: (p: Patch) => void) => ({
  accessible: true, accessibilityRole: 'button' as const, accessibilityLabel: `${[patchName(patch), patchVague(patch)].filter(Boolean).join(', ')}, ${countText(n)}`, accessibilityState: { selected: on },
  accessibilityActions: [{ name: 'activate' }], onAccessibilityAction: () => press(patch),
});

/** A thin line, broken by the time that everything below it belongs to. */
function Rule({ patch, n, on, onPress }: { patch: Patch; n: number; on: boolean; onPress: (p: Patch) => void }) {
  return (
    // The ground behind it, for when it stays at the top while its rows go under it.
    <View {...button(patch, n, on, onPress)} style={styles.rule}>
      <View style={styles.line} />
      <Text style={[sans(12.5, '600', 1.4), styles.year, { color: on ? C.ink : C.ink2 }, on && { borderColor: C.ink }]} allowFontScaling={false}>{patchName(patch)}</Text>
      <View style={styles.line} />
    </View>
  );
}

function RowView({ row, grid, current, here, onPress }: { row: QuiltRow; grid: Grid; current: Patch | null; here?: Patch; onPress: (p: Patch) => void }) {
  const t = rowTint(row);
  const whole = current === row.patch;
  const undated = row.patch === 'x';
  const some = row.cells?.at(-1);
  const known = row.cells?.slice(0, -1) ?? [];
  const cell = (c: QuiltCell) => <CellView key={c.patch} cell={c} grid={grid} tint={t} on={current === c.patch} here={here === c.patch} props={button(c.patch, c.memories.length, current === c.patch, onPress)} />;
  // A row that knows nothing closer has the same pictures on the same grid.
  const fit = COLUMNS;
  const shown = row.cells === null ? row.memories.slice(0, row.memories.length > fit ? fit - 1 : fit) : [];

  return (
    <View style={{ height: heightOf(row, grid), paddingBottom: GAP }}>
      <View style={[styles.row, undated ? { borderWidth: 1.5, borderColor: t.mid, paddingVertical: PAD - 1.5 } : { backgroundColor: t.patch }]}>
        <View style={styles.label} {...button(row.patch, row.memories.length, whole, onPress)}>
          <Text style={[serif(14.5, 1.3), { color: t.deep }]} numberOfLines={1} adjustsFontSizeToFit allowFontScaling={false}>{row.title}</Text>
          {row.sub !== '' && <Text style={[sans(10.5, '600', 1.2), { color: t.deep }]} numberOfLines={1} allowFontScaling={false}>{row.sub}</Text>}
        </View>
        {row.cells === null ? (
          <View style={styles.pictures}>
            {shown.map((m) => <View key={m.id} style={{ width: grid.pictureW, height: grid.lineH - TEXT_H, borderRadius: 6, overflow: 'hidden', backgroundColor: t.mid }}><Picture memory={m} tint={t} /></View>)}
            {row.memories.length > shown.length && <Text importantForAccessibility="no" style={[sans(15, '700'), { color: t.deep }]} allowFontScaling={false}>…</Text>}
          </View>
        ) : (
          <>
            {/* Time that hasn't come yet leaves its place empty. */}
            <View style={{ width: grid.cellW * grid.across }}>
              {known[0]?.text === '' && <DayMarks month={row.patch} width={grid.cellW * grid.across} color={t.deep} />}
              {Array.from({ length: grid.lines }, (_, i) => <View key={i} style={{ flexDirection: 'row', height: grid.lineH }}>{known.slice(i * grid.across, (i + 1) * grid.across).map(cell)}</View>)}
            </View>
            {some !== undefined && some.memories.length > 0 && <View style={{ height: grid.lineH }}>{cell(some)}</View>}
          </>
        )}
        {(whole || here === row.patch) && <View pointerEvents="none" style={[styles.outline, !whole && { borderWidth: 1.5, borderColor: C.ink2 }]} />}
      </View>
    </View>
  );
}

/** A few days of the month, where they are, so that one sees roughly when. */
function DayMarks({ month, width, color }: { month: Patch; width: number; color: string }) {
  const [year, m] = month.slice(1).split('-').map(Number);
  const days = daysIn(year, m);
  return (
    <View pointerEvents="none" importantForAccessibility="no-hide-descendants" style={[StyleSheet.absoluteFill, { zIndex: 1 }]}>
      {DAY_MARKS.filter((d) => d <= days).map((d) => <Text key={d} style={[styles.mark, { position: 'absolute', bottom: 0, width: 24, left: Math.min(width - 24, Math.max(-6, ((d - 0.5) / days) * width - 12)), color }]} allowFontScaling={false}>{d}</Text>)}
    </View>
  );
}

function Picture({ memory, tint }: { memory: Memory; tint: Tint }) {
  const archive = useArchive();
  const uri = memory.poster ? archive.url(memory, 'thumb') : null;
  return uri ? <Image source={{ uri }} style={StyleSheet.absoluteFill} /> : (
    <View style={[StyleSheet.absoluteFill, { alignItems: 'center', justifyContent: 'center' }]}><Icon name={memory.kind === 'audio' ? 'mic' : 'doc'} size={14} color={tint.deep} /></View>
  );
}

function CellView({ cell, grid, tint: t, on, here, props }: { cell: QuiltCell; grid: Grid; tint: Tint; on: boolean; here: boolean; props: object }) {
  const n = cell.memories.length;
  const width = cell.some ? grid.someW : grid.cellW;
  // Those with a picture first; a wide patch has room for more than one.
  const shown = [...cell.memories.filter((m) => m.poster), ...cell.memories.filter((m) => !m.poster)].slice(0, Math.max(1, Math.floor(width / (grid.pictureW + 4) + 0.01)));
  return (
    <View {...props} style={[styles.patch, { width }, (on || here) && { backgroundColor: C.card }]}>
      <View style={styles.stack}>
        {shown.map((m) => <View key={m.id} style={{ width: grid.pictureW, height: HEIGHTS[fullness(n)], borderRadius: 6, overflow: 'hidden', backgroundColor: t.mid }}><Picture memory={m} tint={t} /></View>)}
      </View>
      <Text style={[styles.mark, { color: t.deep }]} numberOfLines={1} adjustsFontSizeToFit allowFontScaling={false}>{cell.text}</Text>
      {(on || here) && <View pointerEvents="none" style={[styles.outline, { borderRadius: 8 }, !on && { borderWidth: 1.5, borderColor: C.ink2 }]} />}
    </View>
  );
}

const styles = StyleSheet.create({
  rule: { height: RULE_H, flexDirection: 'row', alignItems: 'center', paddingHorizontal: 4, paddingBottom: 2, backgroundColor: NEUTRAL.wash },
  line: { flex: 1, height: 1, backgroundColor: NEUTRAL.mid },
  year: { marginHorizontal: 4, paddingHorizontal: 8, borderRadius: 10, borderWidth: 1.5, borderColor: 'transparent' },
  row: { flex: 1, flexDirection: 'row', borderRadius: 12, paddingVertical: PAD, overflow: 'hidden' },
  label: { width: LABEL_W, paddingLeft: 9, paddingRight: 6, justifyContent: 'center' },
  /** Under the patches: only a hint. */
  mark: { ...sans(10.5, '400', 1.25), height: TEXT_H, opacity: 0.85, textAlign: 'center' },
  pictures: { flex: 1, flexDirection: 'row', gap: 4, alignItems: 'center', paddingLeft: 2 },
  patch: { height: '100%', paddingTop: 2 },
  stack: { flex: 1, flexDirection: 'row', alignItems: 'flex-end', justifyContent: 'center', gap: 4 },
  /** Over what is picked, so that nothing in it moves. */
  outline: { position: 'absolute', left: 0, right: 0, top: 0, bottom: 0, borderRadius: 12, borderWidth: 2, borderColor: C.ink },
});
