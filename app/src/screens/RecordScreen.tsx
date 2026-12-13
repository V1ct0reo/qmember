// Placeholder. Recording and uploading arrive with the native upload module
// (modules/qmember-upload, ADR 0021). The button below only proves the JS-to-native wiring:
// it calls the module, which rejects with ERR_NOT_IMPLEMENTED (or "unavailable" when the
// module isn't in this build).

import { useState } from 'react';

import QmemberUpload, { UploadModuleError, isUploadModuleAvailable } from '../../modules/qmember-upload';
import { Body, Button, Heading, KeyValue, Muted, Screen } from '../ui';

function codeOf(error: unknown): string {
  if (error instanceof UploadModuleError) return error.code;
  if (typeof error === 'object' && error !== null && typeof (error as { code?: unknown }).code === 'string') {
    return (error as { code: string }).code;
  }
  return 'unknown error';
}

export function RecordScreen() {
  const [result, setResult] = useState<string | null>(null);

  async function tryPicker() {
    setResult(null);
    try {
      const picked = await QmemberUpload.pickFile('video');
      setResult(picked === null ? 'Picker closed.' : `Picked ${picked.displayName ?? 'a file'}.`);
    } catch (e) {
      setResult(codeOf(e));
    }
  }

  return (
    <Screen>
      <Heading>Record or upload</Heading>
      <Body>Not built yet. The next step is the native upload module, which will:</Body>
      <Body>
        • record a video or an audio clip, or open the system picker for an existing file (no storage permission, no
        copy of the file);
      </Body>
      <Body>
        • upload it with tus, resuming after a dropped connection or after the app was closed, over Wi-Fi by default or
        over mobile data when you choose it for one item;
      </Body>
      <Body>• turn it into a memory on the server and show it in the library.</Body>
      <Muted>
        Uploads run in native code on purpose, so they keep going while the app is in the background and can never be
        broken by an app update.
      </Muted>
      <KeyValue label="Native module" value={isUploadModuleAvailable ? 'linked (stubs only)' : 'not in this build'} />
      <Button title="Test the module call" kind="secondary" onPress={tryPicker} />
      {result !== null && <KeyValue label="Result" value={result} />}
    </Screen>
  );
}
