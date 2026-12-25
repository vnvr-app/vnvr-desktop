// Security health check in the mock core: made-up facts per device, the same
// findings the core builds (core/internal/security/audit.go), and fixes that
// only change this mock state.

import { RpcError } from '../client.ts';
import { ErrorCode, type Device, type DeviceSecurity, type Notification, type SecurityAction, type SecurityFinding, type SecurityResult } from '../types.ts';

interface Facts {
  p2p?: { service: string; on: boolean };
  upnp?: { on: boolean; ports: string };
  password?: 'default' | 'weak';
  cve?: { id: string; cvss: string; before: string; build: string; uncertain: boolean; links: { label: string; url: string }[] };
  telnet?: boolean;
  http?: boolean;
  fixable: boolean;
  viaCloud: boolean;
}

function factsFor(d: Device): Facts {
  const viaCloud = d.link === 'dahua-p2p';
  switch (d.info.vendor) {
    case 'hikvision':
      return { p2p: { service: 'Hik-Connect', on: true }, upnp: { on: true, ports: '8080→80 (HTTP), 8000 (SERVER)' }, http: true, fixable: true, viaCloud };
    case 'dahua':
      return {
        p2p: { service: 'Easy4IP', on: true },
        upnp: { on: false, ports: '' },
        password: 'weak',
        cve: {
          id: 'CVE-2021-33045', cvss: '9.8', before: '2021-07-17', build: '2021-03-10', uncertain: true,
          links: [{ label: 'NVD', url: 'https://nvd.nist.gov/vuln/detail/CVE-2021-33045' }],
        },
        telnet: !viaCloud,
        fixable: true,
        viaCloud,
      };
    case 'onvif':
      return { http: true, fixable: false, viaCloud };
    default:
      return { fixable: false, viaCloud };
  }
}

const rank = { info: 1, warn: 2, critical: 3 } as const;

export class MockSecurity {
  private readonly facts = new Map<string, Facts>();
  private readonly results = new Map<string, DeviceSecurity>();
  private readonly acks = new Map<string, Set<string>>();
  private lastRunAt: string | undefined;

  constructor(
    private readonly devices: () => Device[],
    private readonly emit: (n: Notification) => void,
  ) {}

  readonly handlers = {
    'security.report': (p: { deviceId?: string }) => this.result(this.pick(p?.deviceId).flatMap((d) => (this.results.has(d.id) ? [this.withAcks(this.results.get(d.id)!)] : []))),
    'security.audit': (p: { deviceId?: string }) => {
      const list = this.pick(p?.deviceId).map((d) => this.audit(d));
      if (!p?.deviceId) this.lastRunAt = new Date().toISOString();
      const r = this.result(list);
      this.emit({ method: 'security.changed', params: r });
      return r;
    },
    'security.fix': (p: { deviceId: string; action: SecurityAction }) => {
      const d = this.device(p?.deviceId);
      if (p.action !== 'upnp.off' && p.action !== 'p2p.off') throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      const f = this.factsOf(d);
      if (!f.fixable) throw new RpcError(ErrorCode.Unsupported, 'Not supported by this device');
      if (p.action === 'p2p.off' && f.viaCloud)
        throw new RpcError(ErrorCode.Invalid, "VNVR reaches this device through the vendor's cloud, so P2P cannot be turned off from here");
      if (p.action === 'upnp.off' && f.upnp) f.upnp = { on: false, ports: '' };
      if (p.action === 'p2p.off' && f.p2p) f.p2p = { ...f.p2p, on: false };
      const r = this.audit(d);
      this.emit({ method: 'security.changed', params: this.result([r]) });
      return { device: r };
    },
    'security.ack': (p: { deviceId: string; findingId: string; ack: boolean }) => {
      const d = this.device(p?.deviceId);
      const r = this.results.get(d.id);
      const f = r?.findings.find((x) => x.id === p.findingId);
      if (!r || !f) throw new RpcError(ErrorCode.NotFound, 'Finding not found');
      const set = this.acks.get(d.id) ?? new Set<string>();
      if (p.ack) set.add(fingerprint(f));
      else set.delete(fingerprint(f));
      this.acks.set(d.id, set);
      const out = this.withAcks(r);
      this.emit({ method: 'security.changed', params: this.result([out]) });
      return { device: out };
    },
  };

  forget(id: string): void {
    this.results.delete(id);
    this.acks.delete(id);
    this.facts.delete(id);
  }

