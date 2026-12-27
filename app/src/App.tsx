// Navigation: React Navigation's native stack, configured in code. There is no linking
// config: the one link the app answers is an invite (`<scheme>://join?…`), handled here by
// hand. It opens the Join screen and nothing else (see README.md, "Navigation").

import { createNavigationContainerRef, NavigationContainer } from '@react-navigation/native';
import { createNativeStackNavigator } from '@react-navigation/native-stack';
import { StatusBar } from 'expo-status-bar';
import { useEffect, useRef } from 'react';
import { Linking } from 'react-native';
import { GestureHandlerRootView } from 'react-native-gesture-handler';
import { SafeAreaProvider } from 'react-native-safe-area-context';

import QmemberUpload, { isUploadModuleAvailable, onShared } from '../modules/qmember-upload';
import { LabelActionsProvider, type GoTo } from './labels/LabelActions';
import type { RootStackParamList } from './navigation';
import { AiCompareScreen } from './screens/AiCompareScreen';
import { AiScreen } from './screens/AiScreen';
import { AlbumScreen } from './screens/AlbumScreen';
import { CaptureScreen } from './screens/CaptureScreen';
import { ComposeScreen } from './screens/ComposeScreen';
import { FindScreen } from './screens/FindScreen';
import { HomeScreen } from './screens/HomeScreen';
import { JoinScreen } from './screens/JoinScreen';
import { MemoryScreen } from './screens/MemoryScreen';
import { OnTheWayScreen } from './screens/OnTheWayScreen';
import { PairScreen } from './screens/PairScreen';
import { PeopleScreen } from './screens/PeopleScreen';
import { PickMemoriesScreen } from './screens/PickMemoriesScreen';
import { PrintedScreen, PrintsScreen } from './screens/PrintsScreens';
import { PrintOneScreen } from './screens/PrintOneScreen';
import { RecordAudioScreen } from './screens/RecordAudioScreen';
import { ServerScreen } from './screens/ServerScreen';
import { ShareScreen } from './screens/ShareScreen';
import { SheetScreen } from './screens/SheetScreen';
import { ToShelfScreen } from './screens/ToShelfScreen';
import { UploadsScreen } from './screens/UploadsScreen';
import { APP_SCHEME, AppStateProvider } from './state/AppState';
import { ArchiveProvider } from './state/useArchive';
import { ViewSettingsProvider } from './state/viewSettings';
import { C, NEUTRAL } from './theme';
import { ToastProvider } from './ui';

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

/** Another app's share menu: what started the app, and what arrives while it runs. */
function useShares() {
  const look = useRef(() => {
    if (!isUploadModuleAvailable || !navigationRef.isReady()) return;
    QmemberUpload.waitingShare().then(
      // The same share asked for twice stays on the same screen.
      (share) => { if (share !== null) navigationRef.navigate('Share', { share }); },
      () => undefined,
    );
  }).current;
  useEffect(() => {
    const subscription = onShared(look);
    return () => subscription.remove();
  }, [look]);
  return look;
}

/** The setup screens keep a plain header; all others draw their own. */
const SETUP = {
  headerShown: true,
  headerShadowVisible: false,
  headerTintColor: C.ink,
  headerStyle: { backgroundColor: NEUTRAL.wash },
  headerTitleStyle: { fontFamily: 'Figtree', fontWeight: '700' as const, fontSize: 17 },
};

function goTo(to: GoTo) {
  if (!navigationRef.isReady()) return;
  if (to.screen === 'Sheet') navigationRef.navigate('Sheet');
  else if (to.screen === 'Printed') navigationRef.navigate('Printed', { printId: to.printId });
  else navigationRef.navigate(to.screen, { target: to.target });
}

export default function App() {
  const openInvite = useInviteLinks();
  const openShare = useShares();
  const onReady = () => { openInvite(); openShare(); };
  return (
    <GestureHandlerRootView style={{ flex: 1 }}>
      <SafeAreaProvider>
        <AppStateProvider>
          <ArchiveProvider>
            <ViewSettingsProvider>
              <ToastProvider>
                <LabelActionsProvider goTo={goTo}>
                  <NavigationContainer ref={navigationRef} onReady={onReady}>
                    <Stack.Navigator initialRouteName="Home" screenOptions={{ headerShown: false, contentStyle: { backgroundColor: NEUTRAL.wash }, animation: 'slide_from_right' }}>
                      <Stack.Screen name="Home" component={HomeScreen} />
                      <Stack.Screen name="Find" component={FindScreen} options={{ animation: 'fade' }} />
                      <Stack.Screen name="Memory" component={MemoryScreen} />
                      <Stack.Screen name="Album" component={AlbumScreen} />
                      <Stack.Screen name="ToShelf" component={ToShelfScreen} />
                      <Stack.Screen name="Capture" component={CaptureScreen} />
                      <Stack.Screen name="RecordAudio" component={RecordAudioScreen} options={{ gestureEnabled: false }} />
                      <Stack.Screen name="OnTheWay" component={OnTheWayScreen} />
                      <Stack.Screen name="PickMemories" component={PickMemoriesScreen} />
                      <Stack.Screen name="Uploads" component={UploadsScreen} />
                      <Stack.Screen name="Sheet" component={SheetScreen} />
                      <Stack.Screen name="Compose" component={ComposeScreen} />
                      <Stack.Screen name="PrintOne" component={PrintOneScreen} />
                      <Stack.Screen name="Printed" component={PrintedScreen} />
                      <Stack.Screen name="Prints" component={PrintsScreen} />
                      <Stack.Screen name="Ai" component={AiScreen} />
                      <Stack.Screen name="AiCompare" component={AiCompareScreen} />
                      <Stack.Screen name="People" component={PeopleScreen} />
                      <Stack.Screen name="Share" component={ShareScreen} options={{ animation: 'slide_from_bottom', gestureEnabled: false }} />
                      <Stack.Screen name="Server" component={ServerScreen} options={{ ...SETUP, title: 'You and your server' }} />
                      <Stack.Screen name="Pair" component={PairScreen} options={{ ...SETUP, title: 'Connect this phone' }} />
                      <Stack.Screen name="Join" component={JoinScreen} options={{ ...SETUP, title: 'Join' }} />
                    </Stack.Navigator>
                  </NavigationContainer>
                </LabelActionsProvider>
              </ToastProvider>
            </ViewSettingsProvider>
          </ArchiveProvider>
          <StatusBar style="dark" />
        </AppStateProvider>
      </SafeAreaProvider>
    </GestureHandlerRootView>
  );
}
