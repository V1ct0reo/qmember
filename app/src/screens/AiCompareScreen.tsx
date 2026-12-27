// The same question to several models, side by side: searches, titles, faces, and what a
// graphics card is worth (ADR 0027).

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ActivityIndicator, Image, Pressable, ScrollView, StyleSheet, Text, TextInput, useWindowDimensions, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { FaceThumb } from '../ai/FaceThumb';
import { Chips, DraftCard, Hits } from '../ai/parts';
import { useAiStatus, useDrafts } from '../ai/useAi';
import type { AiHits, AiPeople, AiStatus, AiTask } from '../api';
import { displayTitle } from '../api';
import { Icon } from '../components/Icon';
import { Thumb } from '../components/Media';
import { Slider } from '../components/Slider';
import { describeError } from '../errorText';
import { inUse, isPending, libraryText, modelsOf, onlyHere, speedRows, timeText, whole } from '../model/ai';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Button, Caption, ErrorText, LinkText, Muted, Segments, Toggle, TopBar } from '../ui';

type Part = 'search' | 'titles' | 'faces' | 'speed';
type Nav = ScreenProps<'AiCompare'>['navigation'];

export function AiCompareScreen({ navigation, route }: ScreenProps<'AiCompare'>) {
  const insets = useSafeAreaInsets();
  const { status, error } = useAiStatus();
  const [part, setPart] = useState<Part>(route.params?.memoryId ? 'titles' : 'search');
  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title="Compare models" onBack={() => navigation.goBack()} />
      <View style={{ paddingHorizontal: 12, paddingBottom: 8 }}>
        <Segments wide label="What to compare" value={part} onChange={setPart} options={[{ value: 'search', label: 'Search' }, { value: 'titles', label: 'Titles' }, { value: 'faces', label: 'Faces' }, { value: 'speed', label: 'Speed' }]} />
      </View>
      <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={{ padding: 16, paddingTop: 8, gap: 14, paddingBottom: 28 + insets.bottom }}>
        {status === null ? (error === null ? <ActivityIndicator color={C.plum} /> : <ErrorText>{error}</ErrorText>) : (
          <>
            {!status.reachable && <ErrorText>The processing service is off right now.</ErrorText>}
            {part === 'search' && <SearchPart status={status} navigation={navigation} />}
            {part === 'titles' && <TitlesPart status={status} navigation={navigation} start={route.params?.memoryId} />}
            {part === 'faces' && <FacesPart status={status} navigation={navigation} />}
            {part === 'speed' && <SpeedPart status={status} />}
          </>
        )}
      </ScrollView>
    </View>
  );
}

function SwitchedOff({ what, navigation }: { what: string; navigation: Nav }) {
  return <><Muted>{what} is switched off.</Muted><Button kind="secondary" title="What the server recognises" onPress={() => navigation.navigate('Ai')} /></>;
}

const nameOf = (status: AiStatus, id: string) => status.models.find((m) => m.id === id)?.name ?? id;

/** Says how to compare more, when there is only one model to look at. */
function OneModel({ status, task, navigation }: { status: AiStatus; task: AiTask; navigation: Nav }) {
  if (inUse(status, task).length > 1) return null;
  return <LinkText title={status.may_change ? 'Only one model so far. Choose more to compare' : 'Only one model so far; the owner can add more'} onPress={() => navigation.navigate('Ai')} />;
}

/* ---------- search ---------- */

const TOP = 9;

