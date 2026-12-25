// The site book in the mock core: the same rules as the Go service for what
// the pages show first (save, delete, assign, passwords never answered).
// Areas add their own methods in site-devices.ts, site-field.ts and
// site-handover.ts.

import type { AddDeviceParams } from '../types.ts';
import { siteDeviceHandlers } from './site-devices.ts';
import { siteFieldHandlers } from './site-field.ts';
import { siteHandoverHandlers } from './site-handover.ts';

/* eslint-disable @typescript-eslint/no-explicit-any */
export interface SiteBook {
  customers: any[];
  projects: any[];
  devices: any[];
  activeProjectId: string | null;
  prices: any[];
  models: any[];
  checklists: any[];
  documents: any[];
}

export function siteHandlers(addDevice: (p: AddDeviceParams) => unknown): Record<string, (p: any) => unknown> {
  const book: SiteBook = { customers: [], projects: [], devices: [], activeProjectId: null, prices: [], models: [], checklists: [], documents: [] };
  let next = 0;
  const id = () => `mock-${++next}`;
  const answer = <T>(v: T): T => structuredClone(v);
  const device = ({ password, ...d }: any) => ({ ...d, hasPassword: !!password });

  const upsert = (list: any[], v: any, fresh: object) => {
    const i = list.findIndex((x) => x.id === v.id);
    if (i >= 0) return (list[i] = { ...list[i], ...v });
    const made = { ...fresh, ...v, id: v.id || id() };
    list.push(made);
    return made;
  };
  const drop = (list: any[], key: string) => {
    const i = list.findIndex((x) => x.id === key);
    if (i >= 0) list.splice(i, 1);
  };

  const handlers: Record<string, (p: any) => unknown> = {
    'site.store.snapshot': () => {
      const { documents: _, ...rest } = book;
      return answer({ ...rest, devices: book.devices.map(device) });
    },
    'site.customer.save': (p) => answer(upsert(book.customers, p, { createdAt: Date.now() })),
    'site.customer.delete': (p) => {
      drop(book.customers, p.id);
      for (const pr of book.projects.filter((x) => x.customerId === p.id)) drop(book.projects, pr.id);
      return {};
    },
    'site.project.save': (p) => answer(upsert(book.projects, p, { status: 'quote', warrantyMonths: 12, revision: 0, dirty: false, createdAt: Date.now() })),
    'site.project.delete': (p) => {
      drop(book.projects, p.id);
      for (const d of book.devices) if (d.projectId === p.id) delete d.projectId;
      return {};
    },
    'site.project.setActive': (p) => {
      book.activeProjectId = p.id || null;
      return {};
    },
    'site.device.save': ({ force: _, clearPassword, hasPassword: __, ...d }) => {
      if (!d.password) {
        if (clearPassword) d.password = '';
        else delete d.password;
      }
      return answer({ device: device(upsert(book.devices, d, { addedAt: Date.now(), password: '', user: '' })) });
    },
    'site.device.delete': (p) => {
      drop(book.devices, p.id);
      return {};
    },
    'site.device.assign': (p) => {
      for (const d of book.devices) if ((p.ids ?? [p.id]).includes(d.id)) d.projectId = p.projectId || undefined;
      return {};
    },
    'site.price.save': (p) => answer(upsert(book.prices, p, {})),
    'site.price.delete': (p) => (drop(book.prices, p.id), {}),
    'site.checklist.save': (p) => {
      const list = { ...p, id: p.id ?? `list-${Date.now()}` };
      drop(book.checklists, list.id);
      book.checklists.push(list);
      return answer(list);
    },
    'site.checklist.delete': (p) => (drop(book.checklists, p.id), {}),
    'site.model.save': (p) => answer(upsert(book.models, p, {})),
    'site.model.delete': (p) => (drop(book.models, p.id), {}),
    'site.doc.save': (p) => answer(upsert(book.documents, { ...p, at: Date.now() }, {})),
    'site.doc.list': (p) => answer({ documents: book.documents.filter((d) => !p?.projectId || d.projectId === p.projectId) }),
    'site.doc.delete': (p) => (drop(book.documents, p.id), {}),
    ...siteFieldHandlers(book),
    ...siteHandoverHandlers(book),
  };
  return { ...handlers, ...siteDeviceHandlers(book, addDevice, handlers['site.device.save']!) };
}
