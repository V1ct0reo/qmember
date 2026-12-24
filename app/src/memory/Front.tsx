// The front of a memory's card: the picture, the film, the voice or the page (api.md §3.7).
// Everything plays from the viewer address, without the device token.

import { useAudioPlayer, useAudioPlayerStatus } from 'expo-audio';
import { useVideoPlayer, VideoView } from 'expo-video';
import { useState } from 'react';
import { Image, Linking, Pressable, StyleSheet, Text, View } from 'react-native';

import { formatDuration, playbackKind, type Memory } from '../api';
import { Icon } from '../components/Icon';
import { Wave } from '../components/Media';
import { MAT, type Size } from '../model/card';
import { decadeOf } from '../model/time';
import { useArchive } from '../state/useArchive';
import { C, personColour, sans, serif, tintOf } from '../theme';
import { Button } from '../ui';

function Video({ url, poster, duration }: { url: string; poster: string | null; duration: string }) {
  const [started, setStarted] = useState(false);
  const player = useVideoPlayer(started ? { uri: url } : null, (p) => p.play());
  if (started) return <VideoView player={player} style={StyleSheet.absoluteFill} nativeControls contentFit="contain" />;
  return (
    <Pressable accessibilityRole="button" accessibilityLabel="Play the video" onPress={() => setStarted(true)} style={[StyleSheet.absoluteFill, styles.center, { backgroundColor: '#2a1d24' }]}>
      {poster && <Image source={{ uri: poster }} style={StyleSheet.absoluteFill} resizeMode="cover" />}
      <View style={styles.play}><Icon name="play" size={34} color={C.onPlum} /></View>
      {duration !== '' && <View style={styles.time}><Text style={[sans(13, '600', 1.2), { color: '#fff8ef' }]}>{duration}</Text></View>}
    </Pressable>
  );
}

function Voice({ memory, url }: { memory: Memory; url: string }) {
  const t = tintOf(decadeOf(memory));
  const player = useAudioPlayer({ uri: url });
  const status = useAudioPlayerStatus(player);
  const total = status.duration > 0 ? status.duration : (memory.duration_seconds ?? 0);
  const part = total > 0 ? Math.min(1, status.currentTime / total) : 0;
  const [width, setWidth] = useState(0);
  const skip = (s: number) => void player.seekTo(Math.max(0, Math.min(total, status.currentTime + s)));
  const toggle = () => {
    if (status.playing) return player.pause();
    // At the end it starts again.
    if (total > 0 && status.currentTime >= total - 0.3) void player.seekTo(0);
    player.play();
  };
  return (
    <View style={[StyleSheet.absoluteFill, { backgroundColor: t.patch, padding: 16, justifyContent: 'space-between' }]}>
      <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 8 }}>
        {(memory.people ?? []).slice(0, 3).map((name) => (
          <View key={name} style={styles.voice}>
            <View style={[styles.initial, { backgroundColor: personColour(name) }]}><Text style={[sans(12, '700', 1.2), { color: '#fff8ef' }]}>{name.split(' ').pop()![0]?.toUpperCase()}</Text></View>
            <Text style={sans(14, '600')} numberOfLines={1}>{name}</Text>
          </View>
        ))}
      </View>
      <View>
        <Pressable accessibilityRole="adjustable" accessibilityLabel="Position" accessibilityValue={{ min: 0, max: Math.round(total), now: Math.round(status.currentTime) }}
          accessibilityActions={[{ name: 'increment' }, { name: 'decrement' }]} onAccessibilityAction={(e) => skip(e.nativeEvent.actionName === 'increment' ? 15 : -15)}
          onLayout={(e) => setWidth(e.nativeEvent.layout.width)} onPress={(e) => { if (width > 0) void player.seekTo((e.nativeEvent.locationX / width) * total); }}>
          <View pointerEvents="none">
            <Wave id={memory.id} bars={44} color={t.mid} style={{ height: 66 }} />
            <View style={{ position: 'absolute', left: 0, top: 0, bottom: 0, width: `${part * 100}%`, overflow: 'hidden' }}><Wave id={memory.id} bars={44} color={t.deep} style={{ height: 66, width }} /></View>
          </View>
        </Pressable>
        <View style={{ flexDirection: 'row', justifyContent: 'space-between', marginTop: 4 }}>
          <Text style={[sans(13, '600'), { color: t.deep }]}>{formatDuration(status.currentTime) || '0:00'}</Text>
          <Text style={[sans(13, '600'), { color: t.deep }]}>{formatDuration(total)}</Text>
        </View>
      </View>
      <View style={[styles.center, { flexDirection: 'row', gap: 22 }]}>
        <Pressable accessibilityRole="button" accessibilityLabel="Back 15 seconds" onPress={() => skip(-15)} style={styles.skip}><Icon name="back15" size={26} color={t.deep} /></Pressable>
        <Pressable accessibilityRole="button" accessibilityLabel={status.playing ? 'Pause' : 'Play'} onPress={toggle} style={styles.play}><Icon name={status.playing ? 'pause' : 'play'} size={34} color={C.onPlum} /></Pressable>
        <Pressable accessibilityRole="button" accessibilityLabel="Forward 15 seconds" onPress={() => skip(15)} style={styles.skip}><Icon name="fwd15" size={26} color={t.deep} /></Pressable>
      </View>
    </View>
  );
}