function SearchPart({ status, navigation }: { status: AiStatus; navigation: Nav }) {
  const { client } = useAppState();
  const { width } = useWindowDimensions();
  const [text, setText] = useState('');
  const [asked, setAsked] = useState('');
  const [answers, setAnswers] = useState<AiHits[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const models = inUse(status, 'embed').filter((m) => m.installed);
  const ids = models.map((m) => m.id).join();
  const run = useRef(0);

  const search = useCallback(async (words: string) => {
    const q = words.trim();
    if (client === null || q === '' || ids === '') return;
    const mine = ++run.current;
    setBusy(true);
    setError(null);
    try {
      const got = await Promise.all(ids.split(',').map((model) => client.aiSearch({ q }, { model, limit: 60 })));
      if (run.current !== mine) return;
      setAnswers(got);
      setAsked(q);
    } catch (e) {
      if (run.current === mine) setError(describeError(e));
    } finally {
      if (run.current === mine) setBusy(false);
    }
  }, [client, ids]);

  if (!status.settings.embed.on) return <SwitchedOff what="Search by meaning" navigation={navigation} />;
  const side = Math.min(200, Math.max(150, (width - 32 - 12) / Math.max(1, Math.min(2, answers.length))));
  return (
    <>
      <View style={styles.field}>
        <Icon name="search" size={20} />
        <TextInput value={text} onChangeText={setText} onSubmitEditing={() => void search(text)} returnKeyType="search" placeholder="Describe a picture, in any language" placeholderTextColor={C.ink2} accessibilityLabel="What to search for" style={styles.input} />
        {busy && <ActivityIndicator color={C.plum} />}
      </View>
      <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 8 }}>
        {['children playing outside', 'Essen auf dem Tisch', 'somebody laughing', 'Tiere'].map((q) => (
          <Pressable key={q} accessibilityRole="button" onPress={() => { setText(q); void search(q); }} style={styles.example}><Text style={sans(14, '600')}>{q}</Text></Pressable>
        ))}
      </View>
      <OneModel status={status} task="embed" navigation={navigation} />
      {error !== null && <ErrorText>{error}</ErrorText>}
      {answers.length > 0 && (
        <>
          <Muted>The best {TOP} for “{asked}”.{answers.length > 1 ? ' An outline marks what only that model put there.' : ''}</Muted>
          <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 12 }}>
            {answers.map((a, i) => (
              <View key={a.model} style={{ width: side, gap: 6 }}>
                <Text style={sans(15, '700')} numberOfLines={1}>{nameOf(status, a.model)}</Text>
                <Text style={[sans(12.5), { color: C.ink2 }]}>answered in {timeText(a.encode_ms + a.search_ms)}</Text>
                <Hits hits={a} columns={3} width={side} top={TOP} marked={onlyHere(answers, i, TOP)} onOpen={(m) => navigation.navigate('Memory', { memoryId: m.id })} />
              </View>
            ))}
          </ScrollView>
        </>
      )}
    </>
  );
}

/* ---------- titles ---------- */

