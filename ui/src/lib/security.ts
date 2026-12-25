// Plain-language copy and counts for the security health check. The core
// sends English text too; the UI shows its own copy by finding id so every
// sentence is a literal t() key (and falls back to the core's text for ids
// this version does not know).

import { t } from './i18n.svelte.ts';
import type { DeviceSecurity, SecurityAction, SecurityFinding, SecuritySeverity } from '../core/index.ts';

export interface FindingCopy {
  title: string;
  detail: string;
  fix: string;
}

const rank: Record<SecuritySeverity, number> = { info: 1, warn: 2, critical: 3 };

export function bySeverity(a: SecurityFinding, b: SecurityFinding): number {
  return rank[b.severity] - rank[a.severity];
}

/** Short summaries of the bundled CVEs (core/internal/security/vulns.json). */
function cveSummary(id: string, fallback: string): string {
  switch (id) {
    case 'CVE-2021-36260': return t('Anyone who can reach the web port can run commands on the camera without logging in.');
    case 'CVE-2017-7921': return t('A crafted address gives admin access to settings and pictures without a password.');
    case 'CVE-2021-33044':
    case 'CVE-2021-33045': return t('A crafted login lets anyone who can reach the device log in without the password.');
    case 'CVE-2020-9502': return t('Session ids can be guessed, so someone on the network can take over a logged-in session.');
    case 'CVE-2019-3948': return t('The talk-back audio needs no login, so anyone who can reach the device can listen to its microphone.');
    case 'CVE-2017-7927': return t('The device accepts the password hash instead of the password, so a leaked hash is enough to log in.');
  }
  return fallback;
}

export function findingCopy(f: SecurityFinding): FindingCopy {
  const p = f.params ?? {};
  switch (f.id) {
    case 'p2p':
      return f.action || !f.detail?.startsWith('VNVR')
        ? {
            title: t('Vendor cloud (P2P) is on'),
            detail: t("Your device is reachable through the vendor's cloud ({service}). That's fine if you use the vendor app; choose LAN only if you don't.", { service: p.service ?? 'P2P' }),
            fix: t("To view cameras away from home without the vendor's cloud, use VNVR Hub."),
          }
        : {
            title: t('Vendor cloud (P2P) is on'),
            detail: t("VNVR reaches this device through the vendor's cloud ({service}), so it stays on.", { service: p.service ?? 'P2P' }),
            fix: t("Nothing to do. To stop using the vendor's cloud, add the device by its address in your network and use VNVR Hub away from home."),
          };
    case 'upnp':
      return p.ports
        ? {
            title: t('UPnP opened ports on your router'),
            detail: t('The device asked your router to open these ports to the internet: {ports}.', { ports: p.ports }),
            fix: t('Turn UPnP off on the device. If you want a port open, forward it on the router yourself.'),
          }
        : {
            title: t('UPnP can open ports on your router'),
            detail: t('The device can ask your router to open ports to the internet without you seeing it.'),
            fix: t('Turn UPnP off on the device. If you want a port open, forward it on the router yourself.'),
          };
    case 'password.default':
      return {
        title: t('The device uses a factory default password'),
        detail: t('Default passwords are published. Anyone who can reach the device can log in with it.'),
        fix: t("Change the password on the device to a long one you don't use elsewhere, then update it in VNVR."),
      };
    case 'password.weak':
      return {
        title: t('The device password is easy to guess'),
        detail: t('It is short, common, only digits or the same as the user name.'),
        fix: t("Change the password on the device to a long one you don't use elsewhere, then update it in VNVR."),
      };
    case 'telnet':
      return {
        title: t('Telnet is open'),
        detail: t('Telnet sends passwords unencrypted and is a common way for botnets to take over cameras.'),
        fix: t('Turn Telnet off in the device settings. If there is no setting for it, update the firmware.'),
      };
    case 'ssh':
      return {
        title: t('SSH is open'),
        detail: t('SSH lets anyone with the password run commands on the device. Keep it on only if someone needs it.'),
        fix: t('Turn SSH off in the device settings if nobody uses it.'),
      };
    case 'http':
      return {
        title: t("The device's web page uses plain HTTP"),
        detail: t('Passwords typed into it can be read by others on the same network.'),
        fix: t("Turn on HTTPS in the device's network settings if it has it."),
      };
    case 'onvif.anonymous':
      return {
        title: t('ONVIF works without a password'),
        detail: t("Anyone on your network can read the device's settings and video addresses through ONVIF."),
        fix: t('Turn on ONVIF authentication in the device settings (often under Network or Security).'),
      };
  }
  if (f.id.startsWith('firmware.')) {
    const vars = { cve: p.cve ?? f.id.slice(9), cvss: p.cvss ?? '', before: p.before ?? '', build: p.build ?? '' };
    const summary = cveSummary(vars.cve, p.summary ?? '');
    const what = f.uncertain
      ? t("{cve} (severity score {cvss}) affects some models with firmware built before {before}. This device's firmware was built on {build}; check the advisory for your model.", vars)
      : t("{cve} (severity score {cvss}) affects firmware built before {before}. This device's firmware was built on {build}.", vars);
    return {
      title: f.uncertain ? t('Firmware may have a known vulnerability') : t('Firmware with a known vulnerability'),
      detail: summary ? `${summary} ${what}` : what,
      fix: t("Update the firmware from the vendor's support site. The advisory lists the fixed version for each model."),
    };
  }
  // A finding this UI does not know yet: the core's English.
  return { title: f.title, detail: fill(f.detail ?? '', p), fix: fill(f.fix, p) };
}

