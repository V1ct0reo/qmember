// "When was it?" (ADR 0025): how sure, then a dial to flick, or a line to type. A vague answer
// is a whole answer.

import { useEffect, useMemo, useRef, useState, type ComponentRef } from 'react';
import { FlatList, Pressable, StyleSheet, Text, TextInput, useWindowDimensions, View, type NativeScrollEvent, type NativeSyntheticEvent } from 'react-native';

import {
  daysIn, decadeOfYear, draftLabel, isScanDate, MONTHS, OLDEST_YEAR, parseDate, seasonOf, SEASONS, sortOf, draftOf, type DateDraft, type Level,
} from '../model/time';
import type { Memory } from '../api';
import { C, sans, serif, tintOf } from '../theme';
import { Button, ErrorText, Sheet } from '../ui';

const LEVELS: { level: Level; name: string }[] = [
  { level: 'unknown', name: 'No idea' }, { level: 'decade', name: 'Decade' }, { level: 'around', name: 'Around' }, { level: 'year', name: 'Year' },
  { level: 'season', name: 'Season' }, { level: 'month', name: 'Month' }, { level: 'day', name: 'Day' },
];
/** Width of a step, and steps per year. */
const DIAL: Record<Exclude<Level, 'unknown' | 'decade'>, { unit: number; per: number }> = {
  around: { unit: 64, per: 1 }, year: { unit: 64, per: 1 }, season: { unit: 80, per: 4 }, month: { unit: 64, per: 12 }, day: { unit: 64, per: 12 },
};

interface Step { key: string; big: string; small: string; decade: number }

/** A strip with a fixed window in the middle. Remounted for another scale (`id`). */
function Strip({ steps, unit, index, onIndex, label }: { steps: Step[]; unit: number; index: number; onIndex: (i: number) => void; label: string }) {
  const { width } = useWindowDimensions();
  const list = useRef<ComponentRef<typeof FlatList<Step>>>(null);
  const shown = useRef(index);
  const pad = (width - unit) / 2;
  useEffect(() => {
    // Moved from outside: typed, or another month has fewer days.
    if (shown.current !== index) {
      shown.current = index;
      list.current?.scrollToOffset({ offset: index * unit, animated: false });
    }
  }, [index, unit]);
  const onScroll = (e: NativeSyntheticEvent<NativeScrollEvent>) => {
    const i = Math.max(0, Math.min(steps.length - 1, Math.round(e.nativeEvent.contentOffset.x / unit)));
    if (i !== shown.current) {
      shown.current = i;
      onIndex(i);
    }
  };
  return (
    <View style={{ height: 58 }} accessible accessibilityRole="adjustable" accessibilityLabel={label} accessibilityValue={{ text: `${steps[index]?.big} ${steps[index]?.small}` }}
      accessibilityActions={[{ name: 'increment' }, { name: 'decrement' }]} onAccessibilityAction={(e) => onIndex(Math.max(0, Math.min(steps.length - 1, index + (e.nativeEvent.actionName === 'increment' ? 1 : -1))))}>
      <FlatList ref={list} horizontal data={steps} keyExtractor={(s) => s.key} showsHorizontalScrollIndicator={false} snapToInterval={unit} decelerationRate="fast"
        contentContainerStyle={{ paddingHorizontal: pad }} getItemLayout={(_, i) => ({ length: unit, offset: pad + unit * i, index: i })}
        contentOffset={{ x: index * unit, y: 0 }} initialNumToRender={13} windowSize={5} onScroll={onScroll} scrollEventThrottle={16} keyboardShouldPersistTaps="handled"
        extraData={index}
        renderItem={({ item, index: i }) => {
          const t = tintOf(item.decade);
          return (
            <Pressable onPress={() => list.current?.scrollToOffset({ offset: i * unit, animated: true })} style={[styles.step, { width: unit, backgroundColor: t.patch }]}>
              {item.small !== '' && <Text style={[sans(11.5, '600', 1.2), { color: t.deep }]}>{item.small}</Text>}
              <Text style={[sans(16, i === index ? '700' : '600', 1.2), { color: t.deep }]} numberOfLines={1}>{item.big}</Text>
            </Pressable>
          );
        }} />
      <View pointerEvents="none" style={[styles.window, { left: pad - 2, width: unit + 4 }]} />
    </View>
  );
}

