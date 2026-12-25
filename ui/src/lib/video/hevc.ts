// Leaves out H.265 pictures that need one that never arrived. A camera on a
// weak network loses pictures now and then. The H.264 decoders shrug; Apple's
// H.265 decoder gives up on the first one, and the whole player with it. So
// each picture says which earlier ones it is made from (its reference picture
// set, H.265 8.3.2), and when one is missing the video waits for the next
// keyframe. Whatever cannot be read is passed on unchanged.

import { boxes, inside, videoTrack } from './keyframes.ts';

/** Reads the bits of a NAL unit, leaving out its emulation prevention bytes. */
class Bits {
  private readonly b: number[] = [];
  private at = 0;

  constructor(nal: Uint8Array, limit = nal.length) {
    let zeros = 0;
    for (let i = 2; i < nal.length && this.b.length < limit; i++) {
      if (zeros >= 2 && nal[i] === 3) {
        zeros = 0;
        continue;
      }
      zeros = nal[i] === 0 ? zeros + 1 : 0;
      this.b.push(nal[i]);
    }
  }

  u(n: number): number {
    let v = 0;
    for (; n > 0; n--) {
      const byte = this.b[this.at >> 3];
      if (byte === undefined) throw new RangeError('end of data');
      v = v * 2 + ((byte >> (7 - (this.at & 7))) & 1);
      this.at++;
    }
    return v;
  }

  skip(n: number): void {
    this.at += n;
  }

  ue(): number {
    let zeros = 0;
    while (!this.u(1)) if (++zeros > 32) throw new RangeError('bad code');
    return 2 ** zeros - 1 + this.u(zeros);
  }
}

/** One picture a set names: how far from the current one, and whether that needs it. */
interface Ref {
  delta: number;
  used: boolean;
}
/** Nearest first, as the standard orders them. */
interface RefSet {
  before: Ref[];
  after: Ref[];
}

interface Sps {
  separatePlanes: boolean;
  pocBits: number;
  sets: RefSet[];
}

interface Pps {
  sps: number;
  outputFlag: boolean;
  extraBits: number;
}

/** st_ref_pic_set(idx), 7.3.7 and 7.4.8. */
function refSet(r: Bits, idx: number, sets: RefSet[], inSlice: boolean): RefSet {
  if (idx > 0 && r.u(1)) {
    const from = sets[idx - 1 - (inSlice ? r.ue() : 0)];
    if (!from) throw new RangeError('bad set');
    const sign = r.u(1);
    const shift = (1 - 2 * sign) * (r.ue() + 1);
    // The set it is derived from, then that picture itself.
    const all = [...from.before, ...from.after, { delta: 0, used: true }].map(({ delta }) => {
      const used = !!r.u(1);
      return { delta: delta + shift, used, keep: used || !!r.u(1) };
    });
    const kept = all.filter((x) => x.keep).map(({ delta, used }) => ({ delta, used }));
    return {
      before: kept.filter((x) => x.delta < 0).sort((a, b) => b.delta - a.delta),
      after: kept.filter((x) => x.delta > 0).sort((a, b) => a.delta - b.delta),
    };
  }
  const n = [r.ue(), r.ue()];
  if (n[0] > 16 || n[1] > 16) throw new RangeError('bad set');
  const [before, after] = n.map((count, side) => {
    let delta = 0;
    return Array.from({ length: count }, () => {
      delta += (side ? 1 : -1) * (r.ue() + 1);
      return { delta, used: !!r.u(1) };
    });
  });
  return { before, after };
}

function scalingLists(r: Bits): void {
  for (let size = 0; size < 4; size++) {
    for (let m = 0; m < 6; m += size === 3 ? 3 : 1) {
      if (!r.u(1)) r.ue();
      else {
        if (size > 1) r.ue();
        for (let i = Math.min(64, 1 << (4 + (size << 1))); i > 0; i--) r.ue();
      }
    }
  }
}

