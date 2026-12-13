import { useFocusEffect } from '@react-navigation/native';
import { useCallback, useState } from 'react';
import { ActivityIndicator, FlatList, Pressable, RefreshControl, StyleSheet, Text, View } from 'react-native';

import { displayTitle, formatDuration, formatRecordedDate, isActive, playbackKind, type Memory } from '../api';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { Body, Button, ErrorText, Heading, Muted, Screen } from '../ui';
import { libraryNotice } from './libraryNotice';

function statusLine(memory: Memory): string {
  const parts: string[] = [];
  const kind = playbackKind(memory);
  parts.push(kind ?? 'unsupported type');
  const duration = formatDuration(memory.duration_seconds);
  if (duration) parts.push(duration);
  if (memory.title !== '') parts.push(formatRecordedDate(memory));
  if (!isActive(memory)) parts.push(memory.link_state.state === 'removed' ? 'removed' : 'not available');
  return parts.join(' · ');
}

export function LibraryScreen({ navigation }: ScreenProps<'Library'>) {
  const app = useAppState();
  const [refreshing, setRefreshing] = useState(false);
  // The last refresh's failure, kept raw: the notice depends on whether a list is showing.
  const [failure, setFailure] = useState<{ error: unknown } | null>(null);

  const { refresh, client, pairing } = app;

  const load = useCallback(async () => {
    if (client === null || pairing === null) return;
    setRefreshing(true);
    setFailure(null);
    try {
      await refresh();
    } catch (e) {
      // Unreachable: keep the last list and say so (a queued state, api.md §1.2). 401: pause
      // and prompt re-pairing; keep everything local (api.md §2.3).
      setFailure({ error: e });
    } finally {
      setRefreshing(false);
    }
  }, [client, pairing, refresh]);

  useFocusEffect(
    useCallback(() => {
      void load();
    }, [load]),
  );

  if (app.loading) {
    return (
      <View style={local.center}>
        <ActivityIndicator />
      </View>
    );
  }

  if (app.serverOrigin === null) {
    return (
      <Screen>
        <Heading>Welcome</Heading>
        <Body>Connect this phone to your Qmember server to see and play the archive&apos;s memories.</Body>
        <Body>Got an invite link? Open it on this phone, or paste it here instead.</Body>
        <Button title="Paste an invite link" onPress={() => navigation.navigate('Pair')} />
        <Button title="Set server address" kind="secondary" onPress={() => navigation.navigate('Server')} />
      </Screen>
    );
  }

  if (app.pairing === null) {
    return (
      <Screen>
        <Heading>Not paired</Heading>
        <Body>
          This phone needs to be paired with the server before it can list or upload memories. If you got an invite
          link, open it on this phone, or paste it on the next screen.
        </Body>
        <Button title="Pair this phone" onPress={() => navigation.navigate('Pair')} />
        <Button title="Server address" kind="secondary" onPress={() => navigation.navigate('Server')} />
      </Screen>
    );
  }

  const notice = failure === null ? null : libraryNotice(failure.error, app.memories.length > 0);

  return (
    <FlatList
      data={app.memories}
      keyExtractor={(memory) => memory.id}
      refreshControl={<RefreshControl refreshing={refreshing} onRefresh={load} />}
      contentContainerStyle={local.list}
      ListHeaderComponent={
        <View style={local.header}>
          {notice?.kind === 'offline' && <Muted>{notice.text}</Muted>}
          {notice?.kind === 'error' && <ErrorText>{notice.text}</ErrorText>}
          {notice?.kind === 'error' && notice.repair && (
            <Button title="Pair again" onPress={() => navigation.navigate('Pair')} />
          )}
          {app.member !== null && <Muted>Signed in as {app.member.display_name}</Muted>}
          <Button title="Add a memory" onPress={() => navigation.navigate('Record')} />
          {app.health?.features.includes('albums') && (
            <Button
              title={app.albums.length > 0 ? `Albums (${app.albums.length})` : 'Albums'}
              kind="secondary"
              onPress={() => navigation.navigate('Albums')}
            />
          )}
          <Button title="Uploads" kind="secondary" onPress={() => navigation.navigate('Uploads')} />
        </View>
      }
      ListEmptyComponent={
        refreshing || notice !== null ? undefined : <Muted>No memories yet. Pull down to refresh.</Muted>
      }
      renderItem={({ item }) => (
        <Pressable
          accessibilityRole="button"
          onPress={() => navigation.navigate('Player', { memoryId: item.id })}
          style={({ pressed }) => [local.row, pressed && local.rowPressed]}
        >
          <Text style={[local.title, !isActive(item) && local.inactive]}>{displayTitle(item)}</Text>
          <Text style={local.meta}>{statusLine(item)}</Text>
        </Pressable>
      )}
    />
  );
}

const local = StyleSheet.create({
  center: { flex: 1, alignItems: 'center', justifyContent: 'center' },
  list: { padding: 16, gap: 8 },
  header: { gap: 12, marginBottom: 8 },
  row: { paddingVertical: 12, paddingHorizontal: 12, borderRadius: 6, backgroundColor: '#f2f4f7', gap: 4 },
  rowPressed: { backgroundColor: '#e1e6ee' },
  title: { fontSize: 17, color: '#111' },
  inactive: { color: '#777' },
  meta: { fontSize: 14, color: '#555' },
});