function TitlesPart({ status, navigation, start }: { status: AiStatus; navigation: Nav; start?: string }) {
  const archive = useArchive();
  const { width } = useWindowDimensions();
  const pictures = useMemo(() => archive.library.filter((m) => m.poster), [archive.library]);
  const [memoryId, setMemoryId] = useState<string | null>(start ?? pictures[0]?.id ?? null);
  const memory = memoryId === null ? undefined : archive.byId.get(memoryId);
  const { drafts, pending, asking, error, ask, decide } = useDrafts(memoryId);
  const all = modelsOf(status, 'describe');
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set(all.filter((m) => m.installed && (m.id === status.settings.describe.model || m.needs_gb <= 10)).map((m) => m.id)));
  const [language, setLanguage] = useState<string>(status.settings.language);
  const [longest, setLongest] = useState<'512' | '1024' | '1600'>('1024');
  const [facts, setFacts] = useState(true);
  const [noCard, setNoCard] = useState(false);
  const [blind, setBlind] = useState(false);
  if (!status.settings.describe.on) return <SwitchedOff what="Drafting titles" navigation={navigation} />;
  if (memory?.poster == null) return <Muted>There is no picture yet to draft a title for.</Muted>;
  const tally = all.filter((m) => m.drafts > 0);
  // While guessing, an order that says nothing about the model.
  const shown = blind ? [...drafts].sort((a, b) => (a.id.slice(-6) < b.id.slice(-6) ? -1 : 1)) : drafts;
  return (
    <>
      <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 8 }}>
        {pictures.slice(0, 60).map((m) => (
          <Pressable key={m.id} accessibilityRole="radio" accessibilityState={{ selected: m.id === memory.id }} accessibilityLabel={displayTitle(m)} onPress={() => setMemoryId(m.id)}>
            <Thumb memory={m} uri={archive.url(m, 'thumb')} size={64} radius={13} />
            {m.id === memory.id && <View pointerEvents="none" style={[StyleSheet.absoluteFill, { borderRadius: 13, borderWidth: 3, borderColor: C.plum }]} />}
          </Pressable>
        ))}
      </ScrollView>
      <Pressable accessibilityRole="button" accessibilityLabel="Open this memory" onPress={() => navigation.navigate('Memory', { memoryId: memory.id })}
        style={{ alignSelf: 'center' }}>
        {/* Whole, never cropped: a title is about all of it. */}
        <Image source={{ uri: archive.url(memory, 'poster') ?? undefined }} resizeMode="contain" style={{ ...whole(memory.poster, width - 32, 300), borderRadius: 14, backgroundColor: NEUTRAL.patch }} />
      </Pressable>
      <Text style={serif(20)}>{memory.title || 'No title yet'}</Text>
      <Chips label="Models" on={chosen} onToggle={(id) => setChosen((s) => { const n = new Set(s); if (!n.delete(id)) n.add(id); return n; })}
        options={all.filter((m) => m.installed).map((m) => ({ value: m.id, label: m.name }))} />
      {all.some((m) => !m.installed) && <Muted>Not downloaded on the server: {all.filter((m) => !m.installed).map((m) => m.name).join(', ')}</Muted>}
      <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10 }}>
        <Segments label="Language" value={language} onChange={setLanguage} options={[{ value: 'en', label: 'English' }, { value: 'de', label: 'German' }]} />
        <Segments label="Size of the picture it sees" value={longest} onChange={setLongest} options={[{ value: '512', label: '512' }, { value: '1024', label: '1024' }, { value: '1600', label: '1600 px' }]} />
      </View>
      <View>
        <Toggle title="Tell it what is known" sub="Date, people, place and albums" value={facts} onChange={setFacts} />
        <Toggle title="Without the graphics card" sub="As on a server that has none: the same words, but slower" value={noCard} onChange={setNoCard} />
        <Toggle title="Hide who wrote what" sub="Until you have decided" value={blind} onChange={setBlind} />
      </View>
      <Button title={chosen.size > 1 ? `Draft ${chosen.size} titles` : 'Draft a title'} busy={asking} disabled={chosen.size === 0 || pending}
        onPress={() => void ask({ models: all.filter((m) => chosen.has(m.id)).map((m) => m.id), language, longest: Number(longest), facts, ...(noCard ? { device: 'cpu' as const } : {}) })} />
      {error !== null && <ErrorText>{error}</ErrorText>}
      {shown.map((d) => (
        <DraftCard key={d.id} draft={d} model={all.find((m) => m.id === d.model)} hideModel={blind && (isPending(d) || d.state === 'open')}
          onUse={() => void decide(d, { state: 'accepted' })} onDismiss={() => void decide(d, { state: 'dismissed' })} />
      ))}
      {tally.length > 0 && !blind && (
        <View style={{ gap: 4 }}>
          <Caption>Taken so far, over all memories</Caption>
          {tally.map((m) => <Text key={m.id} style={sans(14.5)}>{m.name}: {m.picked} of {m.drafts}</Text>)}
        </View>
      )}
    </>
  );
}

/* ---------- faces ---------- */

