// Plays or shows a memory through the viewer plane: viewer_base_url + paths.media, with no
// Authorization header (api.md §3.7). The players use HTTP range requests for seeking.
// Photos are shown with React Native's Image; documents open in the phone's browser, the
// way a printed code opens them; HEIC photos and office files are downloads (ADR 0024).

import { useAudioPlayer, useAudioPlayerStatus } from 'expo-audio';
import { useVideoPlayer, VideoView } from 'expo-video';
import { useState } from 'react';
import { Image, Linking, StyleSheet, View } from 'react-native';

import {
  displayTitle,
  formatDuration,
  formatRecordedDate,
  isActive,
  kindLabel,
  playbackKind,
  resolveViewerUrl,
  type Memory,
} from '../api';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { URL_POLICY, useAppState } from '../state/AppState';
import { Body, Button, ErrorText, Heading, KeyValue, Muted, Screen } from '../ui';

function VideoPlayback({ url }: { url: string }) {
  const player = useVideoPlayer({ uri: url });
  return (
    <View style={local.video}>
      <VideoView player={player} style={StyleSheet.absoluteFill} nativeControls contentFit="contain" />
    </View>
  );
}

function AudioPlayback({ url }: { url: string }) {
  const player = useAudioPlayer({ uri: url });
  const status = useAudioPlayerStatus(player);
  const position = `${formatDuration(status.currentTime)} / ${formatDuration(status.duration) || '…'}`;
  return (
    <View style={local.audio}>
      <Body>{status.isLoaded ? position : 'Loading…'}</Body>
      <Button
        title={status.playing ? 'Pause' : 'Play'}
        onPress={() => (status.playing ? player.pause() : player.play())}
        disabled={!status.isLoaded}
      />
      <Button title="Back 15 s" kind="secondary" onPress={() => void player.seekTo(Math.max(0, status.currentTime - 15))} />
    </View>
  );
}

function PhotoView({ url, title }: { url: string; title: string }) {
  const [failed, setFailed] = useState(false);
  const [ratio, setRatio] = useState(4 / 3);
  if (failed) {
    return <ErrorText>The photo could not be loaded. Try opening it in the browser below.</ErrorText>;
  }
  return (
    <Image
      source={{ uri: url }}
      accessibilityLabel={title}
      style={[local.photo, { aspectRatio: ratio }]}
      resizeMode="contain"
      onLoad={(e) => {
        const { width, height } = e.nativeEvent.source;
        if (width > 0 && height > 0) setRatio(Math.max(0.5, Math.min(2, width / height)));
      }}
      onError={() => setFailed(true)}
    />
  );
}

function OpenInBrowser({ url, title }: { url: string; title: string }) {
  const [error, setError] = useState<string | null>(null);
  return (
    <>
      <Button
        title={title}
        kind="secondary"
        onPress={() => {
          setError(null);
          Linking.openURL(url).catch(() => setError('No app on this phone can open it.'));
        }}
      />
      {error !== null && <ErrorText>{error}</ErrorText>}
    </>
  );
}

function Details({ memory }: { memory: Memory }) {
  return (
    <>
      <KeyValue label="Kind" value={kindLabel(memory) ?? memory.kind} />
      <KeyValue label="Date" value={formatRecordedDate(memory)} />
      {memory.duration_seconds !== undefined && (
        <KeyValue label="Duration" value={formatDuration(memory.duration_seconds)} />
      )}
      {memory.note ? <KeyValue label="Note" value={memory.note} /> : null}
      {memory.original_filename ? <KeyValue label="File" value={memory.original_filename} /> : null}
      <KeyValue label="Slug" value={memory.slug} />
      <KeyValue label="Backed up" value={memory.backed_up_at ?? 'not yet'} />
    </>
  );
}

export function PlayerScreen({ route, navigation }: ScreenProps<'Player'>) {
  const app = useAppState();
  const memory = app.memories.find((m) => m.id === route.params.memoryId);

  if (memory === undefined) {
    return (
      <Screen>
        <ErrorText>This memory is no longer in the list.</ErrorText>
        <Button title="Back" onPress={() => navigation.goBack()} />
      </Screen>
    );
  }

  const title = displayTitle(memory);
  const kind = playbackKind(memory);

  if (!isActive(memory)) {
    return (
      <Screen>
        <Heading>{title}</Heading>
        <Body>{memory.link_state.notice_text ?? 'This memory was removed and cannot be played.'}</Body>
        <Details memory={memory} />
      </Screen>
    );
  }
  if (kind === null) {
    return (
      <Screen>
        <Heading>{title}</Heading>
        <Body>Unsupported type: this app version cannot play it.</Body>
        <Details memory={memory} />
      </Screen>
    );
  }

  let url: string | null = null;
  let original: string | null = null;
  let problem: string | null = null;
  if (app.viewerBaseUrl === null || app.serverOrigin === null) {
    problem = 'The viewer address is not known yet. Go back and pull down to refresh.';
  } else {
    try {
      url = resolveViewerUrl(app.viewerBaseUrl, memory.paths.media, app.serverOrigin, URL_POLICY);
      original = resolveViewerUrl(app.viewerBaseUrl, memory.paths.original, app.serverOrigin, URL_POLICY);
    } catch (e) {
      problem = describeError(e);
    }
  }

  return (
    <Screen>
      <Heading>{title}</Heading>
      {problem !== null && <ErrorText>{problem}</ErrorText>}
      {url !== null && kind === 'video' && <VideoPlayback url={url} />}
      {url !== null && kind === 'audio' && <AudioPlayback url={url} />}
      {url !== null && kind === 'image' && <PhotoView url={url} title={title} />}
      {url !== null && kind === 'document' && <OpenInBrowser url={url} title="Open the document" />}
      {kind === 'download' && (
        <Body>This file is archived as it is. Phones and browsers may not show it here; download it to open it.</Body>
      )}
      {original !== null && (kind === 'image' || kind === 'document' || kind === 'download') && (
        <OpenInBrowser url={original} title="Download the original" />
      )}
      <Muted>Opens from the server&apos;s viewer address, like a printed code does.</Muted>
      <Details memory={memory} />
    </Screen>
  );
}

const local = StyleSheet.create({
  video: { width: '100%', aspectRatio: 16 / 9, backgroundColor: '#000' },
  audio: { gap: 12 },
  photo: { width: '100%', backgroundColor: '#111', borderRadius: 4 },
});
