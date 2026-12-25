// The Tools speed test's state, kept while the app runs so a result and the
// last few tests survive switching pages. Nothing is stored on disk.
import type { CoreClient, SpeedErrorCode, SpeedProgress, SpeedResult } from '../core/index.ts';

const HISTORY_MAX = 5;

class SpeedRun {
  running = $state(false);
  progress = $state<SpeedProgress | null>(null);
  result = $state<SpeedResult | null>(null);
  error = $state<SpeedErrorCode | ''>('');
  history = $state<SpeedResult[]>([]);
  private bound: CoreClient | null = null;
  private off: (() => void) | null = null;

  /** Listens to the core's tools.speed notifications (once per core). */
  bind(core: CoreClient | null): void {
    if (core === this.bound) return;
    this.off?.();
    this.off = null;
    this.bound = core;
    if (!core) return;
    this.off = core.onSpeed((s) => {
      this.running = s.running;
      if (s.progress) this.progress = s.progress;
      if (!s.running) {
        if (s.result) {
          this.result = s.result;
          this.history = [s.result, ...this.history].slice(0, HISTORY_MAX);
        }
        this.error = s.error && s.error !== 'cancelled' ? s.error : '';
      }
    });
  }

  async start(core: CoreClient): Promise<void> {
    this.bind(core);
    this.error = '';
    this.result = null;
    this.progress = { phase: 'ping', value: 0, fraction: 0 };
    this.running = true;
    try {
      await core.speedStart();
    } catch {
      this.running = false;
      this.error = 'offline';
    }
  }

  async cancel(core: CoreClient): Promise<void> {
    await core.speedCancel().catch(() => undefined);
  }
}

export const speedRun = new SpeedRun();
