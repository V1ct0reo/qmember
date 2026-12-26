// Adding files: they go into the native queue at once, with the date the file itself offers.
// Titles, people and a better date are written on the back later (ADR 0025).

import { PermissionsAndroid, Platform } from 'react-native';

import QmemberUpload, { type PickedFile } from '../../modules/qmember-upload';
import { filenameOf } from './uploads';

async function askForNotifications() {
  // Android 13+: the upload's progress notification. Uploads run without it too.
  if (Platform.OS === 'android' && Number(Platform.Version) >= 33) {
    await PermissionsAndroid.request('android.permission.POST_NOTIFICATIONS' as never).catch(() => undefined);
  }
}

export interface EnqueueOptions {
  /** Made on the phone; the upload module creates it on the server first (ADR 0026 §7). */
  newAlbum?: { id: string; title: string };
  title?: string;
}

/** Queues the files and returns their queue IDs. They wait for Wi-Fi (ADR 0016). */
export async function enqueue(files: PickedFile[], albumId?: string, options: EnqueueOptions = {}): Promise<string[]> {
  await askForNotifications();
  const ids: string[] = [];
  for (const file of files) {
    const status = await QmemberUpload.enqueueUpload({
      fileUri: file.uri,
      recordedAt: file.suggestedRecordedAt,
      recordedAtPrecision: file.suggestedRecordedAt ? 'exact' : 'unknown',
      filename: filenameOf(file),
      ...(albumId ? { groups: [albumId] } : {}),
      ...options,
    });
    ids.push(status.id);
  }
  return ids;
}

export function pickProblem(error: unknown): string {
  const code = typeof error === 'object' && error !== null ? (error as { code?: unknown }).code : undefined;
  switch (code) {
    case 'ERR_NO_CAMERA':
      return 'This phone has no camera app that can do that.';
    case 'ERR_CAMERA_PERMISSION':
      return 'Qmember needs the camera permission for this. You can allow it in the phone settings.';
    case 'ERR_UPLOAD_MODULE_UNAVAILABLE':
      return 'Recording and uploading need the Qmember app build, not Expo Go.';
    default:
      return 'That did not work. Please try again.';
  }
}