function File({ memory, open }: { memory: Memory; open: string | null }) {
  const t = tintOf(decadeOf(memory));
  const [failed, setFailed] = useState(false);
  const inline = playbackKind(memory) !== 'download';
  const type = memory.content_type === 'application/pdf' ? 'PDF' : memory.content_type.startsWith('text/') ? 'Text' : memory.kind === 'image' ? 'Photo' : 'Document';
  return (
    <View style={[StyleSheet.absoluteFill, { backgroundColor: '#fffdf8', padding: 20, gap: 14 }]}>
      <Text style={serif(20)} numberOfLines={3}>{memory.title || memory.original_filename || type}</Text>
      <View style={{ flex: 1, gap: 14, overflow: 'hidden' }}>
        {Array.from({ length: 14 }, (_, i) => <View key={i} style={{ height: 1.5, width: `${[96, 88, 93, 80, 95, 60][i % 6]}%`, backgroundColor: t.mid }} />)}
      </View>
      {open && <Button small title={inline ? 'Open it' : 'Download it'} icon={inline ? 'doc' : 'save'} onPress={() => { setFailed(false); Linking.openURL(open).catch(() => setFailed(true)); }} />}
      {failed && <Text style={[sans(13), { color: C.alert }]}>No app on this phone can open it.</Text>}
    </View>
  );
}

export function Front({ memory, size }: { memory: Memory; size: Size }) {
  const archive = useArchive();
  const media = archive.url(memory, 'media');
  const kind = playbackKind(memory);
  const poster = archive.url(memory, 'poster');
  const [broken, setBroken] = useState(false);
  const mat = kind === 'video' || kind === 'image' || (memory.poster !== null && memory.poster !== undefined);
  let inside;
  if (kind === 'audio' && media) inside = <Voice memory={memory} url={media} />;
  else if (kind === 'video' && media) inside = <Video url={media} poster={poster} duration={formatDuration(memory.duration_seconds)} />;
  else if ((kind === 'image' || poster) && !broken && (poster ?? media)) {
    inside = <Image source={{ uri: (poster ?? media)! }} accessibilityLabel={memory.title || 'Photo'} style={StyleSheet.absoluteFill} resizeMode="contain" onError={() => setBroken(true)} />;
  } else inside = <File memory={memory} open={kind === 'download' || broken ? archive.url(memory, 'original') : media} />;
  return (
    <View style={[styles.card, { width: size.width, height: size.height, padding: mat ? MAT : 0 }]}>
      <View style={{ flex: 1, borderRadius: mat ? 7 : 12, overflow: 'hidden' }}>{inside}</View>
    </View>
  );
}

const styles = StyleSheet.create({
  card: { backgroundColor: C.card, borderRadius: 12, borderWidth: StyleSheet.hairlineWidth, borderColor: C.line, elevation: 6, overflow: 'hidden' },
  center: { alignItems: 'center', justifyContent: 'center' },
  play: { width: 68, height: 68, borderRadius: 24, backgroundColor: C.plum, alignItems: 'center', justifyContent: 'center' },
  skip: { width: 52, height: 52, borderRadius: 18, alignItems: 'center', justifyContent: 'center' },
  time: { position: 'absolute', left: 10, bottom: 10, backgroundColor: 'rgba(40,26,33,0.72)', borderRadius: 8, paddingHorizontal: 8, paddingVertical: 3 },
  voice: { flexDirection: 'row', alignItems: 'center', gap: 7, backgroundColor: 'rgba(255,251,246,0.7)', borderRadius: 12, paddingLeft: 5, paddingRight: 11, height: 34, maxWidth: '100%' },
  initial: { width: 24, height: 24, borderRadius: 9, alignItems: 'center', justifyContent: 'center' },
});
