import type { NativeStackScreenProps } from '@react-navigation/native-stack';

import type { PickedFile } from '../modules/qmember-upload';

// Screens are reached by in-app navigation. The one way in from outside is an invite link
// (`qmember-dev://join?…`, `qmember://join?…` in production), handled by hand in App.tsx: it
// only ever opens the Join screen, which asks before it does anything. There is no React
// Navigation linking configuration, so no other screen can be opened or given parameters
// from outside.
export type RootStackParamList = {
  Library: undefined;
  Server: undefined;
  Pair: undefined;
  Player: { memoryId: string };
  Record: undefined;
  RecordAudio: undefined;
  UploadDetails: { file: PickedFile };
  Uploads: undefined;
  /** `link` is the invite link as received or pasted; the Join screen parses it. */
  Join: { link: string };
  Albums: undefined;
  Album: { albumId: string };
  AlbumAdd: { albumId: string };
};

export type ScreenProps<Name extends keyof RootStackParamList> = NativeStackScreenProps<RootStackParamList, Name>;
