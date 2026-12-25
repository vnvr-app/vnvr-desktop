// Notification center state: the list kept by the core, so every window and the
// tray see the same notifications and the same unread count.

import type { CoreClient } from '../core/client.ts';
import type { NoticeItem } from '../core/types.ts';
import { app } from './app.svelte.ts';
import { noticeTarget } from './notices.ts';

const LIMIT = 100;

class Notices {
  items = $state<NoticeItem[]>([]);
  unread = $state(0);
  open = $state(false);
  private core: CoreClient | null = null;

  /** Loads the list and follows changes from the core. */
  init(core: CoreClient): void {
    if (this.core === core) return;
    this.core = core;
    core.onNotice(({ item, unread }) => {
      this.items = [item, ...this.items.filter((n) => n.id !== item.id)].slice(0, LIMIT);
      this.unread = unread;
    });
    // Read or cleared in another window: reload to show the same state.
    core.onNoticesChanged((unread) => {
      this.unread = unread;
      void this.load();
    });
    void this.load();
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

  /** Marks a notification read and opens the page it is about. */
  follow(n: NoticeItem): void {
    if (!n.read) void this.markRead([n.id]);
    const to = noticeTarget(n.link);
    if (!to) return;
    this.open = false;
    if (to.tab === 'people') app.openPeople();
    else if (to.page === 'settings') app.openSettings(to.tab);
    else if (to.page === 'hub') app.openHub();
    else app.page = to.page;
  }
}

export const notices = new Notices();
