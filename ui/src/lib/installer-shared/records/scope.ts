// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// Which project a camera source belongs to, and what a project filter shows. Pure.

import type { Device, Duplicate, Snapshot } from './types.ts';

/** A project id, 'all', or 'none': cameras in no project (mine, unassigned, other Hubs). */
export type Filter = string;

/** `hubId` "direct" is a device added on this phone; else a paired Hub, which a project may hold. */
export function projectOf(s: Snapshot, hubId: string, deviceId: string): string | undefined {
  if (hubId === 'direct') return s.devices.find((d) => d.id === deviceId && !d.removedAt)?.projectId;
  return s.projects.find((p) => p.hubId === hubId)?.id;
}

export function inFilter(s: Snapshot, filter: Filter, hubId: string, deviceId: string): boolean {
  if (filter === 'all') return true;
  return (projectOf(s, hubId, deviceId) ?? 'none') === filter;
}

/**
 * A device already recorded as this one: by serial, then MAC, then (host, port) within the
 * same project (the same LAN address at two customers is not a duplicate).
 */
export function duplicateOf(list: Device[], d: Partial<Device>): Duplicate | undefined {
  const others = list.filter((x) => x.id !== d.id && !x.removedAt);
  const same = (a?: string, b?: string) => !!a && !!b && a.trim().toLowerCase() === b.trim().toLowerCase();
  const hit = others.find((x) => same(x.serial, d.serial))
    ?? others.find((x) => same(x.mac, d.mac))
    ?? others.find((x) => same(x.host, d.host) && (x.port ?? 0) === (d.port ?? 0) && (x.projectId ?? null) === (d.projectId ?? null));
  return hit ? { id: hit.id, projectId: hit.projectId ?? null } : undefined;
}