function readSps(nal: Uint8Array): [number, Sps] {
  const r = new Bits(nal);
  r.skip(4);
  const layers = r.u(3);
  r.skip(1 + 88 + 8);
  const present = Array.from({ length: layers }, () => [r.u(1), r.u(1)]);
  if (layers > 0) r.skip(2 * (8 - layers));
  for (const [profile, level] of present) r.skip((profile ? 88 : 0) + (level ? 8 : 0));
  const id = r.ue();
  const separatePlanes = r.ue() === 3 && !!r.u(1);
  r.ue();
  r.ue();
  if (r.u(1)) for (let i = 0; i < 4; i++) r.ue();
  r.ue();
  r.ue();
  const pocBits = r.ue() + 4;
  for (let i = r.u(1) ? 0 : layers; i <= layers; i++) for (let k = 0; k < 3; k++) r.ue();
  for (let i = 0; i < 6; i++) r.ue();
  if (r.u(1) && r.u(1)) scalingLists(r);
  r.skip(2);
  if (r.u(1)) {
    r.skip(8);
    r.ue();
    r.ue();
    r.skip(1);
  }
  const count = r.ue();
  if (count > 64 || pocBits > 16) throw new RangeError('bad SPS');
  const sets: RefSet[] = [];
  for (let i = 0; i < count; i++) sets.push(refSet(r, i, sets, false));
  return [id, { separatePlanes, pocBits, sets }];
}

function readPps(nal: Uint8Array): [number, Pps] {
  const r = new Bits(nal);
  const id = r.ue();
  const sps = r.ue();
  r.skip(1);
  return [id, { sps, outputFlag: !!r.u(1), extraBits: r.u(3) }];
}

/** Enough of a slice header to reach the end of its reference picture set. */
const HEADER_BYTES = 128;

/** Follows the pictures of one H.265 stream. */
export class HevcRefs {
  private readonly sps = new Map<number, Sps>();
  private readonly pps = new Map<number, Pps>();
  /** Order counts of the pictures a later one may still use. */
  private have = new Set<number>();
  private anchor = 0;
  /** A picture is missing: nothing can be shown up to the next keyframe. */
  waiting = false;

  /** Keeps a parameter set; anything else, or one it cannot read, is ignored. */
  private keep(nal: Uint8Array): void {
    const type = (nal[0] >> 1) & 63;
    try {
      if (type === 33) this.sps.set(...readSps(nal));
      else if (type === 34) this.pps.set(...readPps(nal));
    } catch {
      // Not readable: its pictures are passed on unchecked.
    }
  }

  /** Reads the parameter sets of an hvcC box's content. */
  config(b: Uint8Array): void {
    for (let i = 23, arrays = b[22] ?? 0; arrays > 0 && i + 3 <= b.length; arrays--) {
      let count = (b[i + 1] << 8) | b[i + 2];
      i += 3;
      for (; count > 0 && i + 2 <= b.length; count--) {
        const size = (b[i] << 8) | b[i + 1];
        this.keep(b.subarray(i + 2, i + 2 + size));
        i += 2 + size;
      }
    }
  }

  /** Whether a picture (length-prefixed NAL units) can be decoded. */
  accept(sample: Uint8Array): boolean {
    const v = new DataView(sample.buffer, sample.byteOffset, sample.byteLength);
    for (let i = 0; i + 6 <= sample.length; ) {
      const size = v.getUint32(i);
      if (size < 2 || i + 4 + size > sample.length) break;
      const nal = sample.subarray(i + 4, i + 4 + size);
      i += 4 + size;
      const type = (nal[0] >> 1) & 63;
      if (type >= 32) {
        this.keep(nal);
        continue;
      }
      try {
        return this.slice(nal, type);
      } catch {
        // Unknown from here on: start over at the next keyframe.
        this.have.clear();
        this.waiting = false;
        return true;
      }
    }
    return !this.waiting;
  }

  private slice(nal: Uint8Array, type: number): boolean {
    const r = new Bits(nal, HEADER_BYTES);
    // Another part of the picture before it.
    if (!r.u(1)) return !this.waiting;
    const key = type >= 16 && type <= 23;
    if (key) r.skip(1);
    const pps = this.pps.get(r.ue());
    const sps = pps && this.sps.get(pps.sps);
    if (!pps || !sps) throw new RangeError('no parameter set');
    if (type === 19 || type === 20) {
      this.have = new Set([(this.anchor = 0)]);
      this.waiting = false;
      return true;
    }
    r.skip(pps.extraBits);
    r.ue();
    if (pps.outputFlag) r.skip(1);
    if (sps.separatePlanes) r.skip(2);

    const span = 2 ** sps.pocBits;
    const low = r.u(sps.pocBits);
    const last = ((this.anchor % span) + span) % span;
    let poc = this.anchor - last + low;
    if (low < last && last - low >= span / 2) poc += span;
    else if (low > last && low - last > span / 2) poc -= span;

    const picked = r.u(1)
      ? sps.sets[sps.sets.length > 1 ? r.u(Math.ceil(Math.log2(sps.sets.length))) : 0]
      : refSet(r, sps.sets.length, sps.sets, true);
    if (!picked) throw new RangeError('bad set');
    const refs = [...picked.before, ...picked.after];
    // Pictures 6 to 9 lead a keyframe: they may need what came before it, and
    // nothing after them needs them.
    const leading = type >= 6 && type <= 9;
    if (key) {
      // The pictures leading a CRA (21) may use those before it, if none is missing.
      if (this.waiting || type !== 21) this.have.clear();
      this.waiting = false;
    } else {
      // Not a word about pictures before the first keyframe seen.
      if (!this.have.size && !this.waiting) return true;
      if (this.waiting) return false;
      if (refs.some((x) => x.used && !this.have.has(poc + x.delta))) {
        this.waiting = !leading;
        return false;
      }
      const named = new Set(refs.map((x) => poc + x.delta));
      for (const p of this.have) if (!named.has(p)) this.have.delete(p);
    }
    this.have.add(poc);
    // Types up to 14 with an even number are used by no picture of their layer.
    if ((nal[1] & 7) === 1 && !leading && !(type <= 14 && type % 2 === 0)) this.anchor = poc;
    return true;
  }
}

