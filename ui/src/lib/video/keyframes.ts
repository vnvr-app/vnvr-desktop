// Where a picture can start, read from the fMP4 fragments of a live stream.
// Media removed from a SourceBuffer goes up to the next keyframe, so removing
// without knowing them can take away the very second being played: cameras may
// send a keyframe only every 10 to 25 seconds.

export interface Box {
  type: string;
  at: number;
  end: number;
}

export function boxes(v: DataView, start: number, end: number): Box[] {
  const out: Box[] = [];
  for (let i = start; i + 8 <= end; ) {
    const size = v.getUint32(i);
    if (size < 8 || i + size > end) break;
    out.push({ type: String.fromCharCode(v.getUint8(i + 4), v.getUint8(i + 5), v.getUint8(i + 6), v.getUint8(i + 7)), at: i, end: i + size });
    i += size;
  }
  return out;
}

export const inside = (v: DataView, b: Box | undefined, type: string, skip = 8): Box[] =>
  b ? boxes(v, b.at + skip, b.end).filter((x) => x.type === type) : [];

/** The video track of a moov box. */
export function videoTrack(v: DataView, moov: Box): { id: number; mdia: Box; scale: number } | null {
  for (const trak of inside(v, moov, 'trak')) {
    const tkhd = inside(v, trak, 'tkhd')[0];
    const mdia = inside(v, trak, 'mdia')[0];
    const hdlr = inside(v, mdia, 'hdlr')[0];
    const mdhd = inside(v, mdia, 'mdhd')[0];
    if (!tkhd || !hdlr || !mdhd || v.getUint32(hdlr.at + 16) !== 0x76696465 /* vide */) continue;
    return {
      id: v.getUint32(tkhd.at + (v.getUint8(tkhd.at + 8) === 1 ? 28 : 20)),
      mdia,
      scale: v.getUint32(mdhd.at + (v.getUint8(mdhd.at + 8) === 1 ? 28 : 20)),
    };
  }
  return null;
}

/** sample_is_non_sync_sample in a sample's flags. */
const NON_SYNC = 0x10000;

export class Keyframes {
  private track = 0;
  private scale = 0;
  private times: number[] = [];
  /** Seconds between the last two keyframes (0: fewer than two seen). */
  gap = 0;

  /** Reads one message of the stream: the init segment or media fragments. */
  read(data: ArrayBuffer): void {
    const v = new DataView(data);
    for (const b of boxes(v, 0, v.byteLength)) {
      if (b.type === 'moov') this.init(v, b);
      else if (b.type === 'moof' && this.scale) for (const traf of inside(v, b, 'traf')) this.fragment(v, traf);
    }
  }

  private init(v: DataView, moov: Box): void {
    this.times = [];
    const found = videoTrack(v, moov);
    this.track = found?.id ?? 0;
    this.scale = found?.scale ?? 0;
  }

  private fragment(v: DataView, traf: Box): void {
    const tfhd = inside(v, traf, 'tfhd')[0];
    const tfdt = inside(v, traf, 'tfdt')[0];
    const trun = inside(v, traf, 'trun')[0];
    if (!tfhd || !tfdt || !trun || v.getUint32(tfhd.at + 12) !== this.track) return;
    // Only the first sample counts: a live fragment is one picture.
    const run = v.getUint32(trun.at + 8) & 0xffffff;
    let at = trun.at + 16 + (run & 0x1 ? 4 : 0);
    let flags = -1;
    if (run & 0x4) flags = v.getUint32(at);
    else if (run & 0x400) {
      at += (run & 0x100 ? 4 : 0) + (run & 0x200 ? 4 : 0);
      flags = v.getUint32(at);
    } else {
      const head = v.getUint32(tfhd.at + 8) & 0xffffff;
      if (!(head & 0x20)) return;
      flags = v.getUint32(tfhd.at + 16 + (head & 0x1 ? 8 : 0) + (head & 0x2 ? 4 : 0) + (head & 0x8 ? 4 : 0) + (head & 0x10 ? 4 : 0));
    }
    if (flags & NON_SYNC) return;
    const dts = v.getUint8(tfdt.at + 8) === 1 ? Number(v.getBigUint64(tfdt.at + 12)) : v.getUint32(tfdt.at + 12);
    const time = dts / this.scale;
    if (this.times.length) this.gap = time - this.times[this.times.length - 1];
    this.times.push(time);
  }

  /** The last keyframe at or before `time`, or null. Older ones are forgotten. */
  before(time: number): number | null {
    let i = this.times.length - 1;
    while (i >= 0 && this.times[i] > time) i--;
    if (i < 0) return null;
    this.times.splice(0, i);
    return this.times[0];
  }
}
