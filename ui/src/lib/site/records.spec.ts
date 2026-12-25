import { describe, expect, it } from 'vitest';
import { customerRows, onComputer, recordedAs, unassignedOf } from './records.ts';
import type { SiteDevice, SiteSnapshot } from './store.svelte.ts';

const dev = (o: Partial<SiteDevice>) => ({ id: 'a', name: 'Gate', link: 'address', vendor: 'onvif', host: '192.168.1.5', port: 80, user: 'admin', hasPassword: true, addedAt: 0, ...o }) as SiteDevice;

const book = {
  customers: [{ id: 'c1', name: 'Chị Duyên', createdAt: 1 }, { id: 'c2', name: 'Anh Nam', phone: '0901', createdAt: 2 }],
  projects: [{ id: 'p1', customerId: 'c1', name: 'Shop', status: 'booked' }],
  devices: [dev({ projectId: 'p1' }), dev({ id: 'b' }), dev({ id: 'c', mine: true })],
} as unknown as SiteSnapshot;

describe('site records', () => {
  it('searches without Vietnamese marks and filters by status, newest first', () => {
    expect(customerRows(book, '', 'all').map((r) => r.customer.id)).toEqual(['c2', 'c1']);
    expect(customerRows(book, 'duyen', 'all').map((r) => r.customer.id)).toEqual(['c1']);
    expect(customerRows(book, '', 'booked').map((r) => r.customer.id)).toEqual(['c1']);
  });
  it('lists what waits for a project', () => {
    expect(unassignedOf(book.devices).map((d) => d.id)).toEqual(['b']);
  });
  it('finds a device already on this computer', () => {
    expect(onComputer(dev({ port: 0 }), [{ host: '192.168.1.5', port: 80 }] as never)).toBe(true);
    expect(onComputer(dev({}), [{ host: '192.168.1.5', port: 8000 }] as never)).toBe(false);
    expect(onComputer(dev({ link: 'p2p', serial: 'ab12cd34' }), [{ host: '', port: 0, link: 'dahua-p2p', cloudSerial: 'AB12CD34' }] as never)).toBe(true);
  });
  it('warns about a duplicate only in the same project, and not for an untouched edit', () => {
    expect(recordedAs(book.devices, dev({ id: undefined, projectId: 'p1' }))?.id).toBe('a');
    expect(recordedAs(book.devices, dev({ id: undefined, projectId: 'p2' }))).toBeUndefined();
    expect(recordedAs(book.devices, book.devices[0], book.devices[0])).toBeUndefined();
  });
});
