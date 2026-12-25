// Last-known thumbnails for the home page. Snapshots from the core are shrunk
// to a small JPEG and kept in localStorage, so the page shows the last picture
// at once and refreshes it in the background.

import type { CoreClient } from '../core/client.ts';

const PREFIX = 'vnvr.thumb.';
const WIDTH = 320;

export interface Thumb {
  url: string;
  /** Milliseconds since the epoch. */
  at: number;
}

export function loadThumb(key: string): Thumb | null {
  try {
    const raw = localStorage.getItem(PREFIX + key);
    return raw ? (JSON.parse(raw) as Thumb) : null;
  } catch {
    return null;
  }
}

function saveThumb(key: string, thumb: Thumb): void {
  try {
    localStorage.setItem(PREFIX + key, JSON.stringify(thumb));
  } catch {
    // Storage full: the page still shows the fresh picture this time.
  }
}

/** Removes thumbnails whose channel no longer exists. */
export function pruneThumbs(keep: ReadonlySet<string>): void {
  for (let i = localStorage.length - 1; i >= 0; i--) {
    const k = localStorage.key(i);
    if (k?.startsWith(PREFIX) && !keep.has(k.slice(PREFIX.length))) localStorage.removeItem(k);
  }
}

async function shrink(dataUrl: string): Promise<string> {
  const img = new Image();
  img.src = dataUrl;
  await img.decode();
  const scale = Math.min(1, WIDTH / img.naturalWidth);
  const c = document.createElement('canvas');
  c.width = Math.round(img.naturalWidth * scale);
  c.height = Math.round(img.naturalHeight * scale);
  c.getContext('2d')!.drawImage(img, 0, 0, c.width, c.height);
  return c.toDataURL('image/jpeg', 0.72);
}

/** Fetches a new snapshot, stores the small copy and returns it. */
export async function refreshThumb(core: CoreClient, key: string, deviceId: string, channel: number): Promise<Thumb> {
  const snap = await core.snapshot(deviceId, channel);
  const url = await shrink(`data:${snap.mime};base64,${snap.data}`);
  const thumb = { url, at: Date.now() };
  saveThumb(key, thumb);
  return thumb;
}

/**
 * Saves the frame a <video> is showing as the channel's last picture. Called
 * once when live video starts, so the picture is never older than the last
 * time someone watched the channel.
 */
export function saveThumbFromVideo(key: string, video: HTMLVideoElement): Thumb | null {
  const w = video.videoWidth;
  const h = video.videoHeight;
  if (!w || !h) return null;
  const c = document.createElement('canvas');
  c.width = Math.min(WIDTH, w);
  c.height = Math.round((h * c.width) / w);
  try {
    c.getContext('2d')!.drawImage(video, 0, 0, c.width, c.height);
    const thumb = { url: c.toDataURL('image/jpeg', 0.72), at: Date.now() };
    saveThumb(key, thumb);
    return thumb;
  } catch {
    return null;
  }
}