export function DateSheet({ memory, onClose, onUse, busy, error }: { memory: Memory; onClose: () => void; onUse: (d: DateDraft) => void; busy: boolean; error: string | null }) {
  const thisYear = new Date().getFullYear();
  const [draft, setDraft] = useState<DateDraft>(() => {
    // Nothing known, or a scan's file date: start in the middle of living memory.
    if (sortOf(memory) === null) return { level: isScanDate(memory) ? 'year' : 'unknown', year: 1980, month: 5, day: 15, season: 1 };
    return draftOf(memory);
  });
  const [typed, setTyped] = useState('');
  const change = (d: Partial<DateDraft>) => setDraft((old) => {
    const next = { ...old, ...d };
    next.day = Math.min(next.day, daysIn(next.year, next.month));
    return next;
  });
  const read = parseDate(typed);
  const { level } = draft;
  const t = tintOf(level === 'unknown' ? 'x' : decadeOfYear(draft.year));

  const { steps, unit } = useMemo(() => {
    if (level === 'unknown') return { steps: [], unit: 64 };
    if (level === 'decade') {
      const list: Step[] = [];
      for (let y = OLDEST_YEAR; y <= thisYear; y += 10) list.push({ key: String(y), big: `${y}s`, small: '', decade: y });
      return { steps: list, unit: 96 };
    }
    const { unit: u, per } = DIAL[level];
    const list: Step[] = [];
    for (let y = OLDEST_YEAR; y <= thisYear; y++) {
      for (let i = 0; i < per; i++) {
        list.push({ key: `${y}-${i}`, decade: decadeOfYear(y), big: per === 1 ? String(y) : per === 4 ? SEASONS[i] : MONTHS[i].slice(0, 3), small: per === 1 ? '' : String(y) });
      }
    }
    return { steps: list, unit: u };
  }, [level, thisYear]);
  const index = level === 'unknown' ? 0 : level === 'decade' ? (decadeOfYear(draft.year) - OLDEST_YEAR) / 10
    : (draft.year - OLDEST_YEAR) * DIAL[level].per + (DIAL[level].per === 4 ? draft.season : DIAL[level].per === 12 ? draft.month : 0);
  const turn = (i: number) => {
    if (level === 'decade') return change({ year: OLDEST_YEAR + i * 10 + 5 });
    if (level === 'unknown') return;
    const { per } = DIAL[level];
    const year = OLDEST_YEAR + Math.floor(i / per);
    if (per === 1) change({ year });
    else if (per === 4) change({ year, season: i % 4, month: [3, 6, 9, 11][i % 4] });
    else change({ year, month: i % 12, season: seasonOf(i % 12) });
  };
  const days = useMemo<Step[]>(() => Array.from({ length: daysIn(draft.year, draft.month) }, (_, i) => ({ key: String(i), big: String(i + 1), small: '', decade: decadeOfYear(draft.year) })), [draft.year, draft.month]);

  const seg = useRef(1);
  const at = (x: number) => {
    const next = LEVELS[Math.max(0, Math.min(LEVELS.length - 1, Math.floor((x / seg.current) * LEVELS.length)))].level;
    if (next !== draft.level) change({ level: next });
  };
  return (
    <Sheet onClose={onClose} scroll={false}>
      <View style={{ gap: 12 }}>
        <View style={{ alignItems: 'center', paddingHorizontal: 18 }}>
          <Text style={[serif(30, 1.15), { color: t.deep, textAlign: 'center' }]} accessibilityLiveRegion="polite">{draftLabel(draft)}</Text>
          <Text style={[sans(14), { color: C.ink2, textAlign: 'center' }]}>
            {level === 'unknown' ? 'It stays with the undated ones until somebody knows more.' : level === 'day' ? `A ${new Date(draft.year, draft.month, draft.day).toLocaleDateString('en-GB', { weekday: 'long' })}.` : 'It will read like this everywhere.'}
          </Text>
        </View>
        <View style={styles.sure} accessibilityRole="radiogroup" accessibilityLabel="How sure are you?" onLayout={(e) => { seg.current = e.nativeEvent.layout.width; }}
          onStartShouldSetResponderCapture={() => true} onResponderGrant={(e) => at(e.nativeEvent.locationX)} onResponderMove={(e) => at(e.nativeEvent.locationX)}>
          {LEVELS.map((l) => (
            <View key={l.level} pointerEvents="none" accessible accessibilityRole="radio" accessibilityState={{ selected: l.level === level }} style={[styles.sureItem, l.level === level && styles.sureOn]}>
              <Text style={[sans(12.5, l.level === level ? '700' : '600', 1.2), { color: l.level === level ? C.ink : C.ink2 }]} numberOfLines={1} maxFontSizeMultiplier={1.1}>{l.name}</Text>
            </View>
          ))}
        </View>
        {level !== 'unknown' && <Strip key={level} steps={steps} unit={unit} index={index} onIndex={turn} label={LEVELS.find((l) => l.level === level)!.name} />}
        {level === 'day' && <Strip key="days" steps={days} unit={52} index={draft.day - 1} onIndex={(i) => change({ day: i + 1 })} label="Day" />}
        <View style={{ paddingHorizontal: 18, gap: 12 }}>
          <View style={[styles.type, typed.trim() !== '' && read === null && { borderColor: C.alert }]}>
            <Text style={[sans(14), { color: C.ink2 }]}>or type it</Text>
            <TextInput value={typed} accessibilityLabel="Type a date" onChangeText={(v) => { setTyped(v); const p = parseDate(v); if (p) change({ ...p, ...(p.month !== undefined ? { season: seasonOf(p.month) } : {}) }); }}
              placeholder="14.6.86 · summer 87 · 70s" placeholderTextColor={C.ink2} autoCorrect={false} style={styles.typeInput} />
          </View>
          {error !== null && <ErrorText>{error}</ErrorText>}
          <Button title={level === 'unknown' ? 'Leave it open' : `Use “${draftLabel(draft)}”`} busy={busy} onPress={() => onUse(draft)} />
        </View>
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  sure: { flexDirection: 'row', marginHorizontal: 12, padding: 3, borderRadius: 14, backgroundColor: C.soft },
  sureItem: { flex: 1, height: 44, borderRadius: 11, alignItems: 'center', justifyContent: 'center' },
  sureOn: { backgroundColor: C.card, elevation: 1 },
  step: { height: 58, alignItems: 'center', justifyContent: 'center', borderLeftWidth: StyleSheet.hairlineWidth, borderLeftColor: 'rgba(62,41,51,0.2)' },
  window: { position: 'absolute', top: 0, bottom: 0, borderWidth: 2, borderColor: C.ink, borderRadius: 12 },
  type: { flexDirection: 'row', alignItems: 'center', gap: 10, height: 50, borderRadius: 14, borderWidth: 1.5, borderColor: C.line, paddingHorizontal: 14 },
  typeInput: { flex: 1, fontFamily: 'Figtree', fontWeight: '600', fontSize: 16, color: C.ink, paddingVertical: 0 },
});
