// Recording a voice with expo-audio (AAC in .m4a, ADR 0021). It starts at once. The recording
// is made in the app's cache and then moved by the native module into the shared Recordings
// folder, so the phone keeps a copy that outlives the cache.
//
// Recording runs while this screen is open. Background recording (screen off, the microphone
// foreground service) needs expo-audio's config plugin and is not switched on yet.

import { RecordingPresets, requestRecordingPermissionsAsync, setAudioModeAsync, useAudioRecorder, useAudioRecorderState } from 'expo-audio';
import { useCallback, useEffect, useRef, useState } from 'react';
import { Alert, BackHandler, Pressable, StyleSheet, Text, View } from 'react-native';

import QmemberUpload from '../../modules/qmember-upload';
import { formatDuration } from '../api';
import type { ScreenProps } from '../navigation';
import { C, NEUTRAL, sans, serif } from '../theme';
import { toLocalRfc3339 } from '../uploads/uploads';
import { enqueue } from '../uploads/useAdd';
import { Button, ErrorText, Muted, TopBar } from '../ui';

const BARS = 27;

export function RecordAudioScreen({ navigation, route }: ScreenProps<'RecordAudio'>) {
  const recorder = useAudioRecorder({ ...RecordingPresets.HIGH_QUALITY, isMeteringEnabled: true });
  const state = useAudioRecorderState(recorder, 120);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const startedAt = useRef<string | null>(null);
  const levels = useRef<number[]>(Array<number>(BARS).fill(0.08));

  if (state.isRecording) {
    // -50 dB (quiet) to 0 dB.
    levels.current = [...levels.current.slice(1), Math.max(0.08, Math.min(1, 1 + (state.metering ?? -50) / 50))];
  }

  const start = useCallback(async () => {
    setError(null);
    try {
      const permission = await requestRecordingPermissionsAsync();
      if (!permission.granted) {
        setError('Qmember needs the microphone permission to record. You can allow it in the phone settings.');
        return;
      }
      await setAudioModeAsync({ allowsRecording: true, playsInSilentMode: true });
      await recorder.prepareToRecordAsync();
      startedAt.current = toLocalRfc3339(new Date());
      recorder.record();
    } catch {
      setError('The recording could not be started.');
    }
  }, [recorder]);

  const begun = useRef(false);
  useEffect(() => {
    if (!begun.current) {
      begun.current = true;
      void start();
    }
    return () => { void setAudioModeAsync({ allowsRecording: false }).catch(() => undefined); };
  }, [start]);

  // Leaving would throw the recording away: ask first.
  const recording = state.isRecording;
  const leave = useCallback(() => {
    if (!recording) return navigation.goBack();
    Alert.alert('Throw this recording away?', undefined, [{ text: 'Go on recording', style: 'cancel' }, { text: 'Throw away', style: 'destructive', onPress: () => navigation.goBack() }]);
  }, [navigation, recording]);
  useEffect(() => {
    const sub = BackHandler.addEventListener('hardwareBackPress', () => { leave(); return true; });
    return () => sub.remove();
  }, [leave]);

  async function stop() {
    setSaving(true);
    try {
      await recorder.stop();
      const uri = recorder.uri;
      if (!uri) throw new Error('no recording');
      const file = await QmemberUpload.importRecording(uri, startedAt.current);
      const albumId = route.params?.albumId;
      navigation.replace('OnTheWay', { uploadIds: await enqueue([file], albumId), albumId });
    } catch {
      setError('The recording could not be saved.');
      setSaving(false);
    }
  }

  return (
    <View style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <TopBar onBack={leave} />
      <View style={styles.middle}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
          <View style={[styles.dot, !recording && { backgroundColor: C.ink3 }]} />
          <Text style={[sans(16, '700'), { color: recording ? C.alert : C.ink2 }]} accessibilityLiveRegion="polite">{recording ? 'Recording' : saving ? 'Keeping it' : 'Not recording'}</Text>
        </View>
        <Text style={serif(64, 1.1)}>{formatDuration((state.durationMillis ?? 0) / 1000) || '0:00'}</Text>
        <View style={styles.bars} accessible={false}>
          {levels.current.map((l, i) => <View key={i} style={{ width: 5, borderRadius: 3, height: `${l * 100}%`, backgroundColor: C.ink2 }} />)}
        </View>
        {error !== null ? <><ErrorText>{error}</ErrorText><Button title="Try again" kind="secondary" onPress={() => void start()} /></> : <Muted center>Keep this screen open while recording.</Muted>}
      </View>
      {(recording || saving) && (
        <View style={{ alignItems: 'center', gap: 10, paddingBottom: 48 }}>
          <Pressable accessibilityRole="button" accessibilityLabel="Stop and keep" disabled={saving} onPress={() => void stop()} style={({ pressed }) => [styles.stop, (pressed || saving) && { opacity: 0.7 }]}><View style={styles.square} /></Pressable>
          <Text style={sans(15, '700')}>Stop and keep</Text>
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  middle: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: 18, paddingHorizontal: 28 },
  dot: { width: 12, height: 12, borderRadius: 4, backgroundColor: C.coral },
  bars: { flexDirection: 'row', alignItems: 'center', gap: 4, height: 90 },
  stop: { width: 92, height: 92, borderRadius: 32, backgroundColor: C.coral, alignItems: 'center', justifyContent: 'center', borderWidth: 6, borderColor: 'rgba(217,96,74,0.25)' },
  square: { width: 28, height: 28, borderRadius: 8, backgroundColor: '#fff' },
});
