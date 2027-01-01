// Notification center state: the list kept by the core, so every window and the
// tray see the same notifications and the same unread count.

import type { CoreClient } from '../core/client.ts';
import type { NoticeItem } from '../core/types.ts';
import { app } from './app.svelte.ts';
import { chime, ding } from './chime.ts';
import { flows } from './flows/flows.svelte.ts';
import { noticeTarget, type NoticeTab } from './notices.ts';

const LIMIT = 100;
/** Cards on screen at once; the older ones are in the list under the bell. */
const MAX_CARDS = 3;
const SHOW_MS = 8000;
const LOUD_MS = 20_000;
/** Many at once make one sound. */
const QUIET_MS = 2000;
const SOUND_KEY = 'vnvr.noticeSound';

class Notices {
  items = $state<NoticeItem[]>([]);
  unread = $state(0);
  open = $state(false);
  /** Those just arrived, on a card in the corner of every page. */
  cards = $state<NoticeItem[]>([]);
  sound = $state(globalThis.localStorage?.getItem(SOUND_KEY) !== 'off');
  private timers = new Map<number, ReturnType<typeof setTimeout>>();
  private rang = -Infinity;
  private core: CoreClient | null = null;

  /** Loads the list and follows changes from the core. */
  init(core: CoreClient): void {
    if (this.core === core) return;
    this.core = core;
    core.onNotice(({ item, unread }) => {
      this.items = [item, ...this.items.filter((n) => n.id !== item.id)].slice(0, LIMIT);
      this.unread = unread;
      this.show(item);
    });
    // Read or cleared in another window: reload to show the same state.
    core.onNoticesChanged((unread) => {
      this.unread = unread;
      if (!unread) this.cards = [];
      void this.load();
    });
    void this.load();
  }

  /** Puts a new notification in the corner, with its sound. */
  private show(n: NoticeItem): void {
    // An urgent one is heard with the sound off too: the scenario asked for it.
    const loud = !!n.params?.loud, now = Date.now();
    if (loud) chime();
    else if (this.sound && Math.abs(now - this.rang) >= QUIET_MS) ding();
    if (loud || this.sound) this.rang = now;
    if (this.open) return; // they are looking at the list
    this.cards = [...this.cards.filter((x) => x.id !== n.id), n].slice(-MAX_CARDS);
    this.release(n);
  }
  /** The pointer is on a card: it stays. */
  hold(n: NoticeItem): void {
    clearTimeout(this.timers.get(n.id));
    this.timers.delete(n.id);
  }
  release(n: NoticeItem): void {
    this.hold(n);
    this.timers.set(n.id, setTimeout(() => this.dismiss(n), n.params?.loud ? LOUD_MS : SHOW_MS));
  }
  /** Takes the card away. It stays unread in the list. */
  dismiss(n: NoticeItem): void {
    this.hold(n);
    this.cards = this.cards.filter((x) => x.id !== n.id);
  }

  setSound(on: boolean): void {
    this.sound = on;
    globalThis.localStorage?.setItem(SOUND_KEY, on ? 'on' : 'off');
    if (on) ding();
  }

  async load(): Promise<void> {
    if (!this.core) return;
    try {
      const r = await this.core.listNotices(LIMIT);
      this.items = r.items;
      this.unread = r.unread;
    } catch {
      // A core without the notification center: keep the bell empty.
    }
  }

  toggle(): void {
    this.open = !this.open;
    if (this.open) this.cards = [];
  }

  async markRead(ids?: number[]): Promise<void> {
    if (!this.core) return;
    const all = !ids?.length;
    this.items = this.items.map((n) => (all || ids?.includes(n.id) ? { ...n, read: true } : n));
    try {
      this.unread = (await this.core.markNoticesRead(ids)).unread;
    } catch {
      void this.load();
    }
  }

  async clear(): Promise<void> {
    if (!this.core) return;
    this.items = [];
    this.unread = 0;
    try {
      await this.core.clearNotices();
    } catch {
      void this.load();
    }
  }

  /** Marks a notification read and opens what it is about: the page, its tab, and for a scenario the run. */
  follow(n: NoticeItem): void {
    this.dismiss(n);
    if (!n.read) void this.markRead([n.id]);
    const to = noticeTarget(n.link);
    if (!to) return;
    this.open = false;
    if (to.tab === 'people') app.openPeople();
    else if (to.tab === 'outages') {
      app.goto('events');
      app.eventsTab = 'outages';
    } else if (to.tab === 'vehicles') {
      app.aiVehicleTab = 'history';
      app.openAI('vehicles');
    }
    else if (to.page === 'settings') app.openSettings(to.tab as NoticeTab);
    else if (to.page === 'hub') app.openHub();
    else {
      app.goto(to.page);
      if (to.page === 'scenarios' && n.params?.flow) void flows.openRun(n.params.flow, Number(n.params.run));
    }
  }
}

export const notices = new Notices();
