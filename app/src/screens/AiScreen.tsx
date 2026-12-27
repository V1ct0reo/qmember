// What the server may recognise: the switches, the models, and how far they are (ADR 0027).

import { useState } from 'react';
import { Text, View } from 'react-native';

import { useAiStatus } from '../ai/useAi';
import type { AiModel, AiStatus, AiTask } from '../api';
import { cardFor, modelsOf, progress, TASKS, timeText, withTask } from '../model/ai';
import type { ScreenProps } from '../navigation';
import { C, sans, serif } from '../theme';
import { Body, Button, Caption, ErrorText, Muted, Row, Screen, Segments, Sheet, Toggle, TopBar } from '../ui';

export function AiScreen({ navigation }: ScreenProps<'Ai'>) {
  const { status, error, busy, save, setMyFaces } = useAiStatus();
  const [choosing, setChoosing] = useState<AiTask | null>(null);

  return (
    <View style={{ flex: 1 }}>
      <TopBar title="What the server recognises" onBack={() => navigation.goBack()} />
      <Screen>
        {status === null ? (error === null ? <Muted>Asking the server…</Muted> : <ErrorText>{error}</ErrorText>) : (
          <>
            <Machine status={status} />
            {error !== null && <ErrorText>{error}</ErrorText>}
            <View>
              {TASKS.map((t) => {
                const s = status.settings[t.task];
                const model = status.models.find((m) => m.id === s.model);
                return (
                  <View key={t.task}>
                    {status.may_change
                      ? <Toggle title={t.title} sub={t.sub} value={s.on} onChange={(on) => { if (!busy) void save(withTask(status.settings, t.task, { on })); }} />
                      : <Row title={t.title} sub={t.sub} note={s.on ? 'On' : 'Off'} />}
                    {s.on && t.task === 'faces' && (
                      <Toggle title="In what I added" sub="Only you decide this. Off also deletes the faces found so far." value={status.my_faces} onChange={(on) => { if (!busy) void setMyFaces(on); }} />
                    )}
                    {s.on && status.reachable && (
                      <Row title={model?.name ?? s.model} sub={s.compare.length > 0 ? `Compared with ${s.compare.map((id) => status.models.find((m) => m.id === id)?.name ?? id).join(', ')}` : 'The model in use'}
                        chevron onPress={() => setChoosing(t.task)} />
                    )}
                  </View>
                );
              })}
            </View>
            {status.settings.describe.on && status.may_change && (
              <View style={{ gap: 6 }}>
                <Caption>Titles are drafted in</Caption>
                <Segments label="Titles are drafted in" value={status.settings.language} onChange={(language) => void save({ ...status.settings, language })} options={[{ value: 'en', label: 'English' }, { value: 'de', label: 'German' }]} />
              </View>
            )}
            {!status.may_change && <Muted>The archive’s owner decides what is switched on.</Muted>}
            {status.settings.faces.on && <Button kind="secondary" icon="people" title="People" onPress={() => navigation.navigate('People')} />}
            <Button icon="look" title="Compare models" onPress={() => navigation.navigate('AiCompare', undefined)} />
            <Muted>All of it runs on your own machines. No picture leaves them, and nothing a model proposes is saved until somebody accepts it.</Muted>
          </>
        )}
      </Screen>
      {choosing !== null && status !== null && (
        <ModelSheet task={choosing} status={status} busy={busy} onClose={() => setChoosing(null)} onSave={(s) => void save(s)} />
      )}
    </View>
  );
}

function Machine({ status }: { status: AiStatus }) {
  if (!status.reachable) {
    return <ErrorText>The processing service is off right now. What it found before can still be used; nothing new is added.</ErrorText>;
  }
  const p = progress(status);
  return (
    <View style={{ gap: 4 }}>
      <Body>{status.gpu ? `Runs on ${status.gpu.name} with ${Math.round(status.gpu.total_mb / 1024)} GB.` : 'Runs without a graphics card, so it takes longer.'}</Body>
      {p.total > 0 && (
        <>
          <Muted>{p.done < p.total ? `Looking at the pictures: ${p.done} of ${p.total}` : 'Has looked at every picture.'}</Muted>
          <View style={{ height: 6, borderRadius: 3, backgroundColor: C.soft }}><View style={{ height: 6, borderRadius: 3, backgroundColor: C.ok, width: `${(p.done / p.total) * 100}%` }} /></View>
        </>
      )}
    </View>
  );
}

function ModelSheet({ task, status, busy, onClose, onSave }: { task: AiTask; status: AiStatus; busy: boolean; onClose: () => void; onSave: (s: AiStatus['settings']) => void }) {
  const s = status.settings[task];
  const background = task !== 'describe';
  const facts = (m: AiModel) => [
    `fits a ${cardFor(m.needs_gb)} GB card`,
    m.median_ms > 0 ? `${timeText(m.median_ms)} per picture here` : '',
    m.licence,
  ].filter(Boolean).join(' · ');
  const pictures = task === 'faces' ? status.face_pictures : status.pictures;
  return (
    <Sheet onClose={onClose}>
      <Text style={[serif(23), { marginBottom: 6 }]} accessibilityRole="header">{TASKS.find((t) => t.task === task)!.title}</Text>
      {modelsOf(status, task).map((m) => {
        const used = m.id === s.model;
        const compared = s.compare.includes(m.id);
        return (
          <View key={m.id} style={{ paddingVertical: 10, borderBottomWidth: 1, borderBottomColor: C.line, gap: 4 }}>
            <Text style={sans(16, '700')}>{m.name}</Text>
            <Muted>{m.note}</Muted>
            <Text style={[sans(13), { color: C.ink2 }]}>{facts(m)}</Text>
            {background && (used || compared) && m.installed && <Text style={[sans(13), { color: C.ink2 }]}>{`${m.done} of ${pictures} pictures${m.failed > 0 ? `, ${m.failed} it can’t read` : ''}`}</Text>}
            {!m.installed ? <Text style={[sans(13, '600'), { color: C.alert }]}>Not downloaded on the server</Text> : status.may_change && (
              <View style={{ flexDirection: 'row', gap: 8, marginTop: 4 }}>
                {used ? <Button small kind="line" icon="check" title="In use" disabled onPress={() => undefined} /> : <Button small kind="secondary" title="Use" disabled={busy} onPress={() => onSave(withTask(status.settings, task, { model: m.id }))} label={`Use ${m.name}`} />}
                {background && !used && (
                  <Button small kind={compared ? 'line' : 'secondary'} icon={compared ? 'check' : undefined} title={compared ? 'Compared' : 'Compare'} disabled={busy} label={compared ? `Stop comparing ${m.name}` : `Compare ${m.name}`}
                    onPress={() => onSave(withTask(status.settings, task, { compare: compared ? s.compare.filter((id) => id !== m.id) : [...s.compare, m.id] }))} />
                )}
              </View>
            )}
          </View>
        );
      })}
      {background && <View style={{ paddingTop: 12 }}><Muted>Compared models look at every picture too. You see the difference under “Compare models”.</Muted></View>}
    </Sheet>
  );
}
