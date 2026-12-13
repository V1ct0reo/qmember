import type { NativeStackScreenProps } from '@react-navigation/native-stack';

// Screens are reached only by in-app navigation. No linking configuration and no URL
// scheme exist, so nothing outside the app can open a screen or pass it parameters.
export type RootStackParamList = {
  Library: undefined;
  Server: undefined;
  Pair: undefined;
  Player: { memoryId: string };
  Record: undefined;
};

export type ScreenProps<Name extends keyof RootStackParamList> = NativeStackScreenProps<RootStackParamList, Name>;
