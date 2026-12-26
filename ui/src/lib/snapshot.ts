// Pictures and clips the user saves. The core writes them to Pictures/VNVR
// and Movies/VNVR (Videos/VNVR on Windows) one file each;
// a toast names the file and offers to show it in its folder.

import { revealLabel } from './reveal.ts';
import { app } from './app.svelte.ts';
import { toast } from './toast.svelte.ts';
import { t } from './i18n.svelte.ts';
import { errorText } from './errors.ts';
import { revealPath } from '../core/index.ts';

const fileName = (p: string) => p.split(/[\\/]/).pop() ?? p;
const reveal = (path: string) => ({ label: revealLabel(), run: () => void revealPath(path).catch(() => undefined) });

/** Saves a JPEG/PNG given as base64 (no data: prefix). */
export async function savePicture(deviceId: string, channel: number, data: string): Promise<boolean> {
  try {
    const f = await app.core!.saveImage(deviceId, channel, data);
    toast(t('Picture saved: {name}', { name: fileName(f.path) }), { action: reveal(f.path) });
    return true;
  } catch (e) {
    toast(errorText(e), { kind: 'danger' });
    return false;
  }
}

/** Asks the device for a snapshot and saves it (when no video frame is on screen). */
export async function saveSnapshot(deviceId: string, channel: number): Promise<boolean> {
  try {
    const snap = await app.core!.snapshot(deviceId, channel);
    return await savePicture(deviceId, channel, snap.data);
  } catch (e) {
    toast(errorText(e), { kind: 'danger' });
    return false;
  }
}

export interface ClipHandle {
  id: string;
  /** When recording started (ms). */
  at: number;
}

/** Starts saving what a track carries; null (and a toast) on failure. */
export async function startClip(trackId: string): Promise<ClipHandle | null> {
  try {
    const c = await app.core!.clipStart(trackId);
    return { id: c.clipId, at: Date.now() };
  } catch (e) {
    toast(errorText(e), { kind: 'danger' });
    return null;
  }
}

export async function stopClip(clip: ClipHandle): Promise<void> {
  try {
    const r = await app.core!.clipStop(clip.id);
    const mb = r.bytes / 1e6;
    const size = mb >= 1 ? `${mb.toFixed(1)} MB` : `${Math.ceil(r.bytes / 1e3)} kB`;
    toast(t('Clip saved: {name} ({size})', { name: fileName(r.path), size }), { action: reveal(r.path) });
  } catch (e) {
    toast(errorText(e), { kind: 'danger' });
  }
}

/** mm:ss since `at`. */
export function elapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`;
}
