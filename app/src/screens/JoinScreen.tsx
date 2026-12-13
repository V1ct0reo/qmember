// Joining a server with an invite link (ADR 0023 §2). The link comes from outside the app
// (the landing page's "Open in Qmember" button) or is pasted on the Pair screen. Nothing
// happens until the user has seen which server it is and tapped Join: a link alone never
// changes the server or pairs the phone.

import { useMemo, useState } from 'react';

import { createApiClient, parseInviteLink, userAgentFor } from '../api';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { APP_SCHEME, APP_VERSION, URL_POLICY, useAppState } from '../state/AppState';
import { Body, Button, ErrorText, Field, Heading, KeyValue, Muted, Screen } from '../ui';

const DEFAULT_DEVICE_NAME = 'Android device';
const MAX_DEVICE_NAME = 64;

export function JoinScreen({ route, navigation }: ScreenProps<'Join'>) {
  const app = useAppState();
  const invite = useMemo(() => parseInviteLink(route.params.link, APP_SCHEME, URL_POLICY), [route.params.link]);
  const [deviceName, setDeviceName] = useState(DEFAULT_DEVICE_NAME);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Opened from a link at a cold start, Join is the only screen: leaving goes to the library.
  function leave() {
    if (navigation.canGoBack()) navigation.goBack();
    else navigation.reset({ index: 0, routes: [{ name: 'Library' }] });
  }

  if (invite === null) {
    return (
      <Screen>
        <Heading>Not an invite</Heading>
        <Body>
          This link is not a Qmember invite this app can use. An invite to a server over plain http:// works only for an
          address on your home network or NetBird; anything else needs https://.
        </Body>
        <Button title="Back" onPress={leave} />
      </Screen>
    );
  }

  const switching = app.serverOrigin !== null && app.serverOrigin !== invite.serverOrigin;
  const repairing = !switching && app.pairing !== null;

  async function join() {
    if (invite === null) return;
    setError(null);
    setBusy(true);
    try {
      // A client of its own: the configured server (if any) stays as it is until pairing
      // has worked.
      const client = createApiClient({ baseUrl: invite.serverOrigin, userAgent: userAgentFor(APP_VERSION) });
      const health = await client.health();
      if (!health.features.includes('invites')) {
        setError('This server does not know invite links yet. Ask for a pairing code instead.');
        return;
      }
      const name = deviceName.trim().slice(0, MAX_DEVICE_NAME) || DEFAULT_DEVICE_NAME;
      // The invite token is never logged and is not kept once pairing has worked.
      const response = await client.pair({ invite: invite.token, device_name: name });
      await app.setServer(invite.serverOrigin, health);
      await app.completePairing(response, name, invite.serverOrigin);
      navigation.reset({ index: 0, routes: [{ name: 'Library' }] });
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Screen>
      <Heading>Join a Qmember server</Heading>
      <Body>You were invited to a family archive. Join only if you expected this invite.</Body>
      <KeyValue label="Server" value={invite.serverOrigin} />
      {switching && (
        <ErrorText>
          This phone is set up for a different server ({app.serverOrigin}). Joining switches to the new one and forgets
          the current pairing.
        </ErrorText>
      )}
      {repairing && (
        <Muted>
          This phone is already paired with this server as &quot;{app.pairing?.deviceName}&quot;. Joining again pairs it
          as the invited person.
        </Muted>
      )}
      <Field
        label="Name of this phone (shown in the admin's device list)"
        value={deviceName}
        onChangeText={setDeviceName}
        maxLength={MAX_DEVICE_NAME}
      />
      <Button title="Join" onPress={join} busy={busy} />
      <Button title="Not now" kind="secondary" onPress={leave} disabled={busy} />
      {error !== null && <ErrorText>{error}</ErrorText>}
      <Muted>The invite works once. After joining, this phone can upload and see what is shared with you.</Muted>
    </Screen>
  );
}
