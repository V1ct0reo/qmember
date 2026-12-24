// "Keep something": record a voice, take a photo or film, or choose what is on the phone.
// Opened from an album, everything goes into it.

import { useState } from 'react';
import { PermissionsAndroid, Pressable, StyleSheet, Text, View } from 'react-native';

import QmemberUpload, { type PickedFile, type PickKind } from '../../modules/qmember-upload';
import { Icon } from '../components/Icon';
import type { IconName } from '../components/iconPaths';
import type { ScreenProps } from '../navigation';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL, sans, serif } from '../theme';
import { enqueue, pickProblem } from '../uploads/useAdd';
import { ErrorText, LinkText, Muted, Row, Screen, TopBar } from '../ui';

/** One go; the system's picker has its own limit too. */
const AT_ONCE = 100;

export function CaptureScreen({ navigation, route }: ScreenProps<'Capture'>) {
  const archive = useArchive();
  const albumId = route.params?.albumId;
  const album = albumId ? archive.albumById.get(albumId) : undefined;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function keep(get: () => Promise<PickedFile[]>) {
    if (busy) return;
    setError(null);
    setBusy(true);
    try {
      const files = await get();
      if (files.length > 0) navigation.replace('OnTheWay', { uploadIds: await enqueue(files, albumId), albumId });
    } catch (e) {
      setError(pickProblem(e));
    } finally {
      setBusy(false);
    }
  }
  const camera = (what: 'photo' | 'video') => keep(async () => {
    const granted = await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.CAMERA);
    if (granted !== PermissionsAndroid.RESULTS.GRANTED) throw { code: 'ERR_CAMERA_PERMISSION' };
    const file = await (what === 'video' ? QmemberUpload.recordVideo() : QmemberUpload.takePhoto());
    return file ? [file] : [];
  });
  const pick = (kind: PickKind) => keep(() => QmemberUpload.pickFiles(kind, AT_ONCE));

  const small = (icon: IconName, title: string, onPress: () => void) => (
    <Pressable accessibilityRole="button" onPress={onPress} style={({ pressed }) => [styles.small, pressed && { opacity: 0.7 }]}>
      <Icon name={icon} size={26} /><Text style={[sans(14, '600', 1.25), { textAlign: 'center' }]}>{title}</Text>
    </Pressable>
  );
  const photos = archive.has('images');

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar title={album ? `For “${album.title}”` : ''} onBack={() => navigation.goBack()} />
      <Screen>
        <Text style={serif(30)} accessibilityRole="header">{album ? 'Add to the album' : 'Keep something'}</Text>
        <Pressable accessibilityRole="button" onPress={() => navigation.replace('RecordAudio', { albumId })} style={({ pressed }) => [styles.voice, pressed && { opacity: 0.85 }]}>
          <View style={styles.mic}><Icon name="mic" size={32} color="#fff" /></View>
          <View style={{ flex: 1 }}>
            <Text style={[serif(21), { color: C.onPlum }]}>Record a voice</Text>
            <Text style={[sans(14), { color: 'rgba(255,248,239,0.85)' }]}>Starts at once. Put the phone on the table.</Text>
          </View>
        </Pressable>
        <View style={{ flexDirection: 'row', gap: 10 }}>
          {photos && small('cam', 'Take a photo', () => void camera('photo'))}
          {small('video', 'Film something', () => void camera('video'))}
          {small('phone', photos ? 'Photos and videos from this phone' : 'Videos from this phone', () => void pick(photos ? 'media' : 'video'))}
        </View>
        <View style={styles.rows}>
          <Row icon="mic" title="A sound file" chevron onPress={() => void pick('audio')} last={!archive.has('documents') && !album} />
          {archive.has('documents') && <Row icon="doc" title="A document" sub="PDF, text, Word, Excel, PowerPoint, OpenDocument" chevron last={!album} onPress={() => void pick('document')} />}
          {album && <Row icon="lib" title="Something from the library" sub="What is in the archive already" chevron last onPress={() => navigation.replace('PickMemories', { albumId: album.id })} />}
        </View>
        {error !== null && <ErrorText>{error}</ErrorText>}
        <Muted>What you record or take stays on this phone as well. It is copied home over Wi-Fi, also when the app is closed.</Muted>
        <LinkText title="What is on its way" onPress={() => navigation.navigate('Uploads')} />
      </Screen>
    </View>
  );
}

const styles = StyleSheet.create({
  voice: { flexDirection: 'row', alignItems: 'center', gap: 16, padding: 18, borderRadius: 24, backgroundColor: C.plum },
  mic: { width: 64, height: 64, borderRadius: 22, backgroundColor: C.coral, alignItems: 'center', justifyContent: 'center' },
  small: { flex: 1, minHeight: 104, borderRadius: 18, backgroundColor: NEUTRAL.patch, alignItems: 'center', justifyContent: 'center', gap: 8, padding: 8 },
  rows: { backgroundColor: C.card, borderRadius: 18, borderWidth: 1, borderColor: C.line, paddingHorizontal: 14 },
});