/**
 * This many keyframes in a row whose very next picture seems to miss something:
 * the camera counts in a way of its own, so the decoder shall judge.
 */
const DOUBTFUL = 4;

/** Filters the messages of a live fMP4 stream; anything but H.265 passes. */
export class HevcFilter {
  private refs: HevcRefs | null = null;
  private track = 0;
  /** Pictures left out so far. */
  skipped = 0;
  /** Pictures passed since the last one left out, and how often that was one at most. */
  private passed = 0;
  private doubts = 0;

  get waiting(): boolean {
    return !!this.refs?.waiting;
  }

  /** What to play of a message; null when nothing is left. */
  pass(data: ArrayBuffer): ArrayBuffer | null {
    const v = new DataView(data);
    const top = boxes(v, 0, v.byteLength);
    const moov = top.find((b) => b.type === 'moov');
    if (moov) this.init(v, moov);
    if (!this.refs) return data;
    const drop: Array<[number, number]> = [];
    for (let i = 0; i + 1 < top.length; i++) {
      const [moof, mdat] = [top[i], top[i + 1]];
      if (moof.type !== 'moof' || mdat.type !== 'mdat') continue;
      const trafs = inside(v, moof, 'traf');
      const tfhd = inside(v, trafs[0], 'tfhd')[0];
      const trun = inside(v, trafs[0], 'trun')[0];
      // A live fragment is one picture; others are left alone.
      if (trafs.length !== 1 || !tfhd || !trun || v.getUint32(tfhd.at + 12) !== this.track || v.getUint32(trun.at + 12) !== 1) continue;
      const before = this.refs.waiting;
      if (this.refs.accept(new Uint8Array(data, mdat.at + 8, mdat.end - mdat.at - 8))) {
        this.passed++;
        continue;
      }
      if (!before) {
        this.doubts = this.passed <= 1 ? this.doubts + 1 : 0;
        if (this.doubts >= DOUBTFUL) {
          this.refs = null;
          return data;
        }
      }
      this.passed = 0;
      this.skipped++;
      drop.push([moof.at, mdat.end]);
    }
    if (!drop.length) return data;
    const parts: Uint8Array[] = [];
    let at = 0;
    for (const [from, to] of [...drop, [data.byteLength, 0]]) {
      if (from > at) parts.push(new Uint8Array(data, at, from - at));
      at = to;
    }
    if (!parts.length) return null;
    const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
    let to = 0;
    for (const p of parts) {
      out.set(p, to);
      to += p.length;
    }
    return out.buffer;
  }

  private init(v: DataView, moov: { type: string; at: number; end: number }): void {
    this.refs = null;
    const found = videoTrack(v, moov);
    if (!found) return;
    const minf = inside(v, found.mdia, 'minf')[0];
    const stsd = inside(v, inside(v, minf, 'stbl')[0], 'stsd')[0];
    // stsd: version and count, then the entries. A video entry has 78 bytes
    // of its own before its boxes.
    const entry = stsd && boxes(v, stsd.at + 16, stsd.end).find((b) => b.type === 'hvc1' || b.type === 'hev1');
    const hvcC = inside(v, entry, 'hvcC', 86)[0];
    if (!hvcC) return;
    this.track = found.id;
    this.refs = new HevcRefs();
    this.refs.config(new Uint8Array(v.buffer, hvcC.at + 8, hvcC.end - hvcC.at - 8));
  }
}
