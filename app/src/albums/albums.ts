// Album rules as the app shows them (api.md §3.10). The server decides; these only keep the
// app from offering what the server would refuse with 403.

import type { Album, Member, Memory } from '../api';

/** Rename, describe, share and take memories out: the album's owner or the archive's owner. */
export function canEditAlbum(album: Album, me: Member | null): boolean {
  if (me === null) return false;
  return me.role === 'owner' || album.owner === me.handle;
}

/** Whether `me` uploaded this memory (`uploaded_by` or `also_uploaded_by`). */
export function uploadedBy(memory: Memory, handle: string): boolean {
  return memory.uploaded_by === handle || (memory.also_uploaded_by ?? []).includes(handle);
}

/**
 * Put a memory in: whoever sees the album, for a memory they uploaded; the archive's owner,
 * for any memory. Nobody can pass on a memory that was only shared with them.
 */
export function canAddToAlbum(memory: Memory, me: Member | null): boolean {
  if (me === null) return false;
  return me.role === 'owner' || uploadedBy(memory, me.handle);
}

/** The memories `me` could put into this album, in the library's order. */
export function addableMemories(album: Album, memories: Memory[], me: Member | null): Memory[] {
  const inAlbum = new Set(album.memory_ids);
  return memories.filter((m) => !inAlbum.has(m.id) && m.link_state.state === 'active' && canAddToAlbum(m, me));
}

/** The album's memories that are in the local list, in the album's order. */
export function albumMemories(album: Album, memories: Memory[]): Memory[] {
  const byId = new Map(memories.map((m) => [m.id, m]));
  return album.memory_ids.flatMap((id) => {
    const m = byId.get(id);
    return m === undefined ? [] : [m];
  });
}

/** A handle as a person's name: the display name when the member list knows it. */
export function nameOf(handle: string, members: Member[], me: Member | null): string {
  if (me !== null && handle === me.handle) return 'you';
  return members.find((m) => m.handle === handle)?.display_name ?? handle;
}

/** Who uploaded a memory, as names: "Anna", "Anna and you". */
export function uploadersText(memory: Memory, members: Member[], me: Member | null): string {
  const names = [memory.uploaded_by, ...(memory.also_uploaded_by ?? [])].map((h) => nameOf(h, members, me));
  return names.length === 1 ? names[0] : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
}

/** Members an album can be shared with: not its owner, and not the archive's owner, who sees every album anyway. */
export function shareCandidates(album: Album, members: Member[]): Member[] {
  return members.filter((m) => m.handle !== album.owner && m.role !== 'owner');
}

/** "Shared with Anna and Ben", "Not shared", for the album list and the album screen. */
export function sharingText(album: Album, members: Member[], me: Member | null): string {
  if (album.shared_with.length === 0) return 'Not shared';
  const names = album.shared_with.map((h) => nameOf(h, members, me));
  const list = names.length === 1 ? names[0] : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
  return `Shared with ${list}`;
}

/** `shared_with` with `handle` switched on or off, sorted like the server keeps it. */
export function toggleShare(sharedWith: string[], handle: string, on: boolean): string[] {
  const set = new Set(sharedWith);
  if (on) set.add(handle);
  else set.delete(handle);
  return [...set].sort();
}

export const MAX_ALBUM_TITLE = 200;
export const MAX_ALBUM_DESCRIPTION = 4000;

/** A title the server accepts (1 to 200 characters after trimming), or null. */
export function cleanAlbumTitle(input: string): string | null {
  const t = input.trim();
  return t.length >= 1 && t.length <= MAX_ALBUM_TITLE ? t : null;
}
