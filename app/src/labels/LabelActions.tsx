// Making a code, from anywhere in the app (ADR 0025): now, or later on the sheet. The sheets
// of this flow lie above whatever screen it was started from, so "Carry on" is where one was.

import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react';
import { ActivityIndicator, Pressable, Text, View } from 'react-native';

import QmemberUpload from '../../modules/qmember-upload';
import { ApiError, type LabelFormat, type Look, type Print, type SheetItem, type Target } from '../api';
import { Icon } from '../components/Icon';
import { describeError } from '../errorText';
import { addItems, EMPTY_SHEET, FORMATS, isOnSheet, keyOf, lastLook, pagesOf, perPage, roomText, setLook } from '../model/sheet';
import { useAppState } from '../state/AppState';
import { useArchive } from '../state/useArchive';
import { C, sans, serif } from '../theme';
import { Button, ErrorText, Field, LinkText, Muted, Sheet, useToast } from '../ui';
import { A4, StagedLabel } from './LabelView';
import { useRendered } from './useRendered';

export type GoTo = { screen: 'Sheet' } | { screen: 'Compose'; target: Target } | { screen: 'PrintOne'; target: Target } | { screen: 'Printed'; printId: string };

interface PrintJob {
  items: SheetItem[];
  format: LabelFormat;
  look: Look;
  fromSheet: boolean;
  /** After it was recorded. */
  done: (print: Print) => void;
}

interface Actions {
  /** "A QR code for this memory": print now, or add to the sheet. */
  makeCode(target: Target): void;
  addToSheet(items: SheetItem[], ownLook?: Look): void;
  print(job: PrintJob): void;
  /** Prints an earlier page once more; records nothing. */
  printAgain(print: Print): void;
}

const ActionsContext = createContext<Actions | null>(null);
export function useLabelActions(): Actions {
  const value = useContext(ActionsContext);
  if (value === null) throw new Error('useLabelActions must be used inside LabelActionsProvider');
  return value;
}

/** Shown wherever codes are made, while the server's address is one for testing. */
export function TestCodesNote() {
  const { health } = useAppState();
  if (health?.printing?.permanent !== false) return null;
  return <Muted center>For trying out only: this server has no permanent address yet, so don’t glue these codes in.</Muted>;
}

const count = (n: number) => `${n} ${n === 1 ? 'label' : 'labels'}`;
const upper = (s: string) => s[0].toUpperCase() + s.slice(1);

function CodeSheet({ target, onClose, go, add }: { target: Target; onClose: () => void; go: (to: GoTo) => void; add: (items: SheetItem[]) => void }) {
  const { sheet } = useAppState();
  const look = lastLook(sheet);
  const { labels, error, retry } = useRendered([{ target, format: sheet.paper, look }]);
  const on = isOnSheet(sheet, target);
  return (
    <Sheet onClose={onClose}>
      <Text style={[serif(23), { marginBottom: 12 }]} accessibilityRole="header">{target.scope === 'group' ? 'One QR code for the whole album' : 'A QR code for this memory'}</Text>
      <StagedLabel label={labels[0]} format={sheet.paper} maxWidth={300} maxHeight={250} error={error} retry={retry} />
      <LinkText title="Change how it looks" center onPress={() => go({ screen: 'Compose', target })} />
      <View style={{ flexDirection: 'row', gap: 8, marginBottom: 10 }}>
        <Button title="Print now" icon="print" kind="secondary" style={{ flex: 1 }} onPress={() => go({ screen: 'PrintOne', target })} />
        {on ? <Button title="On the sheet" icon="check" style={{ flex: 1 }} onPress={() => go({ screen: 'Sheet' })} />
          : <Button title="Add to sheet" icon="sheet" style={{ flex: 1 }} onPress={() => add([{ target }])} />}
      </View>
      <Muted center>{on ? 'It is waiting there with the others.' : sheet.items.length === 0 ? 'The sheet is still empty.' : `The sheet has ${count(sheet.items.length)}, ${roomText(sheet)}.`}</Muted>
      <TestCodesNote />
    </Sheet>
  );
}

