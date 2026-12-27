import { useState } from 'react';
import { Alert } from 'react-native';

import { createApiClient, parseServerAddress, userAgentFor, type Health } from '../api';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { APP_VERSION, URL_POLICY, useAppState } from '../state/AppState';
import { Body, Button, ErrorText, Field, Heading, KeyValue, Muted, Row, Screen } from '../ui';

function formatBytes(bytes: number): string {
  const gib = bytes / 1024 ** 3;
  return gib >= 1 ? `${gib.toFixed(1)} GiB` : `${(bytes / 1024 ** 2).toFixed(0)} MiB`;
}

export function ServerScreen({ navigation }: ScreenProps<'Server'>) {
  const app = useAppState();
  const [address, setAddress] = useState(app.serverOrigin ?? '');
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [checked, setChecked] = useState<{ origin: string; health: Health } | null>(null);

  async function checkConnection() {
    setError(null);
    setChecked(null);
    let origin: string;
    try {
      origin = parseServerAddress(address, URL_POLICY);
    } catch (e) {
      setError(describeError(e));
      return;
    }
    setChecking(true);
    try {
      // Health needs no token, so a fresh client without one is used for the check.
      const client = createApiClient({ baseUrl: origin, userAgent: userAgentFor(APP_VERSION) });
      const health = await client.health();
      setChecked({ origin, health });
      setAddress(origin);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setChecking(false);
    }
  }

  async function save(origin: string, health: Health) {
    setError(null);
    let forgotPairing: boolean;
    try {
      ({ forgotPairing } = await app.setServer(origin, health));
    } catch (e) {
      // Saving to secure storage failed: stay here and say so.
      setError(describeError(e));
      return;
    }
    if (forgotPairing || app.pairing === null) {
      navigation.replace('Pair');
    } else {
      navigation.goBack();
    }
  }

  function useThisServer() {
    if (checked === null) return;
    const { origin, health } = checked;
    if (app.pairing !== null && app.serverOrigin !== origin) {
      Alert.alert(
        'Switch server?',
        'This phone is paired with the current server. Switching forgets that pairing; you will pair again with the new one.',
        [
          { text: 'Cancel', style: 'cancel' },
          { text: 'Switch', style: 'destructive', onPress: () => void save(origin, health) },
        ],
      );
      return;
    }
    void save(origin, health);
  }

  const features = checked?.health.features ?? [];
  const missing = ['pairing', 'memories'].filter((f) => !features.includes(f));

  return (
    <Screen>
      {app.pairing !== null && app.health?.features.includes('ai') && (
        <Row icon="look" title="What the server recognises" sub="Search by meaning, faces, drafted titles" chevron last onPress={() => navigation.navigate('Ai')} />
      )}
      <Heading>Server address</Heading>
      <Body>
        The address of the Qmember server&apos;s admin plane, for example http://100.64.12.34:8781 (NetBird) or
        http://192.168.1.20:8781 (home network). Prefer the NetBird address: over the bare LAN, plain HTTP is not
        encrypted.
      </Body>
      {URL_POLICY.allowCleartext ? (
        <Muted>
          Test build: plain http:// is allowed to this one host, and only to a LAN or NetBird address or a name ending in
          .local, .lan, .home.arpa, .internal or .netbird.cloud.
        </Muted>
      ) : (
        <Muted>This build connects over https:// only.</Muted>
      )}
      <Field
        label="Server address"
        value={address}
        onChangeText={(text) => {
          setAddress(text);
          setChecked(null);
        }}
        autoCapitalize="none"
        autoCorrect={false}
        keyboardType="url"
        placeholder="http://100.64.12.34:8781"
        onSubmitEditing={checkConnection}
      />
      <Button title="Check connection" onPress={checkConnection} busy={checking} />
      {error !== null && <ErrorText>{error}</ErrorText>}
      {checked !== null && (
        <>
          <Heading>Connected</Heading>
          <KeyValue label="Server version" value={checked.health.server_version} />
          <KeyValue label="API version" value={checked.health.api_version} />
          <KeyValue label="App version" value={APP_VERSION} />
          <KeyValue label="Features" value={features.join(', ') || 'none'} />
          <KeyValue
            label="Uploads"
            value={
              checked.health.uploads.accepting
                ? `accepting, up to ${formatBytes(checked.health.uploads.max_upload_bytes)} per file, ${formatBytes(checked.health.uploads.available_bytes)} free`
                : 'server is out of space'
            }
          />
          {missing.length > 0 && (
            <ErrorText>This server does not offer {missing.join(' and ')}, which this app needs.</ErrorText>
          )}
          <Button title="Use this server" onPress={useThisServer} disabled={missing.length > 0} />
        </>
      )}
    </Screen>
  );
}
