// Add a memory: record a video or an audio clip, or pick an existing file. Every path ends in
// UploadDetails, which hands the file to the native upload module (ADR 0021). Recordings land
// in the phone's shared Movies or Recordings folder first, so the phone keeps its own copy.

import { useState } from 'react';
import { PermissionsAndroid } from 'react-native';

import QmemberUpload, { isUploadModuleAvailable, type PickKind, type PickedFile } from '../../modules/qmember-upload';
import type { ScreenProps } from '../navigation';
import { Body, Button, ErrorText, Heading, Muted, Screen } from '../ui';

function messageOf(error: unknown): string {
  const code = typeof error === 'object' && error !== null ? (error as { code?: unknown }).code : undefined;
  switch (code) {
    case 'ERR_NO_CAMERA':
      return 'This phone has no camera app that can record video.';
    case 'ERR_CAMERA_PERMISSION':
      return 'Qmember needs the camera permission to record. You can allow it in the phone settings.';
    case 'ERR_UPLOAD_MODULE_UNAVAILABLE':
      return 'Recording and uploading need the Qmember app build, not Expo Go.';
    default:
      return 'That did not work. Please try again.';
  }
}

export function RecordScreen({ navigation }: ScreenProps<'Record'>) {
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  function next(file: PickedFile | null) {
    if (file !== null) navigation.navigate('UploadDetails', { file });
  }

  async function recordVideo() {
    setError(null);
    setBusy('video');
    try {
      const granted = await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.CAMERA);
      if (granted !== PermissionsAndroid.RESULTS.GRANTED) {
        setError('Qmember needs the camera permission to record video. You can allow it in the phone settings.');
        return;
      }
      next(await QmemberUpload.recordVideo());
    } catch (e) {
      setError(messageOf(e));
    } finally {
      setBusy(null);
    }
  }

  async function pick(kind: PickKind) {
    setError(null);
    setBusy(`pick-${kind}`);
    try {
      next(await QmemberUpload.pickFile(kind));
    } catch (e) {
      setError(messageOf(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <Screen>
      <Heading>Add a memory</Heading>
      {!isUploadModuleAvailable && <ErrorText>Recording and uploading need the Qmember app build, not Expo Go.</ErrorText>}
      <Button title="Record a video" onPress={recordVideo} busy={busy === 'video'} disabled={busy !== null} />
      <Button title="Record audio" onPress={() => navigation.navigate('RecordAudio')} disabled={busy !== null} />
      <Body>Or upload something that is already on this phone:</Body>
      <Button title="Choose a video" kind="secondary" onPress={() => pick('video')} busy={busy === 'pick-video'} disabled={busy !== null} />
      <Button title="Choose an audio file" kind="secondary" onPress={() => pick('audio')} disabled={busy !== null} />
      {error !== null && <ErrorText>{error}</ErrorText>}
      <Muted>
        Recordings are kept on this phone (in Movies/Qmember or Recordings/Qmember) as well as uploaded. Uploads wait for
        Wi-Fi unless you choose mobile data for one item, and they continue in the background.
      </Muted>
      <Button title="Uploads" kind="secondary" onPress={() => navigation.navigate('Uploads')} />
    </Screen>
  );
}
