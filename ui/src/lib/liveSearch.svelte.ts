// Live search on the Live wall: like "Search
// with AI" in Playback, but it watches from the moment it starts. The core
// detects people and vehicles on the chosen cameras (ai.live.start), even
// where AI is off, and its AI events (events.new) that match are listed as
// they come. It keeps running while the user goes to other pages, and stops
// with Stop or when the app closes.
//
// More kinds of search (licence plates first) will be added as modules. A
// match can flash the camera's tile, chime, and be sent to Telegram, Zalo or
// the webhook (the core sends it, like an alert rule).

import type { CoreClient, DeviceEvent } from '../core/index.ts';
import { keyOf, type ChannelKey } from './wall.ts';

export type LiveKind = 'person' | 'vehicle';

/** How long a tile flashes after a match. */
export const FLASH_MS = 8000;
/** Results kept in the list, newest first. */
export const MAX_RESULTS = 200;
/** How often a running search checks that the core still runs it. */
export const CHECK_MS = 15_000;

/** Whether an event is a result of a live search on `keys` for `kinds` since `since` (ms). */
export function matches(e: DeviceEvent, keys: readonly ChannelKey[], kinds: readonly LiveKind[], since: number): boolean {
  return (
    e.source === 'ai' &&
    (kinds as readonly string[]).includes(e.kind) &&
    keys.includes(keyOf(e.deviceId, e.channel)) &&
    Date.parse(e.start) >= since
  );
}

/** Adds or replaces (the same event sent again when it ends) a result, newest first. */
export function mergeResult(list: readonly DeviceEvent[], e: DeviceEvent): DeviceEvent[] {
  const i = list.findIndex((x) => x.id === e.id);
  if (i >= 0) return list.map((x) => (x.id === e.id ? e : x));
  return [e, ...list].sort((a, b) => b.start.localeCompare(a.start)).slice(0, MAX_RESULTS);
}

class LiveSearch {
  /** The panel is open on the Live page. */
  open = $state(false);
  person = $state(true);
  vehicle = $state(true);
  /** The camera's tile flashes on a match. */
  flash = $state(true);
  /** A chime on a match. */
  sound = $state(false);
  /** The core sends each match to the notification channels (Telegram, Zalo, webhook). */
  notify = $state(false);

  watchId = $state<string | null>(null);
  since = $state(0);
  keys = $state<ChannelKey[]>([]);
  /** What the running search was started with: a change needs a new start. */
  startedKinds = $state<LiveKind[]>([]);
  startedNotify = $state(false);
  results = $state<DeviceEvent[]>([]);
  /** Tiles flashing, until when (ms). */
  flashing = $state<Record<string, number>>({});
  busy = $state(false);
  /** When the core last had to start the search again (it had restarted); 0 if never. */
  restarted = $state(0);

  private core: CoreClient | null = null;
  private off: (() => void) | null = null;
  private timers = new Map<string, ReturnType<typeof setTimeout>>();
  private check: ReturnType<typeof setInterval> | null = null;
  private parse: ((k: ChannelKey) => { deviceId: string; channel: number }) | null = null;

  get kinds(): LiveKind[] {
    return [...(this.person ? (['person'] as const) : []), ...(this.vehicle ? (['vehicle'] as const) : [])];
  }

  get running(): boolean {
    return this.watchId !== null;
  }

  /** Starts watching `keys` from now; a running search is replaced. */
  async start(core: CoreClient, keys: ChannelKey[], parse: (k: ChannelKey) => { deviceId: string; channel: number }): Promise<void> {
    if (!keys.length || !this.kinds.length) return;
    this.busy = true;
    try {
      // Applying a change keeps what was found; a new search starts empty.
      const keep = this.running;
      await this.stop();
      const kinds = this.kinds;
      const r = await core.liveStart(keys.map(parse), kinds, this.notify);
      this.startedKinds = kinds;
      this.startedNotify = this.notify;
      this.core = core;
      this.watchId = r.watchId;
      this.since = Date.parse(r.since);
      this.keys = [...keys];
      if (!keep) this.results = [];
      this.off = core.onEvent((e) => this.onEvent(e));
      this.parse = parse;
      this.check = setInterval(() => void this.ensure(), CHECK_MS);
    } finally {
      this.busy = false;
    }
  }

  /**
   * The core forgets a search when it restarts: start it again on the same
   * cameras, keeping what was found, so a monitoring screen never stops
   * watching without saying so.
   */
  private async ensure(): Promise<void> {
    const core = this.core;
    const id = this.watchId;
    if (!core || !id || !this.parse || this.busy) return;
    let ids: string[];
    try {
      ids = await core.liveList();
    } catch {
      return; // The core is out of reach for now: try again next time.
    }
    if (ids.includes(id) || this.watchId !== id) return;
    try {
      const r = await core.liveStart(this.keys.map(this.parse), this.startedKinds, this.startedNotify);
      if (this.watchId !== id) {
        await core.liveStop(r.watchId).catch(() => {});
        return;
      }
      this.watchId = r.watchId;
      this.restarted = Date.parse(r.since);
    } catch {
      // Cameras gone or AI unavailable: the next check tries again.
    }
  }

  async stop(): Promise<void> {
    if (this.check) clearInterval(this.check);
    this.check = null;
    this.restarted = 0;
    this.off?.();
    this.off = null;
    const id = this.watchId;
    const core = this.core;
    this.watchId = null;
    this.timers.forEach((t) => clearTimeout(t));
    this.timers.clear();
    this.flashing = {};
    // Ended already when the connection dropped: nothing to undo.
    if (id && core) await core.liveStop(id).catch(() => {});
  }

  private onEvent(e: DeviceEvent): void {
    if (!matches(e, this.keys, this.startedKinds, this.since)) return;
    const isNew = !this.results.some((x) => x.id === e.id);
    this.results = mergeResult(this.results, e);
    if (!isNew) return;
    if (this.flash) this.flashTile(keyOf(e.deviceId, e.channel));
    if (this.sound) chime();
  }

  private flashTile(key: ChannelKey): void {
    this.flashing = { ...this.flashing, [key]: Date.now() + FLASH_MS };
    clearTimeout(this.timers.get(key));
    this.timers.set(
      key,
      setTimeout(() => {
        const { [key]: _, ...rest } = this.flashing;
        this.flashing = rest;
        this.timers.delete(key);
      }, FLASH_MS),
    );
  }
}

/** Two short tones, made on the spot: no sound file to ship. */
function chime(): void {
  try {
    const ctx = new AudioContext();
    const tone = (freq: number, at: number) => {
      const o = ctx.createOscillator();
      const g = ctx.createGain();
      o.frequency.value = freq;
      g.gain.setValueAtTime(0.0001, ctx.currentTime + at);
      g.gain.exponentialRampToValueAtTime(0.25, ctx.currentTime + at + 0.02);
      g.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + at + 0.25);
      o.connect(g).connect(ctx.destination);
      o.start(ctx.currentTime + at);
      o.stop(ctx.currentTime + at + 0.3);
    };
    tone(880, 0);
    tone(1320, 0.18);
    setTimeout(() => void ctx.close(), 800);
  } catch {
    // No audio: the tile still flashes.
  }
}

export const liveSearch = new LiveSearch();