  private pick(id?: string): Device[] {
    return id ? [this.device(id)] : this.devices().filter((d) => !d.remote);
  }

  private device(id: string | undefined): Device {
    const d = this.devices().find((x) => x.id === id);
    if (!d) throw new RpcError(ErrorCode.NotFound, 'Device not found');
    return d;
  }

  private factsOf(d: Device): Facts {
    let f = this.facts.get(d.id);
    if (!f) this.facts.set(d.id, (f = factsFor(d)));
    return f;
  }

  private result(devices: DeviceSecurity[]): SecurityResult {
    return {
      devices: structuredClone(devices),
      ...(this.lastRunAt ? { lastRunAt: this.lastRunAt } : {}),
      nextRunAt: new Date(Date.now() + 20 * 3600e3).toISOString(),
    };
  }

  private withAcks(r: DeviceSecurity): DeviceSecurity {
    const set = this.acks.get(r.deviceId);
    return { ...r, findings: r.findings.map((f) => ({ ...f, acknowledged: set?.has(fingerprint(f)) || undefined })) };
  }

  private audit(d: Device): DeviceSecurity {
    const f = this.factsOf(d);
    const out: SecurityFinding[] = [];
    const checked: string[] = [];
    if (f.p2p) {
      checked.push('p2p');
      if (f.p2p.on)
        out.push({
          id: 'p2p', severity: 'info', title: 'Vendor cloud (P2P) is on',
          detail: f.viaCloud ? "VNVR reaches this device through the vendor's cloud ({service}), so it stays on." : "Your device is reachable through the vendor's cloud ({service}). That's fine if you use the vendor app; choose LAN only if you don't.",
          fix: "To view cameras away from home without the vendor's cloud, use VNVR Hub.",
          params: { service: f.p2p.service },
          ...(f.fixable && !f.viaCloud ? { action: 'p2p.off' as const } : {}),
        });
    }
    if (f.upnp) {
      checked.push('upnp');
      if (f.upnp.on)
        out.push({
          id: 'upnp', severity: 'warn', title: 'UPnP opened ports on your router',
          detail: 'The device asked your router to open these ports to the internet: {ports}.',
          fix: 'Turn UPnP off on the device. If you want a port open, forward it on the router yourself.',
          params: { ports: f.upnp.ports }, ...(f.fixable ? { action: 'upnp.off' as const } : {}),
        });
    }
    checked.push('password');
    if (f.password === 'weak')
      out.push({ id: 'password.weak', severity: 'warn', title: 'The device password is easy to guess', detail: 'It is short, common, only digits or the same as the user name.', fix: "Change the password on the device to a long one you don't use elsewhere, then update it in VNVR." });
    if (f.cve) {
      checked.push('firmware');
      out.push({
        id: `firmware.${f.cve.id}`, severity: 'critical', title: 'Firmware may have a known vulnerability',
        detail: "{cve} (severity score {cvss}) affects some models with firmware built before {before}. This device's firmware was built on {build}; check the advisory for your model.",
        fix: "Update the firmware from the vendor's support site. The advisory lists the fixed version for each model.",
        params: { cve: f.cve.id, cvss: f.cve.cvss, before: f.cve.before, build: f.cve.build, kev: 'true' },
        links: f.cve.links, uncertain: f.cve.uncertain,
      });
    }
    if (!f.viaCloud) {
      checked.push('ports', 'onvif');
      if (f.telnet) out.push({ id: 'telnet', severity: 'warn', title: 'Telnet is open', detail: 'Telnet sends passwords unencrypted and is a common way for botnets to take over cameras.', fix: 'Turn Telnet off in the device settings. If there is no setting for it, update the firmware.' });
      if (f.http) out.push({ id: 'http', severity: 'info', title: "The device's web page uses plain HTTP", detail: 'Passwords typed into it can be read by others on the same network.', fix: "Turn on HTTPS in the device's network settings if it has it." });
    }
    out.sort((a, b) => rank[b.severity] - rank[a.severity]);
    const r: DeviceSecurity = { deviceId: d.id, checkedAt: new Date().toISOString(), findings: out, checked };
    this.results.set(d.id, r);
    return this.withAcks(r);
  }
}

function fingerprint(f: SecurityFinding): string {
  const p = Object.entries(f.params ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([k, v]) => `${k}=${v}`);
  return [f.id, f.severity, ...p].join('|');
}
