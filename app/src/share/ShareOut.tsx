// "Share": the originals go to another app through Android's own share menu (ADR 0026 §8).

import { useEffect, useState, type ReactNode } from 'react';
import { Text, View } from 'react-native';

import QmemberUpload, { onShareProgress } from '../../modules/qmember-upload';
import type { Memory } from '../api';
import { useArchive } from '../state/useArchive';
import { C, serif } from '../theme';
import { formatBytes } from '../uploads/uploads';
import { Button, ErrorText, Muted, Row, Sheet } from '../ui';
import { countText, isReencoded, shareItem, shareProblem } from './words';

export function useShareOut(): { share: (memories: Memory[]) => void; sheet: ReactNode } {
  const [memories, setMemories] = useState<Memory[] | null>(null);
  return {
    share: (list) => { if (list.length > 0) setMemories(list); },
    sheet: memories && <ShareOutSheet memories={memories} onClose={() => setMemories(null)} />,
  };
}

function ShareOutSheet({ memories, onClose }: { memories: Memory[]; onClose: () => void }) {
  const archive = useArchive();
  const [bytes, setBytes] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  const total = memories.reduce((n, m) => n + m.size_bytes, 0);
  const pictures = memories.some(isReencoded);
  const one = memories.length === 1;
  const busy = bytes !== null;

  useEffect(() => {
    const subscription = onShareProgress((e) => setBytes((b) => (b === null ? b : e.bytes)));
    return () => subscription.remove();
  }, []);

  async function send(asFile: boolean) {
    const items = memories.flatMap((m) => {
      const url = archive.url(m, 'original');
      return url === null ? [] : [shareItem(m, url)];
    });
    setError(null);
    if (items.length < memories.length) {
      setError('The server is not reachable right now, and the originals are there.');
      return;
    }
    setBytes(0);
    try {
      await QmemberUpload.shareFiles({ items, asFile });
      onClose();
    } catch (e) {
      setBytes(null);
      setError(shareProblem(e));
    }
  }
  const close = () => {
    if (busy) void QmemberUpload.cancelShare().catch(() => undefined); // then shareFiles() ends, which closes the sheet
    else onClose();
  };

  return (
    <Sheet onClose={close}>
      <Text style={[serif(23), { marginBottom: 6 }]} accessibilityRole="header">{one ? 'Share it' : `Share ${countText(memories.map((m) => m.content_type))}`}</Text>
      {error !== null && <ErrorText>{error}</ErrorText>}
      {busy ? (
        <View style={{ gap: 12, marginTop: 8 }}>
          <Muted>{`Getting ${one ? 'the original' : 'the originals'}: ${formatBytes(bytes)} of ${formatBytes(total)}`}</Muted>
          <View style={{ height: 8, borderRadius: 4, backgroundColor: C.soft, overflow: 'hidden' }}>
            <View style={{ height: 8, width: `${total > 0 ? Math.min(100, Math.round((bytes / total) * 100)) : 0}%`, backgroundColor: C.plum }} />
          </View>
          <Button kind="secondary" title="Stop" onPress={close} />
        </View>
      ) : pictures ? (
        <>
          <Row icon="photo" title={one ? (memories[0].kind === 'video' ? 'As a video' : 'As a photo') : 'As photos and videos'} sub="To look at in a chat. WhatsApp and others make it smaller and take out the date and place." onPress={() => void send(false)} />
          <Row icon="doc" title={one ? 'As a file' : 'As files'} sub="The unchanged original, with its date and place inside." last onPress={() => void send(true)} />
          <Muted>{formatBytes(total)}</Muted>
        </>
      ) : (
        <View style={{ gap: 12, marginTop: 8 }}>
          <Muted>{`The unchanged ${one ? 'original' : 'originals'}, ${formatBytes(total)}.`}</Muted>
          <Button icon="share" title="Choose an app" onPress={() => void send(false)} />
        </View>
      )}
    </Sheet>
  );
}