function FacesPart({ status, navigation }: { status: AiStatus; navigation: Nav }) {
  const { client } = useAppState();
  const models = inUse(status, 'faces').filter((m) => m.installed);
  const ids = models.map((m) => m.id).join();
  const [answers, setAnswers] = useState<Record<string, AiPeople>>({});
  const [distance, setDistance] = useState<Record<string, number>>({});
  const [minFaces, setMinFaces] = useState<'2' | '3' | '5'>('3');
  const [shown, setShown] = useState<string>(models[0]?.id ?? '');
  const [error, setError] = useState<string | null>(null);
  const on = status.settings.faces.on;

  useEffect(() => {
    if (client === null || !on || ids === '') return;
    let gone = false;
    const t = setTimeout(() => {
      Promise.all(ids.split(',').map((model) => client.aiPeople({ model, minFaces: Number(minFaces), maxDistance: distance[model] }))).then(
        (all) => { if (!gone) { setAnswers(Object.fromEntries(all.map((a) => [a.model, a]))); setError(null); } },
        (e: unknown) => { if (!gone) setError(describeError(e)); },
      );
    }, 250);
    return () => { gone = true; clearTimeout(t); };
  }, [client, on, ids, minFaces, distance]);

  if (!on) return <SwitchedOff what="Recognising faces" navigation={navigation} />;
  const a = answers[shown];
  const line = (label: string, get: (p: AiPeople) => number, note: string) => (
    <View style={styles.line}>
      <View style={{ flex: 1 }}><Text style={sans(14.5, '600')}>{label}</Text><Text style={[sans(12.5), { color: C.ink2 }]}>{note}</Text></View>
      {models.map((m) => <Text key={m.id} style={[sans(17, '700'), styles.number]}>{answers[m.id] ? get(answers[m.id]) : '…'}</Text>)}
    </View>
  );
  return (
    <>
      <OneModel status={status} task="faces" navigation={navigation} />
      {error !== null && <ErrorText>{error}</ErrorText>}
      <View>
        <View style={styles.line}><View style={{ flex: 1 }} />{models.map((m) => <Text key={m.id} style={[sans(13, '700'), styles.number]}>{m.name}</Text>)}</View>
        {line('Faces', (p) => p.faces, 'found in your pictures')}
        {line('People', (p) => p.groups.length, 'groups of one person')}
        {line('Unsure', (p) => p.unsure, 'like nobody else')}
        {line('Mistakes', (p) => p.conflicts, 'twice in one picture, so surely wrong')}
      </View>
      {models.length > 1 && <Segments wide label="Model" value={shown} onChange={setShown} options={models.map((m) => ({ value: m.id, label: m.name }))} />}
      <View style={{ gap: 2 }}>
        <Caption>How alike two faces of one person must look</Caption>
        <Slider label="How alike" text={a ? a.max_distance.toFixed(2) : ''} value={1 - ((distance[shown] ?? a?.max_distance ?? 0.5) - 0.2) / 0.7}
          onChange={(v) => setDistance((d) => ({ ...d, [shown]: Math.round((0.2 + (1 - v) * 0.7) * 100) / 100 }))} />
        <View style={{ flexDirection: 'row' }}><Muted>Generous: fewer, larger groups</Muted><View style={{ flex: 1 }} /><Muted>Strict</Muted></View>
        <Text style={[sans(13), { color: C.ink2 }]}>Distance up to {(distance[shown] ?? a?.max_distance ?? 0.5).toFixed(2)}{distance[shown] === undefined ? ', the model’s own' : ''}</Text>
        {distance[shown] !== undefined && <LinkText title="Back to the model’s own" onPress={() => setDistance((d) => { const { [shown]: _, ...rest } = d; return rest; })} />}
      </View>
      <View style={{ gap: 6 }}>
        <Caption>Faces needed for a group</Caption>
        <Segments label="Faces needed for a group" value={minFaces} onChange={setMinFaces} options={[{ value: '2', label: '2' }, { value: '3', label: '3' }, { value: '5', label: '5' }]} />
      </View>
      {a?.groups.slice(0, 30).map((g) => (
        <View key={g.faces[0].id} style={{ gap: 6 }}>
          <Text style={sans(15, '700')}>{g.person?.name ?? 'Not named'}</Text>
          <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 6 }}>
            {g.faces.slice(0, 40).map((f) => (
              <Pressable key={f.id} accessibilityRole="button" accessibilityLabel="Open the memory" onPress={() => navigation.navigate('Memory', { memoryId: f.memory_id })}><FaceThumb face={f} size={58} /></Pressable>
            ))}
          </ScrollView>
        </View>
      ))}
      <Button kind="secondary" icon="people" title="Name people" onPress={() => navigation.navigate('People')} />
    </>
  );
}

/* ---------- speed ---------- */

const LIBRARY = 50_000;
const QUALITY: Record<AiTask, { title: string; note: string }> = {
  embed: { title: 'Search by meaning', note: 'Found: how often the right one of 1,000 photos came first when somebody described it.' },
  faces: { title: 'Faces', note: 'Found: how many of a person’s photos ended up in their group.' },
  describe: { title: 'Drafted titles', note: 'Nobody can measure a good title. Compare them under “Titles”.' },
};

