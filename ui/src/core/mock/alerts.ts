// Mock of the per-camera alert rules (alerts.*)
// and of the provider side of the check: every event's first sighting is
// checked like the core does, and the result is kept for alerts.recent.
//
// Demo only: an AI detection that VNVR's AI drops because it is outside every
// zone of the channel is also listed (result "zone", event id 0), so the
// browser demo shows it. The real core drops those inside vnvr-ai and never
// lists them.

import { RpcError } from '../client.ts';
import { ErrorCode, type AlertCheck, type AlertPart, type AlertScope, type Device, type DeviceEvent, type StoredAlertRule } from '../types.ts';
import { DEVICE_CHANNEL, eventScope, MAX_ALERT_COOLDOWN, matchPart, normalizePart, partFor, SCOPE_KINDS, SCOPES, validSchedule } from '../../lib/alert-rules.ts';

export interface MockAlertsDeps {
  devices: () => Device[];
  /** Zone ids of a channel's AI config. */
  zoneIds: (deviceId: string, channel: number) => string[];
  /** At least one notification provider is on and set up. */
  providersReady: () => boolean;
  /** Every ready provider is in its quiet hours. */
  quiet: (now: Date) => boolean;
}

const RECENT = 50;
const bad = (msg: string) => new RpcError(ErrorCode.Invalid, msg);

export class MockAlerts {
  rules: StoredAlertRule[] = [];
  recent: AlertCheck[] = [];
  private readonly seen = new Set<number>();
  private readonly last = new Map<string, number>();
  readonly handlers: Record<string, (p: any) => unknown>;

  constructor(private readonly deps: MockAlertsDeps) {
    this.handlers = {
      'alerts.rules.list': () => ({ rules: structuredClone(this.rules) }),
      'alerts.rules.set': (p: { deviceId: string; channel: number; scope: AlertScope; part: AlertPart | null }) => {
        const d = this.deps.devices().find((x) => x.id === p?.deviceId);
        if (!d || !Number.isInteger(p.channel) || p.channel < 0) throw new RpcError(ErrorCode.NotFound, 'Not found.');
        if (p.channel !== DEVICE_CHANNEL && !d.channels.some((c) => c.index === p.channel)) throw new RpcError(ErrorCode.NotFound, 'Not found.');
        if (!SCOPES.includes(p.scope)) throw bad('Invalid alert rule');
        const r = p.part;
        if (r) {
          if (
            !Array.isArray(r.kinds) || r.kinds.some((k) => !SCOPE_KINDS[p.scope].includes(k)) ||
            !validSchedule(r.schedule) || r.cooldownSec < 0 || r.cooldownSec > MAX_ALERT_COOLDOWN ||
            ((p.channel === DEVICE_CHANNEL || p.scope === 'camera') && r.zones?.length)
          )
            throw bad('Invalid alert rule');
          const ids = this.deps.zoneIds(p.deviceId, p.channel);
          if (r.zones?.some((z) => !ids.includes(z))) throw bad('Unknown zone');
        }
        let row = this.rules.find((x) => x.deviceId === p.deviceId && x.channel === p.channel);
        if (!row) {
          row = { deviceId: p.deviceId, channel: p.channel, rule: {} };
          this.rules.push(row);
        }
        if (r) row.rule[p.scope] = normalizePart(r, p.scope, p.channel);
        else delete row.rule[p.scope];
        if (!row.rule.camera && !row.rule.ai) this.rules = this.rules.filter((x) => x !== row);
        return { rules: structuredClone(this.rules.filter((x) => x.deviceId === p.deviceId)) };
      },
      'alerts.recent': (p: { limit?: number }) => {
        const n = p?.limit && p.limit > 0 ? p.limit : RECENT;
        return { items: structuredClone(this.recent.slice(0, n)) };
      },
    };
  }

  /** Checks an event at its first sighting, like the notifier. */
  observe(e: DeviceEvent & { zones?: string[] }): void {
    if (e.id <= 0 || this.seen.has(e.id)) return;
    this.seen.add(e.id);
    const now = new Date();
    const scope = eventScope(e);
    const { part: rule } = partFor(this.rules, e.deviceId, e.channel, scope);
    let result: AlertCheck['result'];
    if (!rule) result = 'no-rule';
    else {
      const why = matchPart(rule, e, now);
      const key = `${e.deviceId}:${e.channel}:${scope}`;
      if (why) result = why;
      else if (now.getTime() - (this.last.get(key) ?? -Infinity) < rule.cooldownSec * 1000) result = 'cooldown';
      else if (!this.deps.providersReady()) result = 'no-provider';
      else if (this.deps.quiet(now)) result = 'quiet';
      else {
        this.last.set(key, now.getTime());
        result = 'sent';
      }
    }
    this.push({ eventId: e.id, at: now.toISOString(), deviceId: e.deviceId, channel: e.channel, kind: e.kind, source: e.source === 'ai' ? 'ai' : 'device', result });
  }

  /** Demo only: an AI detection dropped outside every zone (see the file comment). */
  droppedOutside(deviceId: string, channel: number, kind: DeviceEvent['kind']): void {
    this.push({ eventId: 0, at: new Date().toISOString(), deviceId, channel, kind, source: 'ai', result: 'zone' });
  }

  /** Rules of a removed device go with it. */
  forgetDevice(id: string): void {
    this.rules = this.rules.filter((r) => r.deviceId !== id);
  }

  /** Drops zone ids a channel no longer has. */
  pruneZones(deviceId: string, channel: number, keep: string[]): void {
    for (const r of this.rules) {
      const ai = r.rule.ai;
      if (r.deviceId === deviceId && r.channel === channel && ai?.zones?.length) {
        ai.zones = ai.zones.filter((z) => keep.includes(z));
        if (!ai.zones.length) delete ai.zones;
      }
    }
  }

  private push(c: AlertCheck): void {
    this.recent.unshift(c);
    if (this.recent.length > RECENT) this.recent.length = RECENT;
  }
}
