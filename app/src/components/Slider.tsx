import { useMemo, useRef } from 'react';
import { PanResponder, View } from 'react-native';

import { C } from '../theme';

/** A plain slider from 0 to 1, in steps of 0.05 for a screen reader. */
export function Slider({ value, onChange, label, text }: { value: number; onChange: (v: number) => void; label: string; text: string }) {
  const width = useRef(1);
  const start = useRef(0);
  const live = useRef(onChange);
  live.current = onChange;
  const pan = useMemo(() => {
    const set = (x: number) => live.current(Math.max(0, Math.min(1, (x - 14) / Math.max(1, width.current - 28))));
    return PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onMoveShouldSetPanResponder: () => true,
      onPanResponderTerminationRequest: () => false,
      onPanResponderGrant: (e) => { start.current = e.nativeEvent.locationX; set(start.current); },
      onPanResponderMove: (_, g) => set(start.current + g.dx),
    });
  }, []);
  return (
    <View {...pan.panHandlers} onLayout={(e) => { width.current = e.nativeEvent.layout.width; }} style={{ height: 48, justifyContent: 'center' }}
      accessible accessibilityRole="adjustable" accessibilityLabel={label} accessibilityValue={{ text }} accessibilityActions={[{ name: 'increment' }, { name: 'decrement' }]}
      onAccessibilityAction={(e) => onChange(Math.max(0, Math.min(1, value + (e.nativeEvent.actionName === 'increment' ? 0.05 : -0.05))))}>
      <View pointerEvents="none" style={{ height: 6, borderRadius: 3, backgroundColor: C.soft, marginHorizontal: 14 }}>
        <View style={{ height: 6, borderRadius: 3, backgroundColor: C.plum, width: `${value * 100}%` }} />
        <View style={{ position: 'absolute', left: `${value * 100}%`, top: -11, marginLeft: -14, width: 28, height: 28, borderRadius: 10, backgroundColor: C.plum, borderWidth: 3, borderColor: C.card }} />
      </View>
    </View>
  );
}
