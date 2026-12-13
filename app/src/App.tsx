// Navigation: React Navigation's native stack, configured in code. There is no linking
// config: the one link the app answers is an invite (`<scheme>://join?…`), handled here by
// hand. It opens the Join screen and nothing else (see README.md, "Navigation").

import { createNavigationContainerRef, NavigationContainer } from '@react-navigation/native';
import { createNativeStackNavigator } from '@react-navigation/native-stack';
import { StatusBar } from 'expo-status-bar';
import { useEffect, useRef } from 'react';
import { Linking, Pressable, Text } from 'react-native';
import { SafeAreaProvider } from 'react-native-safe-area-context';

import type { RootStackParamList } from './navigation';
import { AlbumAddScreen } from './screens/AlbumAddScreen';
import { AlbumScreen } from './screens/AlbumScreen';
import { AlbumsScreen } from './screens/AlbumsScreen';
import { JoinScreen } from './screens/JoinScreen';
import { LibraryScreen } from './screens/LibraryScreen';
import { PairScreen } from './screens/PairScreen';
import { PlayerScreen } from './screens/PlayerScreen';
import { RecordAudioScreen } from './screens/RecordAudioScreen';
import { RecordScreen } from './screens/RecordScreen';
import { ServerScreen } from './screens/ServerScreen';
import { UploadDetailsScreen } from './screens/UploadDetailsScreen';
import { UploadsScreen } from './screens/UploadsScreen';
import { APP_SCHEME, AppStateProvider } from './state/AppState';

const Stack = createNativeStackNavigator<RootStackParamList>();
const navigationRef = createNavigationContainerRef<RootStackParamList>();

/** Only `<scheme>://join…` links are taken; the Join screen parses and checks the rest. */
function isJoinLink(url: string): boolean {
  return url.toLowerCase().startsWith(`${APP_SCHEME}://join`);
}

/**
 * Invite links: the one that started the app and any that arrive while it runs. A link that
 * arrives before navigation is ready waits for it.
 */
function useInviteLinks() {
  const pending = useRef<string | null>(null);

  function open(url: string | null | undefined) {
    if (!url || !isJoinLink(url)) return;
    if (navigationRef.isReady()) navigationRef.navigate('Join', { link: url });
    else pending.current = url;
  }

  useEffect(() => {
    void Linking.getInitialURL()
      .then(open)
      .catch(() => undefined);
    const subscription = Linking.addEventListener('url', ({ url }) => open(url));
    return () => subscription.remove();
  }, []);

  return () => {
    const url = pending.current;
    pending.current = null;
    open(url);
  };
}

export default function App() {
  const onReady = useInviteLinks();
  return (
    <SafeAreaProvider>
      <AppStateProvider>
        <NavigationContainer ref={navigationRef} onReady={onReady}>
          <Stack.Navigator initialRouteName="Library">
            <Stack.Screen
              name="Library"
              component={LibraryScreen}
              options={({ navigation }) => ({
                title: 'Qmember',
                headerRight: () => (
                  <Pressable accessibilityRole="button" onPress={() => navigation.navigate('Server')} hitSlop={12}>
                    <Text style={{ color: '#1f4e79', fontSize: 16 }}>Server</Text>
                  </Pressable>
                ),
              })}
            />
            <Stack.Screen name="Server" component={ServerScreen} options={{ title: 'Server' }} />
            <Stack.Screen name="Pair" component={PairScreen} options={{ title: 'Pair' }} />
            <Stack.Screen name="Player" component={PlayerScreen} options={{ title: 'Memory' }} />
            <Stack.Screen name="Record" component={RecordScreen} options={{ title: 'Add a memory' }} />
            <Stack.Screen name="RecordAudio" component={RecordAudioScreen} options={{ title: 'Record audio' }} />
            <Stack.Screen name="UploadDetails" component={UploadDetailsScreen} options={{ title: 'Details' }} />
            <Stack.Screen name="Uploads" component={UploadsScreen} options={{ title: 'Uploads' }} />
            <Stack.Screen name="Join" component={JoinScreen} options={{ title: 'Join' }} />
            <Stack.Screen name="Albums" component={AlbumsScreen} options={{ title: 'Albums' }} />
            <Stack.Screen name="Album" component={AlbumScreen} options={{ title: 'Album' }} />
            <Stack.Screen name="AlbumAdd" component={AlbumAddScreen} options={{ title: 'Add to album' }} />
          </Stack.Navigator>
        </NavigationContainer>
        <StatusBar style="dark" />
      </AppStateProvider>
    </SafeAreaProvider>
  );
}
