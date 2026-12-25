// Tools page helpers: grouping, search and actions for
// the hosts a Tools scan returns.
import type { Found, NetHost } from '../core/index.ts';
import { lanBrand, VENDOR_LABELS } from './device-form.ts';
import { passwordProblem } from './device-config.ts';

export type ToolsFilter = 'all' | 'cameras' | 'other';

/** A factory-new device VNVR can give a password (Hikvision by address, Dahua by MAC). */
export const activatable = (h: NetHost): boolean =>
  h.activated === false && (h.vendor === 'hikvision' || (h.vendor === 'dahua' && !!h.mac));

/** Activation password check: the device-config rules, plus Hikvision's 16-character limit. */
export function activationProblem(h: NetHost, pw: string): string {
  const p = passwordProblem(pw, 'admin');
  if (p) return p;
  if (h.vendor === 'hikvision' && pw.length > 16) return 'Hikvision devices take 8 to 16 characters.';
  return '';
}

/** Cameras and recorders can be opened in VNVR. */
export const configurable = (h: NetHost): boolean => h.kind === 'camera' || h.kind === 'recorder';

export function filterHosts(hosts: NetHost[], filter: ToolsFilter, query: string): NetHost[] {
  const q = query.trim().toLowerCase();
  return hosts.filter((h) => {
    if (filter === 'cameras' && !configurable(h)) return false;
    if (filter === 'other' && configurable(h)) return false;
    if (!q) return true;
    return [h.ip, h.mac, h.maker, h.hostname, h.model, h.serial, h.vendor, h.brand].some((v) => v?.toLowerCase().includes(q));
  });
}

/** The device's own web page, when it seems to have one. */
export function webUrl(h: NetHost): string | null {
  if (h.self) return null;
  const ports = h.ports ?? [];
  if (configurable(h) && h.port) return h.port === 443 ? `https://${h.ip}` : h.port === 80 ? `http://${h.ip}` : `http://${h.ip}:${h.port}`;
  if (ports.includes(80)) return `http://${h.ip}`;
  if (ports.includes(443)) return `https://${h.ip}`;
  if (ports.includes(8080)) return `http://${h.ip}:8080`;
  return null;
}

/** Main line of a row: model or host name, then the vendor. */
export function hostTitle(h: NetHost, unknown: string): string {
  const name = h.model || h.hostname || h.maker || unknown;
  const brand = h.brand ? lanBrand(h.brand)?.label : undefined;
  const vendor = brand ?? (h.vendor && h.vendor !== 'onvif' ? VENDOR_LABELS[h.vendor] : undefined);
  return vendor && !name.toLowerCase().includes(vendor.toLowerCase()) ? `${name} · ${vendor}` : name;
}

/** The scan row as the Add device dialog's Found. */
export function toFound(h: NetHost): Found {
  const via = h.via.find((v): v is Found['via'] => v === 'onvif' || v === 'sadp' || v === 'dhip' || v === 'port') ?? 'port';
  return { via, vendor: h.vendor, host: h.ip, port: h.port, mac: h.mac, model: h.model, serial: h.serial, interface: h.interface ?? '', activated: h.activated, brand: h.brand };
}

export function countKinds(hosts: NetHost[]): { cameras: number; other: number } {
  const cameras = hosts.filter(configurable).length;
  return { cameras, other: hosts.length - cameras };
}
