// People: faces that look alike, together, for somebody to name (ADR 0027). A name goes to the
// server's files and onto the backs of the memories, where the search by words finds it.

import { useIsFocused } from '@react-navigation/native';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Alert, Pressable, ScrollView, Text, useWindowDimensions, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { FaceThumb } from '../ai/FaceThumb';
import type { AiGroup, AiPeople } from '../api';
import { ApiError } from '../api';
import { describeError } from '../errorText';
import { suggest } from '../model/find';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { Button, ErrorText, Field, LinkText, Muted, Row, Sheet, TopBar, useToast } from '../ui';

export function PeopleScreen({ navigation }: ScreenProps<'People'>) {
  const { client, applyMemory } = useAppState();
  const insets = useSafeAreaInsets();
  const { width } = useWindowDimensions();
  const focused = useIsFocused();
  const toast = useToast();
  const [people, setPeople] = useState<AiPeople | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [off, setOff] = useState(false);
  const [open, setOpen] = useState<AiGroup | null>(null);

  const load = useCallback(async () => {
    if (client === null) return;
    try {
      setPeople(await client.aiPeople());
      setOff(false);
      setError(null);
    } catch (e) {
      if (e instanceof ApiError && e.code === 'task_off') setOff(true);
      else setError(describeError(e));
    }
  }, [client]);
  useEffect(() => { if (focused) void load(); }, [focused, load]);

  const named = people?.groups.filter((g) => g.person !== null) ?? [];
  const unnamed = people?.groups.filter((g) => g.person === null) ?? [];
  const columns = Math.max(3, Math.floor((width - 32) / 112));
  const size = Math.floor((width - 32 - 12 * (columns - 1)) / columns);
  const grid = (groups: AiGroup[]) => (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 12 }}>
      {groups.map((g) => (
        <Pressable key={g.person?.id ?? g.faces[0].id} accessibilityRole="button" accessibilityLabel={g.person ? g.person.name : 'Somebody without a name yet'} onPress={() => setOpen(g)} style={{ width: size, gap: 4 }}>
          <FaceThumb face={g.faces[0]} size={size} />
          <Text style={[sans(14, '600'), { textAlign: 'center' }, g.person === null && { color: C.ink2 }]} numberOfLines={1}>{g.person?.name ?? 'Who is it?'}</Text>
        </Pressable>
      ))}
    </View>
  );

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title="People" onBack={() => navigation.goBack()} />
      <ScrollView contentContainerStyle={{ padding: 16, gap: 16, paddingBottom: 24 + insets.bottom }}>
        {error !== null && <ErrorText>{error}</ErrorText>}
        {off && <><Muted>Recognising faces is switched off.</Muted><Button title="What the server recognises" kind="secondary" onPress={() => navigation.navigate('Ai')} /></>}
        {people !== null && people.groups.length === 0 && !off && (
          <Muted>{people.faces === 0 ? 'No faces found yet. Everybody decides for what they added themselves, under “What the server recognises”.' : 'Nobody is in enough pictures yet to be recognised.'}</Muted>
        )}
        {named.length > 0 && grid(named)}
        {unnamed.length > 0 && <><Text style={serif(20)} accessibilityRole="header">{named.length > 0 ? 'Not named yet' : 'Who are they?'}</Text>{grid(unnamed)}</>}
        {people !== null && people.unsure > 0 && <Muted>Some faces look like nobody else, so they are in no group.</Muted>}
      </ScrollView>
      {open !== null && (
        <GroupSheet group={open} width={width} onClose={() => setOpen(null)}
          onOpenMemory={(id) => { setOpen(null); navigation.navigate('Memory', { memoryId: id }); }}
          onNamed={async (name, faces) => {
            const memories = await client!.namePerson(name, faces);
            memories.forEach(applyMemory);
            setOpen(null);
            toast(`${name} is on the back of ${memories.length === 1 ? 'this memory' : 'these memories'} now`);
            await load();
          }}
          onUnnamed={async (id) => {
            await client!.unnamePerson(id);
            setOpen(null);
            await load();
          }} />
      )}
    </View>
  );
}

function GroupSheet({ group, width, onClose, onNamed, onUnnamed, onOpenMemory }: {
  group: AiGroup; width: number; onClose: () => void; onNamed: (name: string, faces: string[]) => Promise<void>; onUnnamed: (id: string) => Promise<void>; onOpenMemory: (id: string) => void;
}) {
  const archive = useArchive();
  const [name, setName] = useState(group.person?.name ?? '');
  const [without, setWithout] = useState<ReadonlySet<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const typed = name.trim();
  const ideas = useMemo(() => (typed === '' || typed === group.person?.name ? [] : suggest(typed, archive.known.filter((k) => k.type === 'person'), new Set()).filter((k) => k.name !== typed).slice(0, 3)), [typed, archive.known, group.person]);
  const size = Math.floor((width - 36 - 8 * 4) / 5);
  const run = async (job: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await job();
    } catch (e) {
      setError(describeError(e));
      setBusy(false);
    }
  };
  const chosen = group.faces.filter((f) => !without.has(f.id));
  return (
    <Sheet onClose={onClose}>
      <View style={{ gap: 12 }}>
        <Text style={serif(23)} accessibilityRole="header">{group.person?.name ?? 'Who is it?'}</Text>
        <Muted>Tap a face that is somebody else. Hold one to see the whole memory.</Muted>
        <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 8 }}>
          {group.faces.map((f) => {
            const out = without.has(f.id);
            return (
              <Pressable key={f.id} accessibilityRole="checkbox" accessibilityState={{ checked: !out }} accessibilityLabel={out ? 'Somebody else' : 'The same person'}
                onPress={() => setWithout((s) => { const n = new Set(s); if (!n.delete(f.id)) n.add(f.id); return n; })} onLongPress={() => onOpenMemory(f.memory_id)}>
                <FaceThumb face={f} size={size} faded={out} />
              </Pressable>
            );
          })}
        </View>
        <Field label="Name" value={name} onChangeText={setName} maxLength={100} placeholder="For example Elsa" autoCorrect={false} />
        {ideas.map((k) => <Row key={k.name} icon="people" title={k.name} onPress={() => setName(k.name)} />)}
        {error !== null && <ErrorText>{error}</ErrorText>}
        <Button title={typed === '' ? 'Write a name' : `This is ${typed}`} disabled={typed === '' || chosen.length === 0} busy={busy} onPress={() => void run(() => onNamed(typed, chosen.map((f) => f.id)))} />
        {group.person !== null && (
          <LinkText center title="Take the name back" onPress={() => Alert.alert(`Take “${group.person!.name}” back?`, 'The name is also removed from the backs of these memories.', [
            { text: 'Cancel', style: 'cancel' },
            { text: 'Take back', style: 'destructive', onPress: () => void run(() => onUnnamed(group.person!.id)) },
          ])} />
        )}
      </View>
    </Sheet>
  );
}
