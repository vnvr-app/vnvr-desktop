// The mock of this area: the Go service's duplicate and delete rules, and
// "add to this computer" (internal/app/site_devices.go).

import { RpcError } from '../client.ts';
import { ErrorCode, type AddDeviceParams } from '../types.ts';
import { duplicateOf } from '../../lib/installer-shared/records/scope.ts';
import type { SiteBook } from './site.ts';

/* eslint-disable @typescript-eslint/no-explicit-any */
export function siteDeviceHandlers(book: SiteBook, addDevice: (p: AddDeviceParams) => unknown, save: (p: any) => unknown): Record<string, (p: any) => unknown> {
  return {
    'site.device.save': (p) => {
      const old = book.devices.find((d) => d.id === p.id);
      const same = old && ['serial', 'mac', 'host', 'port', 'projectId'].every((k) => (old[k] ?? '') === (p[k] ?? ''));
      const hit = same ? undefined : duplicateOf(book.devices, p);
      // Nothing is saved: the page asks first.
      if (hit && !p.force) return { device: { ...p, password: undefined, hasPassword: !!p.password }, duplicate: hit };
      return save(p);
    },
    'site.customer.delete': (p) => {
      if (book.projects.some((x) => x.customerId === p.id)) throw new RpcError(ErrorCode.Invalid, 'The customer still has projects');
      book.customers.splice(book.customers.findIndex((c) => c.id === p.id), 1);
      return {};
    },
    'site.device.addToComputer': (p) => {
      const d = book.devices.find((x) => x.id === p.id);
      if (!d) throw new RpcError(ErrorCode.NotFound, 'This device is not in the site book');
      if (!d.password) throw new RpcError(ErrorCode.Invalid, 'Save the password of this device first');
      if (d.vendor === 'xmeye' || (d.link === 'p2p' && d.vendor !== 'dahua')) throw new RpcError(ErrorCode.Unsupported, 'This kind of device cannot be added to this computer');
      const login = { username: d.user, password: d.password, name: d.name, vendor: d.vendor };
      return addDevice(d.link === 'p2p' ? { ...login, host: '', link: 'dahua-p2p', serial: d.serial } : { ...login, host: d.host, port: d.port });
    },
  };
}
