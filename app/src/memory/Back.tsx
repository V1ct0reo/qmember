// The back of a memory's card: what is known, handwritten, exactly as large as the front
// (ADR 0025). Each line opens its editor. What nobody has written yet is asked in pencil.

import { useEffect, useState, type ReactNode } from 'react';
import { Image, Pressable, StyleSheet, Text, View, type LayoutChangeEvent, type TextStyle } from 'react-native';

import { formatRecordedDate, type Memory } from '../api';
import { Wave } from '../components/Media';
import { MIN_WRITING, penOf, peopleLine, shapeOf, slant, START_WRITING, type Pen, type Size } from '../model/card';
import { dayText, decadeOf, isScanDate, sortOf } from '../model/time';
import { useArchive } from '../state/useArchive';
import { C, F, sans } from '../theme';

export type Line = 'title' | 'date' | 'people' | 'story';

const PENS: Record<Pen, string> = { pencil: '#514b4d', blue: '#2a4183', dark: '#33304d' };
const ASK = '#6b6167';
const LINE = 1.24;
/** What was found to fit, so turning a card again doesn't measure again. */
const fitted = new Map<string, { size: number; storyLines: number | null }>();

export function Back({ memory, size, onLine, canWrite }: { memory: Memory; size: Size; onLine: (line: Line) => void; canWrite: boolean }) {
  const archive = useArchive();
  const shape = shapeOf(size);
  const undated = sortOf(memory) === null;
  const scan = isScanDate(memory);
  const people = peopleLine(memory);
  const story = memory.note ?? '';
  const nothing = memory.title === '' && story === '' && people === '' && undated;
  const writer = archive.personName(memory.note_by ?? memory.uploaded_by);
  const colour = PENS[penOf(memory)];

  const key = JSON.stringify([memory.id, size, memory.title, story, people, memory.recorded_at, memory.date_label, writer]);
  const [fit, setFit] = useState(() => fitted.get(key) ?? null);
  const [trial, setTrial] = useState({ key, size: START_WRITING[shape] });
  const [box, setBox] = useState<number | null>(null);
  useEffect(() => {
    setFit(fitted.get(key) ?? null);
    setTrial({ key, size: START_WRITING[shape] });
  }, [key, shape]);

  const writing = fit?.size ?? trial.size;
  const settled = fit !== null;
  // Tried from large to small in an invisible pass until everything fits.
  const onContent = (e: LayoutChangeEvent) => {
    const height = e.nativeEvent.layout.height;
    // A shortened story that is still a line too long gives up one more.
    if (fit !== null && fit.storyLines !== null && box !== null && height > box + 0.5 && fit.storyLines > 1) {
      return keep({ ...fit, storyLines: fit.storyLines - 1 });
    }
    if (settled || box === null || trial.key !== key) return;
    if (height <= box + 0.5) return keep({ size: trial.size, storyLines: null });
    if (trial.size > MIN_WRITING) return setTrial({ key, size: Math.max(MIN_WRITING, trial.size - (height > box * 1.4 ? 3 : 1)) });
    // Still too much: the story shows its beginning and "read on".
    const over = height - box;
    const line = MIN_WRITING * LINE;
    const total = Math.max(1, Math.round(storyHeight / line));
    keep({ size: MIN_WRITING, storyLines: Math.max(1, total - Math.ceil(over / line) - 1) });
  };
  const [storyHeight, setStoryHeight] = useState(0);
  const keep = (v: { size: number; storyLines: number | null }) => {
    if (fitted.size > 200) fitted.clear();
    fitted.set(key, v);
    setFit(v);
  };

  const hand = (n: number, scale = 1): TextStyle => ({
    fontFamily: F.hand, fontSize: writing * scale, lineHeight: writing * scale * LINE, color: colour, transform: [{ rotate: `${slant(memory.id, n, shape).rotate}deg` }],
  });
  const line = (n: number, id: Line, label: string, text: string, ask: string, extra?: { scale?: number; underline?: boolean; lines?: number; more?: boolean; style?: object }): ReactNode => (
    <Pressable key={id} disabled={!canWrite} accessibilityRole="button" accessibilityLabel={`${label}: ${text || 'nothing written yet'}. ${canWrite ? 'Change' : ''}`} onPress={() => onLine(id)}
      style={({ pressed }) => [{ minHeight: 44, justifyContent: 'center', paddingLeft: slant(memory.id, n, shape).indent, flexShrink: 1 }, extra?.style, pressed && { opacity: 0.6 }]}
      onLayout={id === 'story' ? (e) => setStoryHeight(e.nativeEvent.layout.height) : undefined}>
      <Text style={[hand(n, extra?.scale), text === '' && { color: ASK, textDecorationLine: 'underline', textDecorationStyle: 'dashed' }]} numberOfLines={extra?.lines} ellipsizeMode="tail">{text || ask}</Text>
      {extra?.underline && text !== '' && <View style={{ height: 1.6, borderRadius: 2, backgroundColor: colour, opacity: 0.55, marginTop: -2, alignSelf: 'stretch', transform: [{ rotate: '-0.6deg' }] }} />}
      {extra?.more && <Text style={[hand(n), { textDecorationLine: 'underline' }]}>read on</Text>}
    </Pressable>
  );

  const title = line(1, 'title', 'What it is', memory.title, 'What is it?', { scale: 1.2 });
  const date = line(2, 'date', 'When', undated ? '' : formatRecordedDate(memory), 'When was it?', { underline: true, style: { alignSelf: 'flex-start' } });
  const who = line(3, 'people', 'Who and what is in it', people, memory.kind === 'audio' ? 'Whose voice is it?' : 'Who is it?');
  const signed = story === '' ? '' : `${story} —\u00a0${writer}`;
  const told = line(4, 'story', 'The story', signed, nothing ? 'What do you remember?' : 'What was going on?', { lines: fit?.storyLines ?? undefined, more: fit?.storyLines != null });

  let content: ReactNode;
  if (nothing) {
    content = <>
      <Text style={[hand(0), { marginBottom: 6 }]}>Nobody has written on this one yet.</Text>
      {line(1, 'title', 'What it is', '', 'What is it?')}
      <View style={{ flexDirection: 'row', flexWrap: 'wrap', columnGap: 18 }}>{date}{who}</View>
      {told}
    </>;
  } else if (shape === 'pano') {
    content = <View style={{ flexDirection: 'row', gap: 14 }}><View style={{ flex: 1 }}>{title}{told}</View><View style={{ width: 118 }}>{date}{who}</View></View>;
  } else if (shape === 'land') {
    content = <>{title}<View style={{ flexDirection: 'row', gap: 16 }}>{date}<View style={{ flex: 1 }}>{who}</View></View>{told}</>;
  } else {
    content = <View style={{ gap: shape === 'tall' ? 6 : 0 }}>{title}{date}{who}{told}</View>;
  }

  const picture = memory.poster ? archive.url(memory, 'thumb') : null;
  const old = decadeOf(memory) === 'x' || (decadeOf(memory) as number) < 1990;
  return (
    <View style={[styles.card, { width: size.width, height: size.height, backgroundColor: old ? '#f9f5ec' : '#fbfaf6' }]}>
      {/* The picture shines through a little, the wrong way round. */}
      <View pointerEvents="none" style={[StyleSheet.absoluteFill, { opacity: 0.08, margin: 6, transform: [{ scaleX: -1 }], borderRadius: 7, overflow: 'hidden' }]}>
        {picture ? <Image source={{ uri: picture }} style={StyleSheet.absoluteFill} resizeMode="cover" /> : memory.kind === 'audio' ? <Wave id={memory.id} bars={44} color={C.ink} style={{ flex: 1, marginVertical: '20%' }} /> : null}
      </View>
      <View style={{ flex: 1, paddingHorizontal: 14, paddingTop: 8 }}>
        <View style={{ flex: 1, overflow: 'hidden' }} onLayout={(e) => setBox(e.nativeEvent.layout.height)}>
          {/* The content may be taller than the card while it is measured, so it is laid out freely. */}
          <View style={[{ position: 'absolute', left: 0, right: 0, top: 0 }, !settled && { opacity: 0 }]} onLayout={onContent} key={`${key}${writing}${box === null}${fit?.storyLines ?? ''}`}>{content}</View>
        </View>
        <Text style={[sans(11.5, '400', 1.3), styles.small]} numberOfLines={1}>
          {scan ? `Scanned ${dayText(memory.ingested_at)}, that is not when it happened` : [memory.original_filename, `from ${archive.personName(memory.uploaded_by)}, ${dayText(memory.ingested_at)}`].filter(Boolean).join(' · ')}
        </Text>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  card: { borderRadius: 12, borderWidth: StyleSheet.hairlineWidth, borderColor: C.line, elevation: 6, overflow: 'hidden' },
  small: { color: C.ink2, height: 24, paddingTop: 3 },
});
