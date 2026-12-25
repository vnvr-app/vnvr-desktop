// Reading a recorder's P2P QR code from a picture: a screenshot from the
// recorder's page or a photo of its label.

/**
 * The serial number in a recorder's P2P QR code. Dahua / KBVision put it in
 * several shapes: the bare serial, "SN:7J0A…", a URL with an sn= parameter,
 * or a small JSON/XML blob. null: not such a code.
 */
export function serialFromQr(text: string): string | null {
  const serial = /^[A-Z0-9]{8,32}$/;
  const raw = text.trim();
  if (!raw) return null;
  const up = raw.toUpperCase();
  if (serial.test(up)) return up;
  const q = /[?&#;,\s](?:SN|SERIAL|DEVSN|DEVICESN|DEVICEID|ID)=([A-Za-z0-9]{8,32})\b/i.exec(` ${raw}`);
  if (q) return q[1].toUpperCase();
  const k = /(?:S\/?N|SERIAL(?:\s*NO\.?|\s*NUMBER)?)["']?\s*[:=>]?\s*["']?([A-Za-z0-9]{8,32})/i.exec(raw);
  if (k) return k[1].toUpperCase();
  // Otherwise the one token that looks like a serial (several: not sure).
  const tokens = up.split(/[^A-Z0-9]+/).filter((s) => serial.test(s) && /\d/.test(s) && /[A-Z]/.test(s));
  return tokens.length === 1 ? tokens[0] : null;
}

/** What a QR code tells about a device. */
export interface QrDevice {
  serial?: string;
  /** An address, when the export was made for a device added by IP. */
  host?: string;
  username?: string;
  password?: string;
  /** The password is the safety code printed on the label. */
  safetyCode?: boolean;
  name?: string;
  /** Devices in the code beyond this one. */
  more?: number;
}

const SERIAL = /^[A-Z0-9]{8,32}$/;
const MAX_EXPORT = 256 * 1024;

/** The text of a phone app's "export device" code: base64 of gzipped JSON,
 *  a list of devices with their logins. null: not such a code. */
async function unpackExport(text: string): Promise<unknown> {
  const b64 = text.replace(/\s+/g, '');
  if (!b64.startsWith('H4sI') || b64.length > MAX_EXPORT) return null;
  try {
    const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
    const stream = new Response(bytes).body!.pipeThrough(new DecompressionStream('gzip'));
    const reader = stream.getReader();
    const utf8 = new TextDecoder();
    let json = '';
    let size = 0;
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.length;
      if (size > MAX_EXPORT) return null;
      json += utf8.decode(value as Uint8Array, { stream: true });
    }
    return JSON.parse(json + utf8.decode());
  } catch {
    return null;
  }
}

/** Reads a device export, a label's {SN:…,SC:…} or a bare serial. */
export async function deviceFromQr(text: string): Promise<QrDevice | null> {
  const packed = await unpackExport(text);
  if (packed !== null) {
    const list = (Array.isArray(packed) ? packed : [packed]).filter((d) => d && typeof d === 'object' && typeof d.ip === 'string');
    const d = list[0] as Record<string, unknown> | undefined;
    if (!d) return null;
    const at = String(d.ip).trim();
    const str = (v: unknown) => (typeof v === 'string' && v.length <= 128 ? v : undefined);
    const serial = SERIAL.test(at.toUpperCase()) && !at.includes('.') ? at.toUpperCase() : undefined;
    return { serial, host: serial ? undefined : at, username: str(d.userName), password: str(d.passWord), name: str(d.deviceName), more: list.length - 1 };
  }
  // A broken export is not a serial number.
  if (text.trim().startsWith('H4sI')) return null;
  const serial = serialFromQr(text);
  if (!serial) return null;
  const code = /[{,;]\s*SC\s*[:=]\s*"?([A-Za-z0-9]{4,32})/i.exec(text)?.[1];
  return code ? { serial, password: code, safetyCode: true } : { serial };
}

/** The text of the QR code in a picture, null when it has none. */
export async function qrFromImage(picture: Blob): Promise<string | null> {
  const { default: jsQR } = await import('jsqr');
  const bmp = await createImageBitmap(picture);
  try {
    const long = Math.max(bmp.width, bmp.height);
    // Large photos read better shrunk, small codes better as they are.
    for (const side of [Math.min(long, 2000), 1000, 600]) {
      const scale = Math.min(1, side / long);
      const canvas = document.createElement('canvas');
      canvas.width = Math.max(1, Math.round(bmp.width * scale));
      canvas.height = Math.max(1, Math.round(bmp.height * scale));
      const g = canvas.getContext('2d', { willReadFrequently: true });
      if (!g) return null;
      // Transparent pictures would otherwise read as black on black.
      g.fillStyle = '#fff';
      g.fillRect(0, 0, canvas.width, canvas.height);
      g.drawImage(bmp, 0, 0, canvas.width, canvas.height);
      const d = g.getImageData(0, 0, canvas.width, canvas.height);
      const found = jsQR(d.data, d.width, d.height);
      if (found) return found.data;
    }
    return null;
  } finally {
    bmp.close();
  }
}
