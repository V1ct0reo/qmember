// Audio recording with expo-audio (AAC in .m4a, ADR 0021). The recording is made in the app's
// cache and then moved by the native module into the shared Recordings folder, so the phone
// keeps a copy that outlives the cache.
//
// Recording runs while this screen is open. Background recording (screen off, the microphone
// foreground service) needs expo-audio's config plugin and is not switched on yet.

import {
  RecordingPresets,
  requestRecordingPermissionsAsync,
  setAudioModeAsync,
  useAudioRecorder,
  useAudioRecorderState,
} from 'expo-audio';
import { useEffect, useRef, useState } from 'react';

import QmemberUpload from '../../modules/qmember-upload';
import { formatDuration } from '../api';
import type { ScreenProps } from '../navigation';
import { toLocalRfc3339 } from '../uploads/uploads';
import { Body, Button, ErrorText, Heading, Muted, Screen } from '../ui';

export function RecordAudioScreen({ navigation }: ScreenProps<'RecordAudio'>) {
  const recorder = useAudioRecorder(RecordingPresets.HIGH_QUALITY);
  const state = useAudioRecorderState(recorder, 500);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const startedAt = useRef<string | null>(null);

  useEffect(() => {
    return () => {
      void setAudioModeAsync({ allowsRecording: false }).catch(() => undefined);
    };
  }, []);

  async function start() {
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
  }

  async function stop() {
    setSaving(true);
    try {
      await recorder.stop();
      const uri = recorder.uri;
      if (!uri) throw new Error('no recording');
      const file = await QmemberUpload.importRecording(uri, startedAt.current);
      navigation.replace('UploadDetails', { file });
    } catch {
      setError('The recording could not be saved.');
    } finally {
      setSaving(false);
    }
  }

  const seconds = Math.floor((state.durationMillis ?? 0) / 1000);

  return (
    <Screen>
      <Heading>Record audio</Heading>
      <Body>{state.isRecording ? `Recording… ${formatDuration(seconds) || '0:00'}` : 'Ready to record.'}</Body>
      {state.isRecording ? (
        <Button title="Stop and keep" onPress={stop} busy={saving} />
      ) : (
        <Button title="Start recording" onPress={start} busy={saving} />
      )}
      {error !== null && <ErrorText>{error}</ErrorText>}
      <Muted>Keep this screen open while recording.</Muted>
    </Screen>
  );
}
