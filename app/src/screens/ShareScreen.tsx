// Something another app shared into Qmember: one tap says where it goes, and one is back where one
// came from (ADR 0026 §7). It works without the server: the queue waits, a new album too.

import { useCallback, useEffect, useRef, useState } from 'react';
import { ActivityIndicator, BackHandler, Image, StyleSheet, Text, ToastAndroid, View } from 'react-native';

import QmemberUpload, { type SharedContent } from '../../modules/qmember-upload';
import { cleanAlbumTitle, MAX_ALBUM_TITLE } from '../albums/albums';
import { Icon } from '../components/Icon';
import type { IconName } from '../components/iconPaths';
import { describeError } from '../errorText';
import type { ScreenProps } from '../navigation';
import { parseTargets, targetsOf, type ShareTargets } from '../share/targets';
import { countText, firstTitle, keptText, lossText } from '../share/words';
import { useAppState } from '../state/AppState';
import { C, NEUTRAL, sans, serif } from '../theme';
import { enqueue } from '../uploads/useAdd';
import { Button, ErrorText, Field, IconButton, Muted, Row, Screen, TopBar } from '../ui';

const SHOWN = 8;

/** Those that wait in the queue stay. */
const drop = (uris: string[]) => { if (uris.length > 0) void QmemberUpload.dropShared(uris).catch(() => undefined); };

export function ShareScreen(props: ScreenProps<'Share'>) {
  // The next share starts afresh.
  return <Shared key={props.route.params.share} {...props} />;
}

