import { Image, View } from 'react-native';

import type { AiFace } from '../api';
import { faceCrop } from '../model/ai';
import { useArchive } from '../state/useArchive';
import { C, NEUTRAL } from '../theme';

/** A face, cut out of the still picture the server made. */
export function FaceThumb({ face, size, faded, ring }: { face: AiFace; size: number; faded?: boolean; ring?: boolean }) {
  const archive = useArchive();
  const memory = archive.byId.get(face.memory_id);
  if (!memory?.poster) return <View style={{ width: size, height: size, borderRadius: size * 0.24, backgroundColor: NEUTRAL.patch }} />;
  const at = faceCrop(face.box, memory.poster, size);
  // The small picture is enough unless it would be blown up.
  const small = 640 / Math.max(memory.poster.width, memory.poster.height);
  const uri = archive.url(memory, at.width / memory.poster.width <= small * 1.2 ? 'thumb' : 'poster');
  return (
    <View style={{ width: size, height: size, borderRadius: size * 0.24, overflow: 'hidden', backgroundColor: NEUTRAL.patch, opacity: faded ? 0.3 : 1 }}>
      {uri !== null && <Image source={{ uri }} resizeMode="stretch" fadeDuration={120} style={{ position: 'absolute', ...at }} />}
      {ring && <View pointerEvents="none" style={{ position: 'absolute', left: 0, right: 0, top: 0, bottom: 0, borderRadius: size * 0.24, borderWidth: 3, borderColor: C.plum }} />}
    </View>
  );
}
