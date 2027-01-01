// The device list on the left of Live: recorders with their channels, camera
// groups (cameras the user gathered, shown like a recorder) and cameras on
// their own (one row, under their own name). A separate camera moves into its
// group; a channel of a recorder shows both there and under its recorder.

import type { Channel, Device, DeviceGroup } from '../core/types.ts';
import { fold } from './treeFilter.ts';
import { inOrder, keyOf } from './wall.ts';

/** Wall and menu ids of a camera group start with this (device ids never do). */
export const GROUP_PREFIX = 'g:';
export const groupUnitId = (groupId: string): string => GROUP_PREFIX + groupId;
export const isGroupUnit = (id: string | null | undefined): boolean => !!id && id.startsWith(GROUP_PREFIX);

/** A camera: a device with one channel (an RTSP link, a single IP camera). A recorder joins groups channel by channel. */
export const isCamera = (d: Pick<Device, 'channels'>): boolean => d.channels.length === 1;

/**
 * Names the only channel of every camera after the camera: the name the user
 * gave it is what lists, tiles and events show (the core does the same since
 * its schema 12; this covers older cores and Hubs).
 */
export function soloNames(devices: Device[]): Device[] {
  return devices.map((d) => (isCamera(d) && d.channels[0].name !== d.name ? { ...d, channels: [{ ...d.channels[0], name: d.name }] } : d));
}

/** A camera in a group: a separate one, or a channel of a recorder. */
export interface GroupCamera {
  device: Device;
  channel: Channel;
}

export type TreeEntry =
  /** A recorder (or a device of another Hub), with the channels shown. */
  | { kind: 'device'; device: Device; channels: Channel[] }
  /** A camera group with the cameras shown (all of them when not filtering). */
  | { kind: 'group'; group: DeviceGroup; cameras: GroupCamera[] }
  /** A camera on its own. */
  | { kind: 'camera'; device: Device };

/** Group id of a device, when that group exists and the device can be in one. */
const groupOf = (d: Device, groups: Map<string, DeviceGroup>): DeviceGroup | undefined =>
  d.groupId && !d.remote && isCamera(d) ? groups.get(d.groupId) : undefined;

/** The groups with their cameras: separate ones and channels, in the order of the devices. */
function gather(devices: Device[], groups: DeviceGroup[]): Map<string, GroupCamera[]> {
  const byId = new Map(groups.map((g) => [g.id, g]));
  const out = new Map<string, GroupCamera[]>(groups.map((g) => [g.id, []]));
  const wanted = groups.map((g) => ({ to: out.get(g.id)!, keys: new Set((g.channels ?? []).map((c) => keyOf(c.deviceId, c.channel))) }));
  for (const device of devices) {
    if (device.remote) continue;
    const own = groupOf(device, byId);
    if (own) out.get(own.id)!.push({ device, channel: device.channels[0] });
    if (isCamera(device)) continue;
    for (const channel of device.channels) {
      for (const w of wanted) if (w.keys.has(keyOf(device.id, channel.index))) w.to.push({ device, channel });
    }
  }
  return out;
}

/**
 * The list in order: each recorder and camera where it was added; a group
 * where its first camera was added (after the recorder, for a channel); empty
 * groups last, in the order made.
 */
export function treeEntries(devices: Device[], groups: DeviceGroup[]): TreeEntry[] {
  const byId = new Map(groups.map((g) => [g.id, g]));
  const cameras = gather(devices, groups);
  const out: TreeEntry[] = [];
  for (const d of devices) {
    if (!groupOf(d, byId)) out.push(isCamera(d) ? { kind: 'camera', device: d } : { kind: 'device', device: d, channels: d.channels });
    for (const g of groups) {
      const list = cameras.get(g.id)!;
      if (list[0]?.device === d) out.push({ kind: 'group', group: g, cameras: list });
    }
  }
  for (const g of groups) if (!cameras.get(g.id)!.length) out.push({ kind: 'group', group: g, cameras: [] });
  return out;
}

/** Lists a recorder's or group's cameras in the order dragged on its wall view (by unit id). */
export function arrange(entries: TreeEntry[], order: Record<string, string[]>): TreeEntry[] {
  const sorted = <T>(items: T[], key: (item: T) => string, saved: string[] | undefined): T[] => {
    if (!saved?.length) return items;
    const byKey = new Map(items.map((i) => [key(i), i]));
    return inOrder([...byKey.keys()], saved).map((k) => byKey.get(k)!);
  };
  return entries.map((e) => {
    if (e.kind === 'device') return { ...e, channels: sorted(e.channels, (c) => keyOf(e.device.id, c.index), order[e.device.id]) };
    if (e.kind === 'group') return { ...e, cameras: sorted(e.cameras, (c) => keyOf(c.device.id, c.channel.index), order[groupUnitId(e.group.id)]) };
    return e;
  });
}

/** Cameras of a group, in the order added. */
export const groupCameras = (devices: Device[], group: DeviceGroup): GroupCamera[] => gather(devices, [group]).get(group.id)!;

/**
 * Entries that match q (see treeFilter.ts): a recorder or group whose name
 * matches keeps all it has, otherwise only the cameras that match. Every
 * word must be found. An empty query keeps everything.
 */
export function filterTree(entries: TreeEntry[], q: string): TreeEntry[] {
  const words = fold(q).split(/\s+/).filter(Boolean);
  if (!words.length) return entries;
  const all = (text: string) => words.every((w) => fold(text).includes(w));
  const out: TreeEntry[] = [];
  for (const e of entries) {
    if (e.kind === 'camera') {
      if (all(`${e.device.name} ${e.device.host}`)) out.push(e);
    } else if (e.kind === 'group') {
      if (all(e.group.name)) out.push(e);
      else {
        const own = fold(e.group.name);
        const cameras = e.cameras.filter(({ device: d, channel: c }) => words.every((w) => fold(`${c.name} ${d.name} ${d.host}`).includes(w) || own.includes(w)));
        if (cameras.length) out.push({ ...e, cameras });
      }
    } else {
      const own = fold(`${e.device.name} ${e.device.host}`);
      if (all(own)) {
        out.push(e);
        continue;
      }
      // A word may name the recorder and the rest the camera: "kho cong".
      const channels = e.channels.filter((c) => {
        const ch = `ch${String(c.index).padStart(2, '0')} ch${c.index}`;
        return words.every((w) => fold(c.name).includes(w) || ch.split(' ').includes(w) || w === String(c.index) || own.includes(w));
      });
      if (channels.length) out.push({ ...e, channels });
    }
  }
  return out;
}

/** Cameras shown in the list, for the "found" count: one that is also in groups counts once. */
export function cameraCount(entries: TreeEntry[]): number {
  const keys = new Set<string>();
  for (const e of entries) {
    if (e.kind === 'device') for (const c of e.channels) keys.add(keyOf(e.device.id, c.index));
    else if (e.kind === 'group') for (const c of e.cameras) keys.add(keyOf(c.device.id, c.channel.index));
    else keys.add(keyOf(e.device.id, e.device.channels[0]?.index ?? 1));
  }
  return keys.size;
}
