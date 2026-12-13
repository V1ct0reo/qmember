import { useState } from 'react';

import { formatPairingCode, normalisePairingCode } from '../api';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { useAppState } from '../state/AppState';
import { Body, Button, ErrorText, Field, Heading, Muted, Screen } from '../ui';

const DEFAULT_DEVICE_NAME = 'Android device';
const MAX_DEVICE_NAME = 64;

export function PairScreen({ navigation }: ScreenProps<'Pair'>) {
  const app = useAppState();
  const [code, setCode] = useState('');
  const [deviceName, setDeviceName] = useState(DEFAULT_DEVICE_NAME);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const normalised = normalisePairingCode(code);

  async function pair() {
    setError(null);
    if (app.client === null) {
      setError('Set the server address first.');
      return;
    }
    if (normalised === null) {
      setError('The code has 8 characters, letters and digits, as shown on the admin page.');
      return;
    }
    setBusy(true);
    try {
      const name = deviceName.trim().slice(0, MAX_DEVICE_NAME) || DEFAULT_DEVICE_NAME;
      // The pairing code is never logged and is dropped from state once pairing succeeds.
      const response = await app.client.pair({ code: formatPairingCode(normalised), device_name: name });
      await app.completePairing(response, name);
      setCode('');
      navigation.reset({ index: 0, routes: [{ name: 'Library' }] });
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }

  if (app.serverOrigin === null) {
    return (
      <Screen>
        <Heading>Pair this phone</Heading>
        <Body>Set the server address first.</Body>
        <Button title="Server address" onPress={() => navigation.replace('Server')} />
      </Screen>
    );
  }

  return (
    <Screen>
      <Heading>Pair this phone</Heading>
      <Body>
        On the server&apos;s admin page, create a pairing code. Type it here within 10 minutes. Each code works once.
      </Body>
      <Field
        label="Pairing code"
        value={code}
        onChangeText={setCode}
        autoCapitalize="characters"
        autoCorrect={false}
        autoComplete="off"
        importantForAutofill="no"
        maxLength={16}
        placeholder="XXXX-XXXX"
        onSubmitEditing={pair}
      />
      <Field
        label="Name of this phone (shown in the admin's device list)"
        value={deviceName}
        onChangeText={setDeviceName}
        maxLength={MAX_DEVICE_NAME}
      />
      <Button title="Pair" onPress={pair} busy={busy} disabled={normalised === null} />
      {error !== null && <ErrorText>{error}</ErrorText>}
      {app.pairing !== null && (
        <Muted>
          This phone is already paired with this server as &quot;{app.pairing.deviceName}&quot;. Pairing again creates a
          new device entry; the admin can revoke the old one.
        </Muted>
      )}
    </Screen>
  );
}
