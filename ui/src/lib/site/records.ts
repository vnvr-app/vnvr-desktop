// What the customer, project and device pages work out from the site book. Pure.

import { duplicateOf } from '../installer-shared/records/scope.ts';
import type { Customer, Project, ProjectStatus } from '../installer-shared/records/types.ts';
import type { Device as OwnDevice } from '../../core/types.ts';
import type { SiteDevice, SiteSnapshot } from './store.svelte.ts';

export const STATUSES: ProjectStatus[] = ['quote', 'booked', 'doing', 'done'];

/** Lower case without Vietnamese marks, so "duyen" finds "Duyên". */
export const plain = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/g, 'd').replace(/Đ/g, 'D').toLowerCase();

export interface CustomerRow {
  customer: Customer;
  projects: Project[];
  devices: SiteDevice[];
}

/** Customers matching the search and status, newest first. */
export function customerRows(s: SiteSnapshot, query: string, status: ProjectStatus | 'all'): CustomerRow[] {
  const q = plain(query.trim());
  return s.customers
    .map((customer) => {
      const projects = s.projects.filter((p) => p.customerId === customer.id);
      const devices = s.devices.filter((d) => !d.removedAt && projects.some((p) => p.id === d.projectId));
      return { customer, projects, devices };
    })
    .filter(({ customer: c, projects }) => (status === 'all' || projects.some((p) => p.status === status))
      && (!q || plain([c.name, c.phone, c.address, ...projects.flatMap((p) => [p.name, p.address])].join(' ')).includes(q)))
    .sort((a, b) => b.customer.createdAt - a.customer.createdAt);
}

/** Devices in no project that are not the installer's own. */
export const unassignedOf = (devices: SiteDevice[]) => devices.filter((d) => !d.projectId && !d.mine && !d.removedAt);

export const cameraCount = (devices: SiteDevice[]) =>
  devices.reduce((n, d) => n + ((d.cached as { channels?: unknown[] } | undefined)?.channels?.length || 1), 0);

export const whereText = (d: Pick<SiteDevice, 'link' | 'serial' | 'host' | 'port'>) =>
  d.link === 'p2p' ? `P2P · ${d.serial ?? ''}` : `${d.host}:${d.port || 80}`;

/** Whether this computer's own device list already has this site device. */
export function onComputer(d: SiteDevice, own: OwnDevice[]): boolean {
  return own.some((o) => {
    if (o.remote) return false;
    if (d.link === 'p2p') return !!d.serial && o.cloudSerial?.toUpperCase() === d.serial.toUpperCase();
    return !o.link && !!d.host && o.host.toLowerCase() === d.host.toLowerCase() && (o.port || 80) === (d.port || 80);
  });
}

/**
 * The device already recorded as the one being typed. An edit that leaves the
 * address and project alone is not checked, as in the core.
 */
export function recordedAs(list: SiteDevice[], next: Partial<SiteDevice>, old?: SiteDevice): SiteDevice | undefined {
  const id = (d: Partial<SiteDevice>) => [d.serial, d.mac, d.host?.toLowerCase(), d.link === 'address' ? d.port || 80 : 0, d.projectId ?? ''].join('\0');
  if (old && id(old) === id(next)) return undefined;
  const hit = duplicateOf(list as never, next as never);
  return hit ? list.find((d) => d.id === hit.id) : undefined;
}
