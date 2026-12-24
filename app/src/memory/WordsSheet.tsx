import { useState } from 'react';
import { Text, View } from 'react-native';

import type { Memory } from '../api';
import { serif } from '../theme';
import { Button, ErrorText, Field, Sheet } from '../ui';

/** Title and story in one place. */
export function WordsSheet({ memory, first, onClose, onDone, busy, error }: {
  memory: Pick<Memory, 'title' | 'note'>; first: 'title' | 'story'; onClose: () => void; onDone: (v: { title: string; note: string }) => void; busy: boolean; error: string | null;
}) {
  const [title, setTitle] = useState(memory.title);
  const [note, setNote] = useState(memory.note ?? '');
  return (
    <Sheet onClose={onClose}>
      <View style={{ gap: 14 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}>
          <Text style={[serif(22), { flex: 1 }]} accessibilityRole="header">In your words</Text>
          <Button small title="Done" busy={busy} onPress={() => onDone({ title: title.trim(), note: note.trim() })} />
        </View>
        <Field label="What is it?" value={title} onChangeText={setTitle} maxLength={200} placeholder="A few words" autoFocus={first === 'title'} />
        <Field label="The story" value={note} onChangeText={setNote} maxLength={4000} multiline autoFocus={first === 'story'} placeholder="Who took it, where it was, what happened next" style={{ minHeight: 170 }} />
        {error !== null && <ErrorText>{error}</ErrorText>}
      </View>
    </Sheet>
  );
}
