// Add a memory: record a video or an audio clip, take a photo, or pick an existing file
// (video, audio, photo, document). Every path ends in UploadDetails, which hands the file to
// the native upload module (ADR 0021). Recordings and photos land in the phone's shared
// Movies, Recordings or Pictures folder first, so the phone keeps its own copy. Photos and
// documents are offered only when the server lists them in its features (ADR 0024).

import { useState } from 'react';
import { PermissionsAndroid } from 'react-native';

import QmemberUpload, { isUploadModuleAvailable, type PickKind, type PickedFile } from '../../modules/qmember-upload';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { Body, Button, ErrorText, Heading, Muted, Screen } from '../ui';

function messageOf(error: unknown): string {
  const code = typeof error === 'object' && error !== null ? (error as { code?: unknown }).code : undefined;
  switch (code) {
    case 'ERR_NO_CAMERA':
      return 'This phone has no camera app that can do that.';
    case 'ERR_CAMERA_PERMISSION':
      return 'Qmember needs the camera permission to record. You can allow it in the phone settings.';
    case 'ERR_UPLOAD_MODULE_UNAVAILABLE':
      return 'Recording and uploading need the Qmember app build, not Expo Go.';
    default:
      return 'That did not work. Please try again.';
  }
}

export function RecordScreen({ navigation }: ScreenProps<'Record'>) {
  const app = useAppState();
  const features = app.health?.features ?? [];
  const photos = features.includes('images');
  const documents = features.includes('documents');
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  function next(file: PickedFile | null) {
    if (file !== null) navigation.navigate('UploadDetails', { file });
  }

  async function capture(what: 'video' | 'photo') {
    setError(null);
    setBusy(what);
    try {
      const granted = await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.CAMERA);
      if (granted !== PermissionsAndroid.RESULTS.GRANTED) {
        setError('Qmember needs the camera permission for this. You can allow it in the phone settings.');
        return;
      }
      next(await (what === 'video' ? QmemberUpload.recordVideo() : QmemberUpload.takePhoto()));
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
      <Button title="Record a video" onPress={() => capture('video')} busy={busy === 'video'} disabled={busy !== null} />
      <Button title="Record audio" onPress={() => navigation.navigate('RecordAudio')} disabled={busy !== null} />
      {photos && (
        <Button title="Take a photo" onPress={() => capture('photo')} busy={busy === 'photo'} disabled={busy !== null} />
      )}
      <Body>Or upload something that is already on this phone:</Body>
      <Button title="Choose a video" kind="secondary" onPress={() => pick('video')} busy={busy === 'pick-video'} disabled={busy !== null} />
      <Button title="Choose an audio file" kind="secondary" onPress={() => pick('audio')} busy={busy === 'pick-audio'} disabled={busy !== null} />
      {photos && (
        <Button title="Choose a photo" kind="secondary" onPress={() => pick('image')} busy={busy === 'pick-image'} disabled={busy !== null} />
      )}
      {documents && (
        <Button
          title="Choose a document"
          kind="secondary"
          onPress={() => pick('document')}
          busy={busy === 'pick-document'}
          disabled={busy !== null}
        />
      )}
      {documents && <Muted>Documents: PDF, plain text, Word, Excel, PowerPoint and OpenDocument files.</Muted>}
      {error !== null && <ErrorText>{error}</ErrorText>}
      <Muted>
        Recordings and photos are kept on this phone (in Movies/Qmember, Recordings/Qmember or Pictures/Qmember) as well as
        uploaded. Uploads wait for Wi-Fi unless you choose mobile data for one item, and they continue in the background.
      </Muted>
      <Button title="Uploads" kind="secondary" onPress={() => navigation.navigate('Uploads')} />
    </Screen>
  );
}