function Shared({ navigation }: ScreenProps<'Share'>) {
  const app = useAppState();
  const [content, setContent] = useState<SharedContent | null>(null);
  const [kept, setKept] = useState<ShareTargets | null>(null);
  const [title, setTitle] = useState('');
  const [name, setName] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  /** The copies on this phone that nobody has taken over yet. */
  const loose = useRef<string[]>([]);
  /** They are being put into the queue: until that is done nothing is deleted and nobody leaves. */
  const saving = useRef(false);
  const left = useRef(false);

  useEffect(() => {
    let gone = false;
    left.current = false;
    QmemberUpload.takeShared().then(
      (c) => {
        const got = c ?? { files: [], subject: null, text: null, unreadable: 0, tooMany: 0, noSpace: false };
        const uris = got.files.map((f) => f.uri);
        if (gone) return drop(uris);
        loose.current = uris;
        setContent(got);
        setTitle(firstTitle(got));
      },
      () => { if (!gone) setContent({ files: [], subject: null, text: null, unreadable: 1, tooMany: 0, noSpace: false }); },
    );
    return () => {
      gone = true;
      left.current = true;
      void QmemberUpload.stopTaking().catch(() => undefined);
      if (!saving.current) drop(loose.current);
    };
  }, []);

  // The albums: as they are now if the server answers, else as they were last time.
  const { refresh, health, pairing } = app;
  useEffect(() => {
    void QmemberUpload.loadShareTargets().then((raw) => setKept(parseTargets(raw)), () => undefined);
    void refresh().catch(() => undefined);
  }, [refresh]);
  const fresh = health !== null && app.member !== null ? targetsOf(health.features, app.albums) : null;
  const targets = fresh ?? kept;

  const leave = useCallback((back: boolean) => {
    if (navigation.canGoBack()) navigation.goBack();
    else navigation.reset({ index: 0, routes: [{ name: 'Home' }] });
    if (back) void QmemberUpload.leaveApp().catch(() => undefined);
  }, [navigation]);
  const close = useCallback(() => { if (!saving.current) leave(true); }, [leave]);
  useEffect(() => {
    const sub = BackHandler.addEventListener('hardwareBackPress', () => { close(); return true; });
    return () => sub.remove();
  }, [close]);

  const files = content?.files ?? [];
  const loss = content && lossText(content);

  async function keep(album: { id: string; title: string } | 'new' | null) {
    if (saving.current || files.length === 0) return;
    saving.current = true;
    setBusy(true);
    setError(null);
    try {
      let albumId = album === null || album === 'new' ? undefined : album.id;
      let albumTitle = album === null || album === 'new' ? null : album.title;
      let newAlbum: { id: string; title: string } | undefined;
      if (album === 'new') {
        albumTitle = cleanAlbumTitle(name ?? '');
        if (albumTitle === null) return;
        if (targets?.albumIds) newAlbum = { id: await QmemberUpload.newId(), title: albumTitle };
        else if (app.client !== null) albumId = (await app.client.createAlbum({ title: albumTitle })).id;
      }
      const words = files.length === 1 ? title.trim() : '';
      await enqueue(files, albumId, { ...(newAlbum ? { newAlbum } : {}), ...(words ? { title: words } : {}) });
      loose.current = []; // the queue has them now
      ToastAndroid.show(keptText(files, albumTitle), ToastAndroid.LONG);
      // Another share may have come up meanwhile.
      if (!left.current) leave(true);
    } catch (e) {
      setError(describeError(e));
    } finally {
      saving.current = false;
      if (left.current) drop(loose.current);
      setBusy(false);
    }
  }

  const box = (icon: IconName) => <View style={styles.box}><Icon name={icon} /></View>;
  const bar = <TopBar title="Keep in Qmember"><IconButton name="x" label="Don’t keep it" disabled={busy} onPress={close} /></TopBar>;

  if (app.loading || content === null) {
    return (
      <View style={styles.page}>{bar}
        <View style={styles.middle}><ActivityIndicator color={C.plum} /><Muted center>Taking it over…</Muted></View>
      </View>
    );
  }
  if (pairing === null) {
    return (
      <View style={styles.page}>{bar}
        <Screen>
          <Text style={serif(26)} accessibilityRole="header">Not connected yet</Text>
          <Muted>This phone isn’t connected to a Qmember server. Connect it first, then share this again.</Muted>
          <Button title="Connect this phone" onPress={() => navigation.replace(app.serverOrigin === null ? 'Server' : 'Pair')} />
        </Screen>
      </View>
    );
  }
  if (files.length === 0) {
    return (
      <View style={styles.page}>{bar}
        <Screen>
          <ErrorText>{loss}</ErrorText>
          <Button title="Back" kind="secondary" onPress={() => leave(true)} />
        </Screen>
      </View>
    );
  }

  return (
    <View style={styles.page}>{bar}
      <Screen>
        <Text style={serif(26)} accessibilityRole="header">{countText(files.map((f) => f.mimeType))}</Text>
        <View style={styles.previews}>
          {files.slice(0, files.length > SHOWN ? SHOWN - 1 : SHOWN).map((f) => (
            <View key={f.uri} style={styles.preview} accessible accessibilityLabel={f.displayName ?? 'File'}>
              {f.mimeType?.startsWith('image/')
                ? <Image source={{ uri: f.uri }} style={StyleSheet.absoluteFill} resizeMode="cover" resizeMethod="resize" />
                : <Icon name={f.mimeType?.startsWith('video/') ? 'video' : f.mimeType?.startsWith('audio/') ? 'mic' : 'doc'} size={26} color={C.ink2} />}
            </View>
          ))}
          {files.length > SHOWN && <View style={styles.preview}><Text style={sans(16, '700')}>+{files.length - SHOWN + 1}</Text></View>}
        </View>
        {loss !== null && <ErrorText>{loss}</ErrorText>}
        {error !== null && <ErrorText>{error}</ErrorText>}
        {files.length === 1 && <Field label="What is it?" value={title} onChangeText={setTitle} maxLength={200} placeholder="A few words, or later" />}
        {name !== null ? (
          <View style={{ gap: 12 }}>
            <Field label="Name of the new album" value={name} onChangeText={setName} autoFocus maxLength={MAX_ALBUM_TITLE} onSubmitEditing={() => void keep('new')} />
            <Button title="Make it and put this in" busy={busy} disabled={cleanAlbumTitle(name) === null} onPress={() => void keep('new')} />
            <Button title="Somewhere else" kind="secondary" disabled={busy} onPress={() => setName(null)} />
          </View>
        ) : (
          <View style={styles.rows}>
            <Row title="Memories" sub="Without an album" left={box('lib')} chevron last={!targets?.albums} onPress={busy ? undefined : () => void keep(null)} />
            {targets?.albums && <Row title="A new album" left={box('plus')} chevron last={targets.list.length === 0} onPress={busy ? undefined : () => setName('')} />}
            {targets?.albums && targets.list.map((a, i) => (
              <Row key={a.id} title={a.title} sub={a.shelf ? 'On the shelf' : undefined} left={box(a.shelf ? 'shelf' : 'album')} chevron last={i === targets.list.length - 1} onPress={busy ? undefined : () => void keep(a)} />
            ))}
          </View>
        )}
        <Muted>It is copied home over Wi-Fi, also when Qmember is closed.</Muted>
      </Screen>
    </View>
  );
}

const styles = StyleSheet.create({
  page: { flex: 1, backgroundColor: NEUTRAL.wash },
  middle: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: 12 },
  previews: { flexDirection: 'row', flexWrap: 'wrap', gap: 6 },
  preview: { width: 74, height: 74, borderRadius: 12, overflow: 'hidden', backgroundColor: C.soft, alignItems: 'center', justifyContent: 'center' },
  rows: { backgroundColor: C.card, borderRadius: 18, borderWidth: 1, borderColor: C.line, paddingHorizontal: 14 },
  box: { width: 46, height: 46, borderRadius: 11, backgroundColor: C.soft, alignItems: 'center', justifyContent: 'center' },
});
