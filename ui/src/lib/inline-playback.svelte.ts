// Playback inside the maximized Live tile:
// the camera detail's Playback tab drives it, the tile reads it and plays
// the recording instead of live. One camera at a time; nothing is stored.
import { app } from './app.svelte.ts';
import { errorText } from './errors.ts';
import { clampView, dateOf, dayStart, DAY_MS, seekTarget, type View } from './timeline.ts';
import { parseKey, type ChannelKey } from './wall.ts';
import type { DeviceEvent, Recording } from '../core/index.ts';

export const SPEEDS = [1, 2, 4, 8] as const;

class InlinePlayback {
  /** The camera replayed; null: the tile is live. */
  key = $state<ChannelKey | null>(null);
  date = $state(dateOf(Date.now()));
  recs = $state<Recording[]>([]);
  events = $state<DeviceEvent[]>([]);
  searching = $state(false);
  error = $state('');
  /** RFC 3339 instant the replay started from; null when paused or stopped. */
  playStart = $state<string | null>(null);
  pausedAt = $state<number | null>(null);
  speed = $state(1);
  /** When the tile showed the replay's first frame (0: not yet). */
  shownAt = $state(0);
  /** The frame left on screen by a pause (base64 JPEG). */
  still = $state<string | null>(null);
  view = $state<View>({ start: dayStart(dateOf(Date.now())), len: DAY_MS });
  now = $state(Date.now());
  /** The tile's surface, to keep its last frame on pause. */
  surface: { frameJpeg(): string | null } | undefined;
  private pendingAt: number | null = null;
  private loadedFor = '';
  private seq = 0;
  private timer: ReturnType<typeof setInterval> | null = null;

  get start(): number {
    return dayStart(this.date);
  }
  get position(): number | null {
    if (this.playStart) return Date.parse(this.playStart) + (this.shownAt ? (this.now - this.shownAt) * this.speed : 0);
    return this.pausedAt;
  }

  /** Starts (or keeps) replaying `key`; `at` plays from that instant. Switching cameras keeps the time. */
  open(key: ChannelKey, at?: number): void {
    if (!this.timer) this.timer = setInterval(() => (this.now = Date.now()), 500);
    const keep = at ?? (this.key && this.key !== key ? this.position : null);
    if (keep !== null && keep !== undefined) {
      this.pendingAt = keep;
      this.date = dateOf(keep);
    }
    const want = `${key}|${this.date}`;
    this.key = key;
    if (want === this.loadedFor) {
      // Still loading: the load plays the pending instant when it is done.
      if (this.pendingAt !== null && !this.searching) {
        const p = this.pendingAt;
        this.pendingAt = null;
        this.focus(p);
        this.play(p);
      }
      return;
    }
    void this.load();
  }

  /** Back to live. */
  close(): void {
    this.seq++;
    this.key = null;
    this.playStart = null;
    this.pausedAt = null;
    this.still = null;
    this.shownAt = 0;
    this.loadedFor = '';
    this.pendingAt = null;
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }

  setDate(date: string): void {
    if (date === this.date || !this.key) return;
    this.date = date;
    void this.load();
  }

  private async load(): Promise<void> {
    const key = this.key;
    const core = app.core;
    if (!key || !core) return;
    const seq = ++this.seq;
    const from = this.start;
    this.loadedFor = `${key}|${this.date}`;
    this.recs = [];
    this.events = [];
    this.error = '';
    this.playStart = null;
    this.pausedAt = null;
    this.still = null;
    this.view = { start: from, len: DAY_MS };
    this.searching = true;
    const { deviceId, channel } = parseKey(key);
    const range = { from: new Date(from).toISOString(), to: new Date(from + DAY_MS).toISOString() };
    const [r, e] = await Promise.allSettled([
      core.searchRecordings({ deviceId, channel, ...range }),
      core.listEvents({ deviceId, channel, ...range, limit: 1000 }),
    ]);
    if (seq !== this.seq) return;
    this.searching = false;
    this.recs = r.status === 'fulfilled' ? [...r.value].sort((a, b) => Date.parse(a.start) - Date.parse(b.start)) : [];
    this.events = e.status === 'fulfilled' ? e.value.filter((x) => x.channel === channel) : [];
    if (r.status === 'rejected') this.error = errorText(r.reason);
    const p = this.pendingAt;
    this.pendingAt = null;
    if (p !== null && p >= from && p < from + DAY_MS) {
      this.focus(p);
      this.play(p);
      return;
    }
    // Start near the end of what was recorded, as the Playback page does.
    const last = this.recs.reduce((m, x) => Math.max(m, Date.parse(x.end)), 0);
    if (last) this.play(Math.max(Date.parse(this.recs[0].start), last - 5 * 60e3));
  }

  private focus(at: number): void {
    this.view = clampView({ start: at - 15 * 60e3, len: 30 * 60e3 }, this.start);
  }

  play(at: number): void {
    const s = seekTarget(this.recs, at);
    if (s === null) return;
    this.shownAt = 0;
    this.pausedAt = null;
    this.still = null;
    this.playStart = new Date(Math.floor(s / 1000) * 1000).toISOString();
  }

  togglePause(): void {
    if (this.playStart) {
      const at = this.position;
      this.still = this.shownAt ? (this.surface?.frameJpeg() ?? null) : null;
      this.playStart = null;
      this.pausedAt = at;
    } else if (this.pausedAt !== null) {
      this.play(this.pausedAt);
    }
  }

  skip(ms: number): void {
    this.play((this.position ?? this.start) + ms);
  }

  setSpeed(n: number): void {
    if (n === this.speed) return;
    const at = this.position;
    this.speed = n;
    if (this.playStart && at !== null) this.play(at);
  }

  /** The replay's first frame is on screen: the clock starts from here. */
  markShown(on: boolean): void {
    if (on && !this.shownAt) this.shownAt = Date.now();
  }
}

export const inlinePlayback = new InlinePlayback();
