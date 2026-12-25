// Handover and backup of the site book in the mock core: the same refusals a
// screen has to show, a made-up package and file paths. Nothing is sealed, sent
// or written; a restore changes nothing.

import { RpcError } from '../client.ts';
import { ErrorCode } from '../types.ts';
import type { SiteBook } from './site.ts';

const RECEIVER = '1234 5678 9012 3456 7890';
const INSTALLER = '0987 6543 2109 8765 4321';
const FOLDER = '/mock/Videos/VNVR/Installer';

/* eslint-disable @typescript-eslint/no-explicit-any */
export function siteHandoverHandlers(book: SiteBook): Record<string, (p: any) => unknown> {
  const refuse = (message: string): never => {
    throw new RpcError(ErrorCode.Invalid, message);
  };
  const built = new Set<string>();
  let backupPassword = '';
  const code = (link: string) => {
    if (!link?.startsWith('vnvr://receive?')) refuse('This is not a VNVR receive code');
    return { name: new URLSearchParams(link.slice(link.indexOf('?'))).get('n') ?? '', fingerprint: RECEIVER, exp: Math.floor(Date.now() / 1000) + 600 };
  };
  const counts = () => ({ at: Date.now(), customers: book.customers.length, projects: book.projects.length, devices: book.devices.length });
  const open = (p: { password: string }) => {
    if (backupPassword ? p.password !== backupPassword : p.password === 'wrong password') refuse('Wrong password for this backup');
  };

  return {
    'site.handover.readCode': (p) => code(p.receiveLink),
    'site.handover.build': (p) => {
      code(p.receiveLink);
      for (const id of p.projectIds) {
        const project = book.projects.find((x) => x.id === id);
        if (project) project.revision = (project.revision ?? 0) + 1;
        built.add(id);
      }
      return { packet: '{"mock":true}', qrLink: 'vnvr://handover?d=mock', fingerprint: INSTALLER, receiverFingerprint: RECEIVER };
    },
    'site.handover.qr': () => ({ qr: 'M0 0h7v7H0zM14 0h7v7h-7zM0 14h7v7H0z', qrSize: 21 }),
    'site.handover.send': (p) => (code(p.receiveLink), {}),
    'site.handover.saveFile': (p) => ({ path: `${FOLDER}/${p.name || 'VNVR'}.vnvrh` }),
    'site.handover.delivered': (p) => {
      for (const id of p.projectIds) if (!built.has(id)) refuse('Invalid: No package was made for this project');
      return {};
    },
    'site.store.backup': (p) => {
      if ([...p.password].length < 8) refuse('Invalid: Use a password of at least 8 characters');
      backupPassword = p.password;
      return { ...counts(), path: `${FOLDER}/vnvr-installer.vnvrbak` };
    },
    'site.store.inspectBackup': (p) => (open(p), { ...counts(), fingerprint: INSTALLER, currentFingerprint: '' }),
    'site.store.restore': (p) => (open(p), counts()),
  };
}
