// A label as large as it will be on paper. Some phones report a rounded screen density, so a
// one-euro coin (23.25 mm) corrects it once.

import * as SecureStore from 'expo-secure-store';
import { useEffect, useState } from 'react';
import { Modal, ScrollView, useWindowDimensions, View } from 'react-native';

import QmemberUpload from '../../modules/qmember-upload';
import type { LabelFormat, RenderedLabel } from '../api';
import { Slider } from '../components/Slider';
import { FORMATS } from '../model/sheet';
import { C } from '../theme';
import { Button, Dock, Muted, TopBar } from '../ui';
import { LabelView } from './LabelView';

const KEY = 'qmember.pointsPerMm';
const COIN = 23.25;
const MIN = 5;
const MAX = 8;
/** Android's baseline density: 160 points per inch. */
const NOMINAL = 160 / 25.4;

export function RealSize({ label, format, onClose }: { label: RenderedLabel | null; format: LabelFormat; onClose: () => void }) {
  const window = useWindowDimensions();
  const [scale, setScale] = useState(NOMINAL);
  const [coin, setCoin] = useState(false);
  const f = FORMATS[format];
  useEffect(() => {
    void (async () => {
      const own = Number(await SecureStore.getItemAsync(KEY).catch(() => null));
      if (own >= MIN && own <= MAX) return setScale(own);
      const reported = await QmemberUpload.pointsPerMm().catch(() => NOMINAL);
      if (reported >= MIN && reported <= MAX) setScale(reported);
    })();
  }, []);
  const wide = f.width * scale > window.width - 16;
  return (
    <Modal statusBarTranslucent navigationBarTranslucent animationType="fade" onRequestClose={() => (coin ? setCoin(false) : onClose())}>
      <View style={{ flex: 1, backgroundColor: C.labelBack }}>
        <TopBar title="Real size" ground={C.labelBack} onBack={() => (coin ? setCoin(false) : onClose())} />
        {coin ? (
          <View style={{ flex: 1, alignItems: 'center', justifyContent: 'center', gap: 28, paddingHorizontal: 24 }}>
            <View style={{ width: COIN * scale, height: COIN * scale, borderRadius: COIN * scale, backgroundColor: '#fff', borderWidth: 2, borderColor: C.plum }} />
            <Muted center>Hold a one-euro coin against the circle. Make them the same size.</Muted>
            <View style={{ alignSelf: 'stretch' }}><Slider label="Size of the circle" text={`${(COIN * scale).toFixed(0)}`} value={(scale - MIN) / (MAX - MIN)} onChange={(v) => setScale(MIN + v * (MAX - MIN))} /></View>
          </View>
        ) : (
          // A label wider than the screen can be moved around; it is never made smaller.
          <ScrollView horizontal contentContainerStyle={{ flexGrow: 1 }}>
            <ScrollView contentContainerStyle={{ flexGrow: 1, alignItems: 'center', justifyContent: 'center', padding: wide ? 8 : 0 }}>
              <View style={{ elevation: 4, backgroundColor: '#fff' }}><LabelView label={label} format={format} scale={scale} /></View>
            </ScrollView>
          </ScrollView>
        )}
        <Dock column>
          {coin ? <Button title="They match" onPress={() => { void SecureStore.setItemAsync(KEY, String(scale)).catch(() => undefined); setCoin(false); }} /> : (
            <>
              <Muted center>{wide ? `${Math.round(f.width)} mm is wider than this phone. Slide it around.` : `${Math.round(f.width)} × ${Math.round(f.height)} mm, as it will be on paper.`}</Muted>
              <Button title="Not quite right? Check with a coin" kind="secondary" onPress={() => setCoin(true)} />
            </>
          )}
        </Dock>
      </View>
    </Modal>
  );
}
