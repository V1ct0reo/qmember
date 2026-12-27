// Small pieces the processing screens share.

import { Pressable, StyleSheet, Text, View } from 'react-native';

import type { AiHits, AiModel, Draft, Memory } from '../api';
import { displayTitle } from '../api';
import { Icon } from '../components/Icon';
import { Thumb } from '../components/Media';
import { draftCost, isPending } from '../model/ai';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Button, Muted } from '../ui';

/** Choices of which several can be on. */
export function Chips<T extends string>({ options, on, onToggle, label }: { options: { value: T; label: string; off?: boolean }[]; on: ReadonlySet<T>; onToggle: (v: T) => void; label: string }) {
  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 8 }} accessibilityLabel={label}>
      {options.map((o) => {
        const chosen = on.has(o.value);
        return (
          <Pressable key={o.value} disabled={o.off} accessibilityRole="checkbox" accessibilityState={{ checked: chosen, disabled: !!o.off }} accessibilityLabel={o.label} onPress={() => onToggle(o.value)}
            style={[styles.chip, chosen && { backgroundColor: C.plum, borderColor: C.plum }, o.off && { opacity: 0.4 }]}>
            {chosen && <Icon name="check" size={16} color={C.onPlum} />}
            <Text style={[sans(14, '600'), { color: chosen ? C.onPlum : C.ink }]}>{o.label}</Text>
          </Pressable>
        );
      })}
    </View>
  );
}

/** Answers of a search, the best first, in rows of `columns`. */
export function Hits({ hits, columns, width, top, marked, onOpen }: {
  hits: AiHits; columns: number; width: number; top: number; marked?: ReadonlySet<string>; onOpen: (m: Memory) => void;
}) {
  const archive = useArchive();
  const gap = 6;
  const size = Math.floor((width - gap * (columns - 1)) / columns);
  const found = hits.results.flatMap((r) => archive.byId.get(r.memory_id) ?? []).slice(0, top);
  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap, width }}>
      {found.map((m, i) => (
        <Pressable key={m.id} accessibilityRole="button" accessibilityLabel={`${i + 1}: ${displayTitle(m)}${marked?.has(m.id) ? ', only this model found it' : ''}`} onPress={() => onOpen(m)}>
          <Thumb memory={m} uri={archive.url(m, 'thumb')} size={size} radius={11} />
          {marked?.has(m.id) && <View pointerEvents="none" style={[StyleSheet.absoluteFill, { borderRadius: 11, borderWidth: 3, borderColor: C.plum }]} />}
        </Pressable>
      ))}
    </View>
  );
}

/** One drafted title: what it says, what it saw, what it cost. */
export function DraftCard({ draft, model, hideModel, onUse, onDismiss }: {
  draft: Draft; model: AiModel | undefined; hideModel?: boolean; onUse: () => void; onDismiss: () => void;
}) {
  const name = hideModel ? 'One of the models' : (model?.name ?? draft.model);
  const verdict = draft.state === 'accepted' || draft.state === 'changed' ? 'You took this one' : draft.state === 'dismissed' ? 'Not this one' : null;
  if (isPending(draft)) {
    return (
      <View style={styles.card}>
        <Text style={[sans(13, '700'), { color: C.ink2 }]}>{name}</Text>
        <Muted>{draft.state === 'running' ? 'Looking at the picture…' : 'Waiting for its turn…'}</Muted>
      </View>
    );
  }
  return (
    <View style={[styles.card, draft.state === 'dismissed' && { opacity: 0.55 }]}>
      <View style={{ flexDirection: 'row', gap: 8 }}>
        <Text style={[sans(13, '700'), { color: C.ink2, flex: 1 }]}>{name}</Text>
        {!hideModel && <Text style={[sans(13), { color: C.ink2 }]}>{draft.language === 'de' ? 'German' : 'English'} · {draft.longest} px{draft.facts_used ? '' : ' · told nothing'}</Text>}
      </View>
      {draft.state === 'failed' ? <Text style={[sans(14.5), { color: C.alert }]}>{draft.error ?? 'It didn’t work.'}</Text> : (
        <>
          <Text style={serif(20)} selectable>{draft.title}</Text>
          {!!draft.description && <Muted>{draft.description}</Muted>}
          {(draft.tags ?? []).length > 0 && <Text style={[sans(13), { color: C.ink2 }]}>{draft.tags!.map((t) => `#${t}`).join('  ')}</Text>}
          {!hideModel && <Text style={[sans(12.5), { color: C.ink2 }]}>{draftCost(draft)}</Text>}
          {verdict !== null ? <Text style={[sans(13.5, '700'), { color: draft.state === 'dismissed' ? C.ink2 : C.ok }]}>{verdict}</Text> : (
            <View style={{ flexDirection: 'row', gap: 8, marginTop: 4 }}>
              <Button small title="Use this title" onPress={onUse} />
              <Button small kind="secondary" title="Not this one" onPress={onDismiss} />
            </View>
          )}
        </>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  chip: { minHeight: 44, borderRadius: 14, borderWidth: 1.5, borderColor: C.line, backgroundColor: C.card, paddingHorizontal: 13, flexDirection: 'row', alignItems: 'center', gap: 6 },
  card: { backgroundColor: C.card, borderRadius: 16, borderWidth: 1, borderColor: C.line, padding: 14, gap: 5, shadowColor: NEUTRAL.deep },
});
