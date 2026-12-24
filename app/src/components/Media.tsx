// What a memory looks like without words: its picture, or a waveform or a small sheet of paper
// in its decade's colour. Lists only ever load the small pictures the server made (api.md §3.13).

import { memo } from 'react';
import { Image, StyleSheet, Text, View, type StyleProp, type ViewStyle } from 'react-native';
import Svg, { Path } from 'react-native-svg';

import { formatDuration, type Memory } from '../api';
import { seedOf } from '../model/card';
import { decadeOf } from '../model/time';
import { C, sans, serif, tintOf } from '../theme';
import { Icon } from './Icon';

/** A made-up waveform, always the same for one memory. */
export function wavePath(id: string, bars: number): string {
  let s = seedOf(id) * 7919 + 13;
  let d = '';
  for (let i = 0; i < bars; i++) {
    s = (s * 9301 + 49297) % 233280;
    const a = 2.5 + (s / 233280) * 14 * (0.4 + 0.6 * Math.sin(((i + 0.5) / bars) * Math.PI));
    d += `M${i * 5 + 3} ${(20 - a).toFixed(1)}v${(2 * a).toFixed(1)}`;
  }
  return d;
}

export const Wave = memo(function Wave({ id, bars, color, style }: { id: string; bars: number; color: string; style?: StyleProp<ViewStyle> }) {
  return (
    <View style={style}>
      <Svg width="100%" height="100%" viewBox={`0 0 ${bars * 5 + 1} 40`}>
        <Path d={wavePath(id, bars)} stroke={color} strokeWidth={2.6} strokeLinecap="round" fill="none" />
      </Svg>
    </View>
  );
});

function Paper({ color }: { color: string }) {
  return (
    <View style={styles.paper}>
      {[0.62, 0.8, 0.74, 0.8, 0.5].map((w, i) => <View key={i} style={{ height: 1.5, width: `${w * 100}%`, backgroundColor: color, opacity: 0.55 }} />)}
    </View>
  );
}

export type MediaSize = 'small' | 'medium' | 'large';

export const Media = memo(function Media({ memory, uri, size = 'small', words, badge = true }: {
  memory: Memory; uri: string | null; size?: MediaSize;
  /** Show the title where there is no picture (gallery). */
  words?: boolean; badge?: boolean;
}) {
  const t = tintOf(decadeOf(memory));
  const time = formatDuration(memory.duration_seconds);
  if (uri !== null && memory.poster) {
    return (
      <View style={[StyleSheet.absoluteFill, { backgroundColor: t.patch }]}>
        <Image source={{ uri }} style={StyleSheet.absoluteFill} resizeMode="cover" fadeDuration={120} />
        {memory.kind === 'video' && badge && (
          <View style={[styles.badge, { backgroundColor: 'rgba(40,26,33,0.72)' }]}>
            <Icon name="play" size={11} color="#fff8ef" />
            {time !== '' && <Text style={[sans(11.5, '600', 1.2), { color: '#fff8ef' }]}>{time}</Text>}
          </View>
        )}
      </View>
    );
  }
  const label = memory.kind === 'image' ? 'photo' : memory.kind === 'video' ? 'video' : memory.kind === 'audio' ? 'mic' : 'doc';
  return (
    <View style={[StyleSheet.absoluteFill, { backgroundColor: t.patch, padding: size === 'small' ? 8 : 10, paddingBottom: badge ? 24 : undefined }]}>
      {words && memory.title !== '' && <Text numberOfLines={3} style={[serif(14), { color: t.deep }]}>{memory.title}</Text>}
      <View style={{ flex: 1, minHeight: 0, alignItems: 'center', justifyContent: 'center' }}>
        {memory.kind === 'audio' ? <Wave id={memory.id} bars={size === 'small' ? 7 : size === 'medium' ? 12 : 14} color={t.deep} style={{ width: '88%', height: '80%', maxHeight: 64 }} />
          : memory.kind === 'document' ? <Paper color={t.deep} />
            : <Icon name={label} size={size === 'small' ? 22 : 34} color={t.deep} />}
      </View>
      {badge && (
        <View style={[styles.badge, { backgroundColor: 'rgba(255,251,246,0.78)' }]}>
          <Icon name={label} size={11} color={t.deep} />
          {time !== '' && <Text style={[sans(11.5, '600', 1.2), { color: t.deep }]}>{time}</Text>}
        </View>
      )}
    </View>
  );
});

/** A small square picture, for rows and strips. */
export function Thumb({ memory, uri, size = 62, radius = 13 }: { memory: Memory; uri: string | null; size?: number; radius?: number }) {
  return (
    <View style={{ width: size, height: size, borderRadius: radius, overflow: 'hidden' }}>
      <Media memory={memory} uri={uri} badge={size >= 56} />
    </View>
  );
}

const styles = StyleSheet.create({
  badge: { position: 'absolute', left: 5, bottom: 5, height: 19, paddingHorizontal: 6, borderRadius: 7, flexDirection: 'row', alignItems: 'center', gap: 3 },
  // By its height, so it never grows over a title above it.
  paper: { height: '88%', maxHeight: 120, aspectRatio: 0.75, backgroundColor: '#fffdf8', borderRadius: 2, transform: [{ rotate: '-3deg' }], elevation: 1, padding: '7%', justifyContent: 'space-evenly', borderWidth: StyleSheet.hairlineWidth, borderColor: C.line },
});
