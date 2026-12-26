// The web interface asks for the administrator password again before a call
// that hands out passwords or lasting access, or replaces data.
import { setPasswordAsker } from '../core/web.ts';

class WebConfirm {
  /** The method waiting for the password, null when none. */
  method = $state<string | null>(null);
  private done: ((ok: boolean) => void)[] = [];
  private waiting: { method: string; done: (ok: boolean) => void }[] = [];

  constructor() {
    setPasswordAsker(
      (method) =>
        new Promise((done) => {
          // One question at a time; the next method waits its turn.
          this.waiting.push({ method, done });
          if (this.method === null) this.next();
        }),
    );
  }

  private next(): void {
    const w = this.waiting.shift();
    this.method = w?.method ?? null;
    this.done = w ? [w.done] : [];
  }

  answer(ok: boolean): void {
    this.done.forEach((d) => d(ok));
    this.next();
  }
}

export const webConfirm = new WebConfirm();
