import { useState } from 'react';
import { Text, View } from 'react-native';

import { useDrafts } from '../ai/useAi';
import type { Draft, Memory } from '../api';
import { isPending } from '../model/ai';
import { useArchive } from '../state/useArchive';
import { C, sans, serif } from '../theme';
import { Button, ErrorText, Field, LinkText, Muted, Sheet } from '../ui';

/** Title and story in one place. */
export function WordsSheet({ memory, first, onClose, onDone, onCompare, busy, error }: {
  memory: Memory; first: 'title' | 'story'; onClose: () => void; busy: boolean; error: string | null;
  /** `draft`: the title came from this proposal, as it was or changed. */
  onDone: (v: { title: string; note: string; draft?: Draft }) => void; onCompare: () => void;
}) {
  const [title, setTitle] = useState(memory.title);
  const [note, setNote] = useState(memory.note ?? '');
  const [draft, setDraft] = useState<Draft | undefined>(undefined);
  return (
    <Sheet onClose={onClose}>
      <View style={{ gap: 14 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}>
          <Text style={[serif(22), { flex: 1 }]} accessibilityRole="header">In your words</Text>
          <Button small title="Done" busy={busy} onPress={() => onDone({ title: title.trim(), note: note.trim(), draft: title.trim() === '' ? undefined : draft })} />
        </View>
        <Field label="What is it?" value={title} onChangeText={setTitle} maxLength={200} placeholder="A few words" autoFocus={first === 'title'} />
        {memory.poster && <Proposal memoryId={memory.id} used={draft?.id} onUse={(d) => { setTitle(d.title ?? ''); setDraft(d); }} onCompare={onCompare} />}
        <Field label="The story" value={note} onChangeText={setNote} maxLength={4000} multiline autoFocus={first === 'story'} placeholder="Who took it, where it was, what happened next" style={{ minHeight: 170 }} />
        {error !== null && <ErrorText>{error}</ErrorText>}
      </View>
    </Sheet>
  );
}

/** A title proposed by the server's model (feature `ai`). It goes into the field, never straight to the memory. */
function Proposal({ memoryId, used, onUse, onCompare }: { memoryId: string; used?: string; onUse: (d: Draft) => void; onCompare: () => void }) {
  const offered = useArchive().has('ai');
  const { drafts, pending, asking, error, ask } = useDrafts(offered ? memoryId : null);
  if (!offered) return null;
  const open = drafts.filter((d) => d.state === 'open' || d.id === used).slice(0, 3);
  const failed = drafts[0]?.state === 'failed' ? drafts[0].error : undefined;
  return (
    <View style={{ gap: 8 }}>
      {open.map((d) => (
        <View key={d.id} style={{ flexDirection: 'row', alignItems: 'center', gap: 10, backgroundColor: C.soft, borderRadius: 14, paddingLeft: 14, paddingRight: 6, paddingVertical: 6 }}>
          <Text style={[sans(15.5), { flex: 1 }]}>{d.title}</Text>
          {d.id === used ? <Muted>Used</Muted> : <Button small kind="line" title="Use" label={`Use “${d.title}”`} onPress={() => onUse(d)} />}
        </View>
      ))}
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 16 }}>
        <Button small kind="secondary" icon="look" title={open.length > 0 ? 'Another proposal' : 'Propose a title'} busy={asking || pending} onPress={() => void ask({ temperature: open.length > 0 ? 0.9 : 0.3 })} />
        <LinkText title="Compare models" onPress={onCompare} />
      </View>
      {pending && <Muted>{drafts.find(isPending)?.state === 'running' ? 'Looking at the picture…' : 'Waiting for its turn…'}</Muted>}
      {(error ?? failed) && <ErrorText>{error ?? failed}</ErrorText>}
    </View>
  );
}
