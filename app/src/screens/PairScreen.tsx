import { useState } from 'react';

import { formatPairingCode, normalisePairingCode, parseInviteLink } from '../api';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { APP_SCHEME, URL_POLICY, useAppState } from '../state/AppState';
import { Body, Button, ErrorText, Field, Heading, Muted, Screen } from '../ui';

const DEFAULT_DEVICE_NAME = 'Android device';
const MAX_DEVICE_NAME = 64;

export function PairScreen({ navigation }: ScreenProps<'Pair'>) {
  const app = useAppState();
  const [code, setCode] = useState('');
  const [deviceName, setDeviceName] = useState(DEFAULT_DEVICE_NAME);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [link, setLink] = useState('');
  const [linkError, setLinkError] = useState<string | null>(null);

  const normalised = normalisePairingCode(code);

  function useInviteLink() {
    setLinkError(null);
    if (parseInviteLink(link, APP_SCHEME, URL_POLICY) === null) {
      setLinkError(
        'That is not an invite link this app can use. Copy the whole link. Plain http:// works only for an address on your home network or NetBird.',
      );
      return;
    }
    const value = link.trim();
    setLink('');
    navigation.navigate('Join', { link: value });
  }

  const inviteSection = (
    <>
      <Heading>Or use an invite link</Heading>
      <Body>Paste the invite link you were sent. It sets the server address and pairs this phone in one step.</Body>
      <Field
        label="Invite link"
        value={link}
        onChangeText={setLink}
        autoCapitalize="none"
        autoCorrect={false}
        autoComplete="off"
        importantForAutofill="no"
        keyboardType="url"
        placeholder="http://…/invite/qmi_…"
        onSubmitEditing={useInviteLink}
      />
      <Button title="Continue" kind="secondary" onPress={useInviteLink} disabled={link.trim() === ''} />
      {linkError !== null && <ErrorText>{linkError}</ErrorText>}
    </>
  );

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
        <Body>Set the server address first, or use an invite link.</Body>
        <Button title="Server address" onPress={() => navigation.replace('Server')} />
        {inviteSection}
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
      {inviteSection}
    </Screen>
  );
}