function AddedSheet({ added, asked, ownLook, onClose, go }: { added: Target[]; asked: number; ownLook?: Look; onClose: () => void; go: (to: GoTo) => void }) {
  const { sheet, changeSheet } = useAppState();
  const look = sheet.look ?? lastLook(sheet);
  const page = pagesOf(sheet) - 1;
  const from = page * perPage(sheet.format);
  const { labels } = useRendered(sheet.items.slice(from, from + perPage(sheet.format)).map((i) => ({ target: i.target, title: i.title, line: i.line, format: sheet.format, look })));
  const keys = new Set(added.map(keyOf));
  const fresh = new Set(sheet.items.slice(from).flatMap((i, n) => (keys.has(keyOf(i.target)) ? [n] : [])));
  const other = ownLook !== undefined && JSON.stringify(ownLook) !== JSON.stringify(look);
  const already = asked - added.length;
  return (
    <Sheet onClose={onClose}>
      <View style={{ alignItems: 'center', gap: 6 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
          <Icon name="check" size={24} color={C.ok} />
          <Text style={serif(23)} accessibilityRole="header">{added.length === 0 ? 'Already on the sheet' : added.length === 1 ? 'Added to the sheet' : `${added.length} labels added`}</Text>
        </View>
        <View style={{ marginVertical: 8 }}><A4 labels={labels} format={sheet.format} width={178} fresh={fresh} /></View>
        <Text style={serif(20)}>{count(sheet.items.length)} on the sheet</Text>
        <Muted center>{upper(roomText(sheet))}{already > 0 && added.length > 0 ? `. ${already} ${already === 1 ? 'was' : 'were'} already on it` : ''}.</Muted>
        {other && <>
          <Muted center>All labels on a sheet look the same.</Muted>
          <LinkText title="Use your new look for all" center onPress={() => changeSheet((s) => setLook(s, ownLook))} />
        </>}
      </View>
      <View style={{ flexDirection: 'row', gap: 8, marginTop: 14 }}>
        <Button title="Carry on" kind="secondary" style={{ flex: 1 }} onPress={onClose} />
        <Button title="Go to the sheet" style={{ flex: 1 }} onPress={() => go({ screen: 'Sheet' })} />
      </View>
    </Sheet>
  );
}

function ForWhat({ job, slugs, onClose }: { job: PrintJob; slugs: string[]; onClose: () => void }) {
  const app = useAppState();
  const archive = useArchive();
  const [note, setNote] = useState('');
  const [shelfId, setShelfId] = useState<string | null>(null);
  const [name, setName] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const n = job.items.length;
  const given = [...new Set(job.items.flatMap((i) => (i.shelf_id ? [i.shelf_id] : [])))];
  const open = job.items.filter((i) => !i.shelf_id).length;

  async function keep() {
    if (app.client === null) return;
    setBusy(true);
    setError(null);
    try {
      const print = await app.client.recordPrint({ items: job.items, format: job.format, look: job.look, slugs, ...(note.trim() ? { note: note.trim() } : {}), ...(shelfId ? { shelf_id: shelfId } : {}) });
      app.applyPrint(print);
      if (job.fromSheet) app.changeSheet((s) => ({ ...EMPTY_SHEET, format: s.format, paper: s.paper, last_look: s.last_look }));
      onClose();
      job.done(print);
      void app.refresh().catch(() => undefined);
    } catch (e) {
      setError(e instanceof ApiError && e.code === 'conflict'
        ? 'Somebody changed a date in the meantime, so a printed code no longer fits. Please print again.'
        : describeError(e));
    } finally {
      setBusy(false);
    }
  }

  async function newShelf() {
    if (app.client === null || !name?.trim()) return;
    try {
      const album = await app.client.createAlbum({ title: name.trim(), shelf: true });
      app.applyAlbum(album);
      setShelfId(album.id);
      setName(null);
    } catch (e) {
      setError(describeError(e));
    }
  }

  return (
    // Leaving it is an answer too: they were printed, without a note.
    <Sheet onClose={() => { if (!busy) void keep(); }}>
      <View style={{ gap: 10 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
          <Icon name="print" size={20} color={C.ok} />
          <Text style={[sans(14.5, '600'), { color: C.ok }]}>{n === 1 ? 'One label is printing' : `${n} labels are printing`}</Text>
        </View>
        <Text style={serif(23)} accessibilityRole="header">{n === 1 ? 'What is it for?' : 'What are they for?'}</Text>
        <Muted>Only if you like. It is shown with the {n === 1 ? 'memory' : 'memories'}, as a reminder.</Muted>
        <Field label="A note" value={note} onChangeText={setNote} placeholder="The last pages, next to the wedding" maxLength={500} />
        {given.length > 0 && <Muted>{n - open} of them {n - open === 1 ? 'is' : 'are'} for {given.map((g) => `“${archive.albumById.get(g)?.title ?? 'an album'}”`).join(' and ')}.</Muted>}
        {open > 0 && archive.has('shelves') && (
          <>
            <Text style={[sans(13, '700'), { color: C.ink2 }]}>{given.length > 0 ? 'And the others?' : 'For an album on your shelf?'}</Text>
            {name !== null ? (
              <View style={{ gap: 8 }}>
                <Field label="Its name" value={name} onChangeText={setName} autoFocus maxLength={200} />
                <Button title="Make it" small disabled={!name.trim()} onPress={() => void newShelf()} />
              </View>
            ) : (
              <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 8 }}>
                {archive.shelf.map((a) => {
                  const on = shelfId === a.id;
                  return (
                    <Pressable key={a.id} accessibilityRole="radio" accessibilityState={{ selected: on }} onPress={() => setShelfId(on ? null : a.id)}
                      style={{ minHeight: 44, flexDirection: 'row', alignItems: 'center', gap: 6, paddingHorizontal: 12, borderRadius: 13, borderWidth: 1.5, borderColor: on ? C.plum : C.line, backgroundColor: on ? C.soft : undefined }}>
                      <Icon name={on ? 'check' : 'shelf'} size={18} />
                      <Text style={sans(14.5, '600')}>{a.title}</Text>
                    </Pressable>
                  );
                })}
                <Button title="New" icon="plus" small kind="line" onPress={() => setName('')} />
              </View>
            )}
          </>
        )}
        {error !== null && <ErrorText>{error}</ErrorText>}
        <Button title={note.trim() || shelfId ? 'Keep that' : 'No note, that’s fine'} busy={busy} onPress={() => void keep()} />
        <LinkText title={n === 1 ? 'It didn’t print' : 'They didn’t print'} center onPress={() => { if (!busy) onClose(); }} />
      </View>
    </Sheet>
  );
}

export function LabelActionsProvider({ children, goTo }: { children: ReactNode; goTo: (to: GoTo) => void }) {
  const { client, sheet, changeSheet } = useAppState();
  const toast = useToast();
  const [code, setCode] = useState<Target | null>(null);
  const [added, setAdded] = useState<{ added: Target[]; asked: number; ownLook?: Look } | null>(null);
  const [preparing, setPreparing] = useState(false);
  const [printed, setPrinted] = useState<{ job: PrintJob; slugs: string[] } | null>(null);
  const [problem, setProblem] = useState<string | null>(null);

  const go = useCallback((to: GoTo) => {
    setCode(null);
    setAdded(null);
    goTo(to);
  }, [goTo]);

  const addToSheet = useCallback((items: SheetItem[], ownLook?: Look) => {
    const result = addItems(sheet, items);
    changeSheet(() => result.sheet);
    setCode(null);
    setAdded({ added: result.added, asked: items.length, ownLook });
  }, [sheet, changeSheet]);

  /** The page to Android's dialog. True when it was accepted. */
  const hand = useCallback(async (html: string, format: LabelFormat): Promise<boolean> => {
    const f = FORMATS[format];
    const a4 = f.columns > 1;
    const result = await QmemberUpload.printHtml({ html, jobName: 'Qmember labels', widthMm: a4 ? 210 : f.width, heightMm: a4 ? 297 : f.height });
    if (result === 'failed') setProblem('The phone could not print that. Is a printer set up?');
    return result === 'accepted';
  }, []);

  const explain = (e: unknown) => {
    if (e instanceof ApiError && e.code === 'not_backed_up') return 'Codes can be printed once these memories are safely backed up away from home. The labels stay on the sheet.';
    if (e instanceof ApiError && e.code === 'unsafe_label') return 'One of the labels could not be scanned reliably. Choose another look or a larger label.';
    const code_ = typeof e === 'object' && e !== null ? (e as { code?: unknown }).code : undefined;
    return typeof code_ === 'string' && code_.startsWith('ERR_') ? 'This phone could not open the print dialog.' : describeError(e);
  };

  const print = useCallback((job: PrintJob) => {
    if (client === null) return;
    setPreparing(true);
    client.renderPrint({ items: job.items, format: job.format, look: job.look })
      .then(async (page) => { if (await hand(page.html, job.format)) setPrinted({ job, slugs: page.slugs }); })
      .catch((e: unknown) => setProblem(explain(e)))
      .finally(() => setPreparing(false));
  }, [client, hand]);

  const printAgain = useCallback((p: Print) => {
    if (client === null) return;
    setPreparing(true);
    client.printHtml(p.id)
      .then(async (html) => { if (await hand(html, p.format)) toast('The same labels are printing again'); })
      .catch((e: unknown) => setProblem(explain(e)))
      .finally(() => setPreparing(false));
  }, [client, hand, toast]);

  const value = useMemo<Actions>(() => ({ makeCode: setCode, addToSheet, print, printAgain }), [addToSheet, print, printAgain]);
  return (
    <ActionsContext.Provider value={value}>
      {children}
      {code && <CodeSheet target={code} onClose={() => setCode(null)} go={go} add={addToSheet} />}
      {added && <AddedSheet {...added} onClose={() => setAdded(null)} go={go} />}
      {printed && <ForWhat {...printed} onClose={() => setPrinted(null)} />}
      {preparing && printed === null && problem === null && (
        <View pointerEvents="none" style={{ position: 'absolute', left: 0, right: 0, bottom: 120, alignItems: 'center' }}>
          <View style={{ flexDirection: 'row', gap: 10, alignItems: 'center', backgroundColor: C.ink, borderRadius: 14, paddingHorizontal: 18, paddingVertical: 12 }}>
            <ActivityIndicator color="#fff8ef" /><Text style={[sans(14.5, '600'), { color: '#fff8ef' }]}>Getting the page ready</Text>
          </View>
        </View>
      )}
      {problem !== null && (
        <Sheet onClose={() => setProblem(null)}>
          <Text style={[serif(23), { marginBottom: 8 }]}>Not printed</Text>
          <Text style={[sans(15.5), { marginBottom: 16 }]}>{problem}</Text>
          <Button title="All right" onPress={() => setProblem(null)} />
        </Sheet>
      )}
    </ActionsContext.Provider>
  );
}
