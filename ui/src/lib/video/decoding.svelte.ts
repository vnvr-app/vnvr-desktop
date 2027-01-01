// How the H.265 of a camera is shown on this computer: decided here (auto), or
// by the user, who can tell better when that goes wrong. Kept per camera.

import type { StreamKind } from '../../core/types.ts';
import type { ChannelKey } from '../wall.ts';
import { canPlayHevc, HevcFailures, type DecodeFailure } from './codec.ts';
import { BlindStrikes, type Break } from './compat-rule.ts';

/** direct: played as it comes; converted: to H.264 by the core; compat: as pictures. */
export const DECODINGS = ['auto', 'direct', 'converted', 'compat'] as const;
export type Decoding = (typeof DECODINGS)[number];

const KEY = 'vnvr.live.decoding';

/** The stored choices; anything unknown is left out. */
export function parseDecodings(text: string | null | undefined): Record<ChannelKey, Decoding> {
  try {
    const v: unknown = JSON.parse(text ?? '{}');
    if (!v || typeof v !== 'object' || Array.isArray(v)) return {};
    return Object.fromEntries(Object.entries(v).filter(([, x]) => x !== 'auto' && (DECODINGS as readonly unknown[]).includes(x))) as Record<ChannelKey, Decoding>;
  } catch {
    return {};
  }
}

function stored(): string | null {
  try {
    return globalThis.localStorage?.getItem(KEY) ?? null;
  } catch {
    return null;
  }
}

const id = (key: ChannelKey, stream: StreamKind) => `${key}/${stream}`;

class DecodingChoices {
  private chosen = $state<Record<ChannelKey, Decoding>>(parseDecodings(stored()));
  /** Cameras that sent H.265 although they are on record as something else. */
  private seen = $state<Record<ChannelKey, true>>({});
  private readonly failures = new HevcFailures();
  /** The same for H.264: streams the webview's decoder gives up on. */
  private readonly damaged = new HevcFailures();
  private readonly repairs = new Map<string, number>();
  /** Counts up with every change of `failures`. */
  private changes = $state(0);
  /** Streams put, not by the user, in compatibility mode, until the app closes. */
  private blindStreams = $state<Record<string, true>>({});
  private readonly blind = new BlindStrikes();
  /** Streams the core cannot show as pictures. */
  private readonly noPictures = new Set<string>();
  private readonly toldCompat = new Set<ChannelKey>();

  of(key: ChannelKey): Decoding {
    return this.chosen[key] ?? 'auto';
  }

  set(key: ChannelKey, how: Decoding): void {
    const next = { ...this.chosen };
    if (how === 'auto') delete next[key];
    else next[key] = how;
    this.chosen = next;
    // A new choice: what failed before is tried again.
    this.forget(key);
    this.forgetCompat(key);
    try {
      globalThis.localStorage?.setItem(KEY, JSON.stringify(next));
    } catch {
      // Not kept after closing; it still counts now.
    }
  }

  saw(key: ChannelKey): void {
    if (!this.seen[key]) this.seen = { ...this.seen, [key]: true };
  }

  sawHevc(key: ChannelKey): boolean {
    return !!this.seen[key];
  }

  /** Whether H.265 of the stream plays here as it comes, as far as known. */
  plays(key: ChannelKey, stream: StreamKind): boolean {
    void this.changes;
    return canPlayHevc() && !this.failures.has(id(key, stream));
  }

  /** Notes a failure to decode it; true: it does not play here. */
  failed(key: ChannelKey, stream: StreamKind, f: DecodeFailure): boolean {
    const gone = this.failures.add(id(key, stream), f);
    this.changes++;
    return gone;
  }

  /** Notes that H.264 broke the decoder; true: have the core repair it. */
  brokeOn(key: ChannelKey, stream: StreamKind, f: DecodeFailure): boolean {
    const k = id(key, stream);
    if (!this.damaged.add(k, f)) return false;
    this.repairs.set(k, 1);
    return true;
  }

  /** H.264 no chip can read was seen: repaired from now on. True: it was not yet. */
  glued(key: ChannelKey, stream: StreamKind): boolean {
    const k = id(key, stream);
    if (this.repairs.get(k)) return false;
    this.repairs.set(k, 1);
    return true;
  }

  /** How the core is to repair the H.264 stream (core/types.ts); 0: not at all. */
  repair(key: ChannelKey, stream: StreamKind): number {
    return this.repairs.get(id(key, stream)) ?? 0;
  }

  /** This repair did not help. True: there is a stronger one; false: as it is again. */
  unrepaired(key: ChannelKey, stream: StreamKind): boolean {
    const k = id(key, stream);
    const next = (this.repairs.get(k) ?? 0) + 1;
    if (next <= 2) {
      this.repairs.set(k, next);
      return true;
    }
    this.repairs.delete(k);
    this.damaged.forget(k);
    return false;
  }

  forget(key: ChannelKey): void {
    for (const s of ['main', 'sub'] as const) this.failures.forget(id(key, s));
    this.changes++;
  }

  /** Lets video be tried again for a stream put in compatibility mode. */
  private forgetCompat(key: ChannelKey): void {
    for (const s of ['main', 'sub'] as const) {
      this.blind.forget(id(key, s));
      this.noPictures.delete(id(key, s));
    }
    const rest = { ...this.blindStreams };
    delete rest[id(key, 'main')];
    delete rest[id(key, 'sub')];
    this.blindStreams = rest;
  }

  /** Whether the stream is shown as pictures. */
  compat(key: ChannelKey, stream: StreamKind): boolean {
    const how = this.of(key);
    return how === 'compat' || (how !== 'direct' && !!this.blindStreams[id(key, stream)]);
  }

  /**
   * Puts the stream in compatibility mode; false: not to be had. Also when
   * "converted" was chosen: converted to pictures beats no picture at all.
   */
  useCompat(key: ChannelKey, stream: StreamKind): boolean {
    const how = this.of(key);
    if (how === 'direct' || how === 'compat' || this.noPictures.has(id(key, stream))) return false;
    this.blindStreams = { ...this.blindStreams, [id(key, stream)]: true };
    return true;
  }

  /** The core gave video where pictures were asked for. */
  noCompat(key: ChannelKey, stream: StreamKind): void {
    this.noPictures.add(id(key, stream));
    const rest = { ...this.blindStreams };
    delete rest[id(key, stream)];
    this.blindStreams = rest;
  }

  /** Notes that the video broke off; true: time for compatibility mode. */
  broke(key: ChannelKey, stream: StreamKind, b: Break): boolean {
    return this.blind.add(id(key, stream), b);
  }

  /** The video held up: earlier breaks were not in a row with what comes. */
  steadied(key: ChannelKey, stream: StreamKind): void {
    this.blind.forget(id(key, stream));
  }

  /** True the first time: the user is told once per camera. */
  tellCompat(key: ChannelKey): boolean {
    if (this.toldCompat.has(key)) return false;
    this.toldCompat.add(key);
    return true;
  }
}

export const decoding = new DecodingChoices();
