// Telemetry stays off (ADR 0013, kept by ADR 0021): every npm script that runs the Expo CLI
// sets EXPO_NO_TELEMETRY=1 itself, so it holds without the shell profile too.

import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const scripts: Record<string, string> = JSON.parse(
  readFileSync(join(__dirname, '..', '..', 'package.json'), 'utf8'),
).scripts;

/** Each `expo` command in a script, with the environment assignments in front of it. */
function expoCommands(script: string): { env: string[]; text: string }[] {
  const found = [];
  for (const segment of script.split(/&&|\|\||[;|]/)) {
    const words = segment.trim().split(/\s+/);
    const env: string[] = [];
    while (words.length > 0 && /^[A-Za-z_][A-Za-z0-9_]*=/.test(words[0])) env.push(words.shift() as string);
    if (words[0] === 'npx') words.shift();
    if (words[0] === 'expo') found.push({ env, text: segment.trim() });
  }
  return found;
}

test('the scan finds expo commands, with or without npx and after other commands', () => {
  expect(expoCommands('expo start')).toEqual([{ env: [], text: 'expo start' }]);
  expect(expoCommands('tsc && npx expo export')).toEqual([{ env: [], text: 'npx expo export' }]);
  expect(expoCommands('EXPO_NO_TELEMETRY=1 expo run:android')[0].env).toEqual(['EXPO_NO_TELEMETRY=1']);
  expect(expoCommands('node scripts/check-permissions.mjs')).toEqual([]);
  expect(expoCommands('jest')).toEqual([]);
});

test('package.json has expo scripts to check', () => {
  expect(Object.values(scripts).some((script) => expoCommands(script).length > 0)).toBe(true);
});

test.each(Object.entries(scripts))('script %j runs expo only with EXPO_NO_TELEMETRY=1', (_name, script) => {
  for (const command of expoCommands(script)) {
    expect(command.env).toContain('EXPO_NO_TELEMETRY=1');
  }
});
