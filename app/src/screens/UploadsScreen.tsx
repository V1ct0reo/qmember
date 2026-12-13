// The native upload queue: progress, waiting reasons, and the per-item actions (cancel,
// mobile data for this item, retry, remove). Waiting is never shown as an error.

import { Alert, FlatList, StyleSheet, Text, View } from 'react-native';

import QmemberUpload, { type UploadStatus } from '../../modules/qmember-upload';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { canUseMobileData, formatBytes, isFinished, statusText } from '../uploads/uploads';
import { useUploads } from '../uploads/useUploads';
import { Button, Muted } from '../ui';

function Row({ item, reload, onPair }: { item: UploadStatus; reload: () => Promise<void>; onPair: () => void }) {
  const run = (action: () => Promise<void>) => async () => {
    try {
      await action();
    } finally {
      await reload();
    }
  };
  const progress = item.bytesTotal > 0 && item.state === 'uploading' ? item.bytesSent / item.bytesTotal : null;
  return (
    <View style={local.row}>
      <Text style={local.title}>{item.title || item.filename || 'Untitled'}</Text>
      <Text style={[local.meta, item.state === 'failed' && local.failed]}>{statusText(item)}</Text>
      {progress !== null && (
        <View style={local.bar}>
          <View style={[local.fill, { width: `${Math.round(progress * 100)}%` }]} />
        </View>
      )}
      <View style={local.actions}>
        {item.waitingReason === 'not_paired' && <Button title="Pair again" onPress={onPair} />}
        {item.waitingReason === 'unmetered_network' && canUseMobileData(item) && (
          <Button
            title={`Use mobile data${item.bytesTotal > 0 ? ` (${formatBytes(item.bytesTotal - item.bytesSent)})` : ''}`}
            kind="secondary"
            onPress={() =>
              Alert.alert('Upload over mobile data?', `This uses about ${formatBytes(item.bytesTotal - item.bytesSent) || 'the file size'} of data.`, [
                { text: 'Not now', style: 'cancel' },
                { text: 'Upload', onPress: run(() => QmemberUpload.allowMeteredUpload(item.id)) },
              ])
            }
          />
        )}
        {item.state === 'failed' && <Button title="Try again" kind="secondary" onPress={run(() => QmemberUpload.retryUpload(item.id))} />}
        {!isFinished(item) && <Button title="Cancel" kind="secondary" onPress={run(() => QmemberUpload.cancelUpload(item.id))} />}
        {isFinished(item) && <Button title="Remove from list" kind="secondary" onPress={run(() => QmemberUpload.removeUpload(item.id))} />}
      </View>
    </View>
  );
}

export function UploadsScreen({ navigation }: ScreenProps<'Uploads'>) {
  const app = useAppState();
  const { refresh } = app;
  const { uploads, reload } = useUploads(() => {
    void refresh().catch(() => undefined);
  });

  return (
    <FlatList
      data={uploads}
      keyExtractor={(u) => u.id}
      contentContainerStyle={local.list}
      ListHeaderComponent={<Button title="Add a memory" onPress={() => navigation.navigate('Record')} />}
      ListEmptyComponent={<Muted>Nothing uploading. Recordings and chosen files appear here until they are on the server.</Muted>}
      renderItem={({ item }) => <Row item={item} reload={reload} onPair={() => navigation.navigate('Pair')} />}
    />
  );
}

const local = StyleSheet.create({
  list: { padding: 16, gap: 10 },
  row: { padding: 12, borderRadius: 6, backgroundColor: '#f2f4f7', gap: 6 },
  title: { fontSize: 17, color: '#111' },
  meta: { fontSize: 14, color: '#555' },
  failed: { color: '#a4161a' },
  bar: { height: 6, borderRadius: 3, backgroundColor: '#d5dbe3', overflow: 'hidden' },
  fill: { height: 6, backgroundColor: '#1f4e79' },
  actions: { gap: 8 },
});