function SpeedPart({ status }: { status: AiStatus }) {
  const [language, setLanguage] = useState<'en' | 'de'>(status.settings.language === 'de' ? 'de' : 'en');
  const measured = status.models.some((m) => m.measured !== undefined);
  return (
    <>
      <Muted>{measured && status.measured_on ? `Measured once on ${status.measured_on}. “Here” is what your own pictures take.` : 'What your own pictures take.'}</Muted>
      {(['embed', 'faces', 'describe'] as const).map((task) => (
        <View key={task} style={{ gap: 8 }}>
          <Text style={serif(20)} accessibilityRole="header">{QUALITY[task].title}</Text>
          <Muted>{QUALITY[task].note}</Muted>
          {task === 'embed' && <Segments label="Searching in" value={language} onChange={setLanguage} options={[{ value: 'en', label: 'In English' }, { value: 'de', label: 'In German' }]} />}
          {speedRows(modelsOf(status, task), language).map((r) => (
            <View key={r.model.id} style={styles.speed}>
              <View style={{ flexDirection: 'row', alignItems: 'baseline', gap: 8 }}>
                <Text style={[sans(16, '700'), { flex: 1 }]}>{r.model.name}</Text>
                <Text style={[sans(13.5, '600'), { color: C.ink2 }]}>from {r.card} GB</Text>
              </View>
              {r.quality !== null && <Bar value={r.quality} text={`${Math.round(r.quality * 100)}% found`} color={C.ok} />}
              <View style={{ flexDirection: 'row', flexWrap: 'wrap', columnGap: 18, rowGap: 2 }}>
                {r.gpu !== null && <Fact label={r.split ? 'Card and processor' : 'With the card'} value={timeText(r.gpu)} />}
                {r.cpu !== null && <Fact label="Without" value={timeText(r.cpu)} />}
                {r.model.median_ms > 0 && <Fact label="Here" value={timeText(r.model.median_ms)} />}
                {r.gain !== null && <Fact label="The card is" value={`${r.gain < 10 ? r.gain.toFixed(1) : Math.round(r.gain)}× faster`} />}
              </View>
              {task !== 'describe' && r.gpu !== null && r.cpu !== null && <Text style={[sans(13), { color: C.ink2 }]}>50,000 photos: {libraryText(r.gpu, LIBRARY)} with the card, {libraryText(r.cpu, LIBRARY)} without</Text>}
            </View>
          ))}
        </View>
      ))}
    </>
  );
}

const Fact = ({ label, value }: { label: string; value: string }) => (
  <Text style={sans(14)}><Text style={{ color: C.ink2 }}>{label} </Text><Text style={sans(14, '700')}>{value}</Text></Text>
);

const Bar = ({ value, text, color }: { value: number; text: string; color: string }) => (
  <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}>
    <View style={{ flex: 1, height: 8, borderRadius: 4, backgroundColor: C.soft }}><View style={{ height: 8, borderRadius: 4, width: `${Math.max(0, Math.min(1, value)) * 100}%`, backgroundColor: color }} /></View>
    <Text style={[sans(13, '600'), { width: 84, textAlign: 'right' }]}>{text}</Text>
  </View>
);

const styles = StyleSheet.create({
  field: { minHeight: 50, borderRadius: 14, borderWidth: 1.5, borderColor: C.ink, backgroundColor: C.card, flexDirection: 'row', alignItems: 'center', gap: 8, paddingHorizontal: 12 },
  input: { flex: 1, minWidth: 0, fontFamily: 'Figtree', fontWeight: '600', fontSize: 16, color: C.ink, paddingVertical: 0 },
  example: { minHeight: 44, borderRadius: 14, paddingHorizontal: 12, justifyContent: 'center', backgroundColor: NEUTRAL.patch },
  line: { flexDirection: 'row', alignItems: 'center', gap: 8, minHeight: 44, borderBottomWidth: 1, borderBottomColor: C.line, paddingVertical: 5 },
  number: { width: 76, textAlign: 'right' },
  speed: { backgroundColor: C.card, borderRadius: 16, borderWidth: 1, borderColor: C.line, padding: 14, gap: 6 },
});
