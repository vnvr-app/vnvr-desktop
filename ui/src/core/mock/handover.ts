// Receiving a handover in the mock core: a receive code to look at, and one
// made-up package for any link or file, so the screens can be tried without
// vnvr-core. Accepting it adds nothing.

import { RpcError } from '../client.ts';
import { ErrorCode, type HandoverCode, type HandoverPreview, type HandoverResult } from '../types.ts';

export function receiveHandlers() {
  let pending: HandoverPreview | null = null;
  const code = (long = false): HandoverCode => ({
    link: 'vnvr://receive?v=1&pk=mock&exp=0&n=mock', qr: 'M0 0h7v7H0zM14 0h7v7h-7zM0 14h7v7H0z', qrSize: 21,
    fingerprint: '1234 5678 9012 3456 7890', exp: Math.floor(Date.now() / 1000) + (long ? 86_400 : 600), long,
    listening: true, port: 49152, pending: pending !== null,
  });
  return {
    'handover.receive.start': (p: { long?: boolean }) => code(p?.long),
    'handover.receive.stop': () => ({}),
    'handover.receive.preview': () => (pending ? { preview: pending } : {}),
    'handover.receive.discard': () => {
      pending = null;
      return {};
    },
    'handover.receive.open': (p: { data: string }): HandoverPreview => {
      if (!p?.data.trim()) throw new RpcError(ErrorCode.Invalid, 'The handover package is damaged or not a handover package');
      pending = {
        importId: 'mock', plan: 'mock', installer: { name: 'Thợ Tú', phone: '0900000000', keepsPassword: true },
        fingerprint: '0987 6543 2109 8765 4321', receiverFingerprint: code().fingerprint, known: false, keyChanged: false,
        projects: [{
          id: 'p1', name: 'Nhà anh Nam', revision: 1, state: 'new',
          items: [{ key: '0/0', action: 'add', name: 'Cổng', address: '192.168.1.64:80', user: 'admin', channels: 1 }],
        }],
      };
      return pending;
    },
    'handover.receive.apply': (): HandoverResult => {
      pending = null;
      return { added: 1, changed: 0, removed: 0, needPassword: [] };
    },
  };
}
