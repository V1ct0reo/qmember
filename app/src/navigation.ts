import type { NativeStackScreenProps } from '@react-navigation/native-stack';

import type { Target } from './api';

// Screens are reached by in-app navigation. From outside there are two ways in: something shared
// from another app opens the Share screen, which asks where to put it, and an invite link
// (`qmember-dev://join?…`, `qmember://join?…` in production), handled by hand in App.tsx: it
// only ever opens the Join screen, which asks before it does anything. There is no React
// Navigation linking configuration, so no other screen can be opened or given parameters
// from outside.
export type RootStackParamList = {
  /** The four tabs. `jump`: scroll the library there (model/time sortOf). */
  Home: { tab?: Tab; jump?: { sort: number | null; at: number } } | undefined;
  Find: undefined;
  Memory: { memoryId: string };
  /** `by`: only what this member added; a step of its own, so back shows the whole album. */
  Album: { albumId: string; by?: string };
  /** A shared album becomes one on the shelf. */
  ToShelf: { albumId: string };
  Capture: { albumId?: string } | undefined;
  RecordAudio: { albumId?: string } | undefined;
  /** What was just added: uploads by their queue ID. */
  OnTheWay: { uploadIds: string[]; albumId?: string };
  /** Memories of the library for an album. */
  PickMemories: { albumId: string };
  Uploads: undefined;
  Sheet: undefined;
  /** The label editor: for one label, or for the whole sheet. */
  Compose: { target?: Target };
  PrintOne: { target: Target };
  Printed: { printId: string };
  Prints: undefined;
  Server: undefined;
  /** What the server recognises (feature `ai`): switches and models. */
  Ai: undefined;
  /** `memoryId`: opens with this memory's titles. */
  AiCompare: { memoryId?: string } | undefined;
  People: undefined;
  Pair: undefined;
  /** Something another app shared. `at` tells one share from the next. */
  Share: { share: number };
  /** `link` is the invite link as received or pasted; the Join screen parses it. */
  Join: { link: string };
};

export type Tab = 'library' | 'years' | 'albums' | 'codes';

export type ScreenProps<Name extends keyof RootStackParamList> = NativeStackScreenProps<RootStackParamList, Name>;
