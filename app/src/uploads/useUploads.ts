import { useFocusEffect } from '@react-navigation/native';
import { useCallback, useRef, useState } from 'react';

import QmemberUpload, { isUploadModuleAvailable, type UploadStatus } from '../../modules/qmember-upload';

/**
 * The native queue, polled once a second while the screen is focused. `onUploaded` runs when
 * an item newly reaches `uploaded`, so the library can be refreshed.
 */
export function useUploads(onUploaded?: () => void): { uploads: UploadStatus[]; reload: () => Promise<void> } {
  const [uploads, setUploads] = useState<UploadStatus[]>([]);
  const uploaded = useRef<Set<string> | null>(null);
  const onUploadedRef = useRef(onUploaded);
  onUploadedRef.current = onUploaded;

  const reload = useCallback(async () => {
    if (!isUploadModuleAvailable) return;
    try {
      const list = await QmemberUpload.listUploads();
      list.sort((a, b) => (a.createdAt < b.createdAt ? 1 : a.createdAt > b.createdAt ? -1 : 0));
      const done = new Set(list.filter((u) => u.state === 'uploaded').map((u) => u.id));
      if (uploaded.current !== null && [...done].some((id) => !uploaded.current!.has(id))) {
        onUploadedRef.current?.();
      }
      uploaded.current = done;
      setUploads(list);
    } catch {
      // The module is there but failed to answer: keep the last list.
    }
  }, []);

  useFocusEffect(
    useCallback(() => {
      void reload();
      const timer = setInterval(() => void reload(), 1000);
      return () => clearInterval(timer);
    }, [reload]),
  );

  return { uploads, reload };
}
