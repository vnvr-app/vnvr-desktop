// Adding several scanned devices with one login: which of them can be added
// this way, what is sent for each, and the queue.

import type { AddDeviceParams, Found } from '../core/types.ts';
import { emptyForm, fromFound, toParams, validate } from './device-form.ts';
import { patternName } from './installer.ts';

export const foundKey = (f: Found): string => `${f.host}:${f.port ?? 80}`;

export interface Shared {
  username: string;
  password: string;
  /** '' for none. */
  groupId: string;
  /** Names the devices in turn ({n}, {nn}, {host}); '' keeps the model. */
  pattern: string;
  startNumber: number;
}

/** null when the device needs more than a login: a stream address of its own,
 *  or a password set on it first. */
export function batchParams(f: Found, shared: Shared, index: number): AddDeviceParams | null {
  if (f.hub || f.activated === false) return null;
  const form = fromFound(f, { ...emptyForm(), username: shared.username, password: shared.password, groupId: shared.groupId });
  form.name = patternName(shared.pattern, shared.startNumber + index, f.host) || form.name;
  // The user name is asked for once, for all of them.
  const errors = validate({ ...form, username: form.username || 'admin' });
  return Object.keys(errors).length ? null : { ...toParams(form), source: 'scan' };
}

export const batchable = (f: Found): boolean => batchParams(f, { username: 'admin', password: '', groupId: '', pattern: '', startNumber: 1 }, 0) !== null;

export type BatchState = { state: 'waiting' | 'adding' | 'added' } | { state: 'failed'; error: unknown };

/**
 * Adds one at a time, so a slow or refusing device is seen for itself; a
 * failure does not stop the rest. Each device is asked once.
 */
export async function runBatch(
  devices: Found[],
  shared: Shared,
  add: (p: AddDeviceParams) => Promise<unknown>,
  report: (key: string, s: BatchState) => void,
  stopped: () => boolean = () => false,
): Promise<{ added: number; failed: number }> {
  return runQueue(devices.filter(batchable), foundKey, (f, i) => add(batchParams(f, shared, i)!), report, stopped);
}

/** The queue of runBatch, for any kind of item. */
export async function runQueue<T, K>(
  items: T[],
  keyOf: (item: T) => K,
  add: (item: T, index: number) => Promise<unknown>,
  report: (key: K, s: BatchState) => void,
  stopped: () => boolean = () => false,
): Promise<{ added: number; failed: number }> {
  for (const f of items) report(keyOf(f), { state: 'waiting' });
  let added = 0;
  let failed = 0;
  for (const [i, f] of items.entries()) {
    if (stopped()) break;
    const key = keyOf(f);
    report(key, { state: 'adding' });
    try {
      await add(f, i);
      added++;
      report(key, { state: 'added' });
    } catch (error) {
      failed++;
      report(key, { state: 'failed', error });
    }
  }
  return { added, failed };
}
