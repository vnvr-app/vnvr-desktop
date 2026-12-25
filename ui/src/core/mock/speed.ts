// Mock of the Tools speed test (tools.speed.*): a few seconds per phase
// with made-up but plausible numbers, reported like the core does.
import type { Notification, ToolsSpeedState, SpeedProgress } from '../types.ts';

export class MockSpeed {
  private timer: ReturnType<typeof setInterval> | null = null;
  private id = '';
  private seq = 0;

  constructor(private h: { emit: (n: Notification) => void; phaseMs?: number }) {}

  get handlers() {
    return {
      'tools.speed.start': async (): Promise<ToolsSpeedState> => this.start(),
      'tools.speed.cancel': async (): Promise<Record<string, never>> => {
        if (this.timer) this.end({ id: this.id, running: false, error: 'cancelled' });
        return {};
      },
    };
  }

  private end(s: ToolsSpeedState) {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
    this.h.emit({ method: 'tools.speed', params: s });
  }

  private start(): ToolsSpeedState {
    if (this.timer) return { id: this.id, running: true };
    const id = (this.id = `speed-${++this.seq}`);
    const phaseMs = this.h.phaseMs ?? 3000;
    const t0 = Date.now();
    const server = { colo: 'SGN', city: 'Ho Chi Minh City', country: 'VN', publicIp: '203.0.113.7' };
    const target = { ping: 18, down: 94.6, up: 38.2 };
    const p: SpeedProgress = { phase: 'ping', value: 0, fraction: 0 };
    this.timer = setInterval(() => {
      const el = Date.now() - t0;
      const ph = Math.min(2, Math.floor(el / phaseMs));
      const f = Math.min(1, (el - ph * phaseMs) / phaseMs);
      const wobble = 0.9 + Math.random() * 0.2;
      if (ph === 0) {
        Object.assign(p, { phase: 'ping', value: target.ping * wobble, fraction: f, pingMs: target.ping, jitterMs: 2.4, server: f > 0.5 ? server : undefined });
      } else if (ph === 1) {
        Object.assign(p, { phase: 'download', value: target.down * wobble * Math.min(1, f * 3), fraction: f });
        if (f >= 1) p.downMbps = target.down;
      } else {
        p.downMbps = target.down;
        Object.assign(p, { phase: 'upload', value: target.up * wobble * Math.min(1, f * 3), fraction: f });
      }
      if (el >= 3 * phaseMs) {
        this.end({
          id,
          running: false,
          result: { at: new Date().toISOString(), pingMs: target.ping, jitterMs: 2.4, downMbps: target.down, upMbps: target.up, bytes: 182e6, localIp: '192.168.1.20', server },
        });
        return;
      }
      this.h.emit({ method: 'tools.speed', params: { id, running: true, progress: { ...p } } });
    }, 200);
    return { id, running: true };
  }
}
