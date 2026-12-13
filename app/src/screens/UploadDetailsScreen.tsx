// Title, note and date for one file, then into the native queue. The date is the memory's
// date (it decides the slug, ADR 0003), so it is asked for at a precision the user picks.

import { useState } from 'react';
import { PermissionsAndroid, Platform, Pressable, StyleSheet, Text, View } from 'react-native';

import QmemberUpload, { type RecordedAtPrecision } from '../../modules/qmember-upload';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { PRECISIONS, buildRequest, formatBytes, formatDateInput } from '../uploads/uploads';
import { Button, ErrorText, Field, Heading, KeyValue, Muted, Screen } from '../ui';

async function askForNotifications() {
  // Android 13+: the upload's progress notification. Uploads run without it too.
  if (Platform.OS === 'android' && Platform.Version >= 33) {
    try {
      await PermissionsAndroid.request('android.permission.POST_NOTIFICATIONS' as never);
    } catch {
      // Not fatal.
    }
  }
}

export function UploadDetailsScreen({ navigation, route }: ScreenProps<'UploadDetails'>) {
  const { file } = route.params;
  const app = useAppState();
  const initialPrecision: RecordedAtPrecision = file.suggestedRecordedAt ? 'exact' : 'year';
  const [precision, setPrecision] = useState<RecordedAtPrecision>(initialPrecision);
  const [date, setDate] = useState(formatDateInput(file.suggestedRecordedAt, initialPrecision));
  const [title, setTitle] = useState('');
  const [note, setNote] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const health = app.health;
  const tooLarge =
    file.sizeBytes !== null && health !== null && file.sizeBytes > health.uploads.max_upload_bytes;
  const noSpace =
    file.sizeBytes !== null && health !== null && !tooLarge && file.sizeBytes > health.uploads.available_bytes;

  function choosePrecision(next: RecordedAtPrecision) {
    setPrecision(next);
    // Re-show the suggested date at the new precision, unless the user typed something else.
    if (date === formatDateInput(file.suggestedRecordedAt, precision)) {
      setDate(formatDateInput(file.suggestedRecordedAt, next));
    }
  }

  async function enqueue(allowMetered: boolean) {
    setError(null);
    const check = buildRequest(file, { title, note, date, precision }, allowMetered);
    if (!check.ok) {
      setError(check.message);
      return;
    }
    setBusy(true);
    try {
      await askForNotifications();
      await QmemberUpload.enqueueUpload(check.request);
      navigation.popToTop();
      navigation.navigate('Uploads');
    } catch {
      setError('The upload could not be queued. Please try again.');
    } finally {
      setBusy(false);
    }
  }

  const size = formatBytes(file.sizeBytes);

  return (
    <Screen>
      <Heading>Details</Heading>
      <KeyValue label="File" value={[file.displayName ?? 'unnamed', size].filter(Boolean).join(' · ')} />
      {tooLarge && <ErrorText>This file is larger than the server accepts ({formatBytes(health!.uploads.max_upload_bytes)}).</ErrorText>}
      {noSpace && <ErrorText>The server has only {formatBytes(health!.uploads.available_bytes)} free. The upload will wait until there is room.</ErrorText>}
      {app.pairing === null && <ErrorText>This phone is not paired yet. The upload will wait until it is.</ErrorText>}
      <Field label="Title" value={title} onChangeText={setTitle} placeholder="e.g. Grandpa tells the 1963 winter story" maxLength={200} />
      <Field label="Note" value={note} onChangeText={setNote} placeholder="Optional" multiline maxLength={4000} />
      <Text style={local.label}>How exact is the date?</Text>
      <View style={local.chips}>
        {PRECISIONS.map((p) => (
          <Pressable
            key={p.value}
            accessibilityRole="radio"
            accessibilityState={{ selected: precision === p.value }}
            onPress={() => choosePrecision(p.value)}
            style={[local.chip, precision === p.value && local.chipOn]}
          >
            <Text style={[local.chipText, precision === p.value && local.chipTextOn]}>{p.label}</Text>
          </Pressable>
        ))}
      </View>
      {precision !== 'unknown' && (
        <Field
          label="Date"
          value={date}
          onChangeText={setDate}
          autoCapitalize="none"
          autoCorrect={false}
          placeholder={{ exact: 'YYYY-MM-DD HH:MM', day: 'YYYY-MM-DD', month: 'YYYY-MM', year: 'YYYY', decade: 'YYYY', unknown: '' }[precision]}
        />
      )}
      {error !== null && <ErrorText>{error}</ErrorText>}
      <Button title="Upload over Wi-Fi" onPress={() => enqueue(false)} busy={busy} disabled={tooLarge} />
      <Button
        title={`Upload now, also over mobile data${size ? ` (${size})` : ''}`}
        kind="secondary"
        onPress={() => enqueue(true)}
        disabled={busy || tooLarge}
      />
      <Muted>The file stays on this phone. The upload continues when the app is closed.</Muted>
    </Screen>
  );
}

const local = StyleSheet.create({
  label: { fontSize: 14, color: '#333' },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: 8 },
  chip: { borderWidth: 1, borderColor: '#1f4e79', borderRadius: 16, paddingHorizontal: 12, paddingVertical: 6 },
  chipOn: { backgroundColor: '#1f4e79' },
  chipText: { color: '#1f4e79', fontSize: 14 },
  chipTextOn: { color: '#fff' },
});