function fill(s: string, p: Record<string, string>): string {
  return s.replace(/\{(\w+)\}/g, (m, k: string) => p[k] ?? m);
}

export function severityLabel(s: SecuritySeverity): string {
  switch (s) {
    case 'critical': return t('Critical');
    case 'warn': return t('Warning');
    default: return t('Info');
  }
}

/** vn-badge modifier: info is neutral, never a status colour on its own. */
export function severityBadge(s: SecuritySeverity): string {
  return s === 'critical' ? 'vn-badge--danger' : s === 'warn' ? 'vn-badge--warn' : '';
}

export interface ActionCopy {
  button: string;
  title: string;
  body: string;
  stops: string;
  confirm: string;
}

/** The confirm dialog of a fix: what changes and what stops working. */
export function actionCopy(a: SecurityAction, service?: string): ActionCopy {
  if (a === 'p2p.off')
    return {
      button: t('Switch to LAN only'),
      title: t('Switch to LAN only?'),
      body: t('VNVR turns off the vendor cloud ({service}) on the device. You can turn it back on in the device settings.', { service: service ?? 'P2P' }),
      stops: t("The vendor's phone app and anyone viewing through the vendor's cloud can no longer reach the device. VNVR on this network keeps working; to view away from home, use VNVR Hub."),
      confirm: t('Turn off the vendor cloud'),
    };
  return {
    button: t('Turn UPnP off'),
    title: t('Turn UPnP off?'),
    body: t('VNVR turns off UPnP on the device, so it stops asking the router to open ports. Ports already open may stay open on the router until it restarts or you remove them there.'),
    stops: t('Apps that reach the device from the internet through those ports (for example by DDNS) stop working, unless you forward the ports on the router yourself.'),
    confirm: t('Turn UPnP off'),
  };
}

/** Findings that count: not kept as they are. */
export function openFindings(r: DeviceSecurity | undefined): SecurityFinding[] {
  return (r?.findings ?? []).filter((f) => !f.acknowledged);
}

export interface SecurityCounts {
  critical: number;
  warn: number;
  info: number;
  total: number;
}

export function countFindings(list: (DeviceSecurity | undefined)[]): SecurityCounts {
  const c = { critical: 0, warn: 0, info: 0, total: 0 };
  for (const r of list) for (const f of openFindings(r)) {
    c[f.severity]++;
    c.total++;
  }
  return c;
}
