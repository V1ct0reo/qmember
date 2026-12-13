// Navigation: React Navigation's native stack, configured in code. No linking config and no
// URL scheme, so no screen can be opened from outside the app (see README.md, "Navigation").

import { NavigationContainer } from '@react-navigation/native';
import { createNativeStackNavigator } from '@react-navigation/native-stack';
import { StatusBar } from 'expo-status-bar';
import { Pressable, Text } from 'react-native';
import { SafeAreaProvider } from 'react-native-safe-area-context';

import type { RootStackParamList } from './navigation';
import { LibraryScreen } from './screens/LibraryScreen';
import { PairScreen } from './screens/PairScreen';
import { PlayerScreen } from './screens/PlayerScreen';
import { RecordAudioScreen } from './screens/RecordAudioScreen';
import { RecordScreen } from './screens/RecordScreen';
import { ServerScreen } from './screens/ServerScreen';
import { UploadDetailsScreen } from './screens/UploadDetailsScreen';
import { UploadsScreen } from './screens/UploadsScreen';
import { AppStateProvider } from './state/AppState';

const Stack = createNativeStackNavigator<RootStackParamList>();

export default function App() {
  return (
    <SafeAreaProvider>
      <AppStateProvider>
        <NavigationContainer>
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
          </Stack.Navigator>
        </NavigationContainer>
        <StatusBar style="dark" />
      </AppStateProvider>
    </SafeAreaProvider>
  );
}
