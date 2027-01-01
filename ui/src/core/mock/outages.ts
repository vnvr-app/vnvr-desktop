// The demo's watch for lost connections: one recorder camera and one device
// are lost, and there is a little history.

import type { Device, Outage, OutageConfig, OutageDevice, Outages } from '../types.ts';
import { ErrorCode } from '../types.ts';
import { RpcError } from '../client.ts';

const MIN = 60_000;

export class MockOutages {
  config: OutageConfig = { enabled: true, waitSec: 120, send: false, to: [], offDevices: [], offCameras: [] };
  private start = Date.now();

  constructor(
    private devices: () => Device[],
    private changed: () => void,
  ) {}

  private ago(min: number): string {
    return new Date(this.start - min * MIN).toISOString();
  }

  get(): Outages {
    const list = this.devices();
    const recorder = list.find((d) => d.channels.length > 3);
    const single = list.find((d) => d.channels.length === 1);
    const devices = list.map((d): OutageDevice => {
      const off = !this.config.enabled || this.config.offDevices.includes(d.id);
      const lost = d === single;
      return {
        id: d.id,
        name: d.name,
        state: off ? 'off' : lost ? 'lost' : 'ok',
        since: !off && lost ? this.ago(47) : undefined,
        cameras:
          d.channels.length < 2
            ? []
            : d.channels.map((c) => {
                const not = off || this.config.offCameras.some((x) => x.deviceId === d.id && x.channel === c.index);
                const gone = d === recorder && c.index === 3;
                return { channel: c.index, name: c.name, state: not ? 'off' : gone ? 'lost' : 'ok', since: !not && gone ? this.ago(12) : undefined };
              }),
      };
    });
    return structuredClone({ config: this.config, status: { checked: new Date().toISOString(), devices, other: [] } });
  }

  history(p: { before?: number; limit?: number }): { items: Outage[]; more: boolean } {
    const list = this.devices();
    const r = list.find((d) => d.channels.length > 3);
    const s = list.find((d) => d.channels.length === 1);
    const all: Outage[] = [];
    let id = 40;
    if (r) all.push({ id: id--, kind: 'camera', deviceId: r.id, channel: 3, device: r.name, camera: r.channels[2].name, start: this.ago(12) });
    if (s) all.push({ id: id--, kind: 'device', deviceId: s.id, device: s.name, cameras: 1, start: this.ago(47) });
    all.push({ id: id--, kind: 'vnvr', device: 'VNVR', start: this.ago(60 * 27 + 95), end: this.ago(60 * 27) });
    if (r) all.push({ id: id--, kind: 'device', deviceId: r.id, device: r.name, cameras: r.channels.length, start: this.ago(60 * 50 + 18), end: this.ago(60 * 50) });
    const rest = all.filter((x) => !p?.before || x.id < p.before);
    const limit = p?.limit || 50;
    return { items: rest.slice(0, limit), more: rest.length > limit };
  }

  set(c: OutageConfig): Outages {
    if (c.send && !c.to.length) throw new RpcError(ErrorCode.Invalid, 'Nobody to send to');
    this.config = structuredClone(c);
    this.changed();
    return this.get();
  }
}
