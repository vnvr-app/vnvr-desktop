// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// The queue that changes the password or address of several devices, one at a time. Plain TS
// so `npm test` runs it against a fake device. Two guards: a device whose MAC is not the one
// recorded is left alone, and a refused login stops the queue (more tries lock accounts).

export type BulkItem = { id: string; name: string; host: string; port?: number; vendor: string; user: string; password: string; mac?: string };
export type BulkJob = { kind: 'password'; password: string } | { kind: 'ip'; addresses: string[] };
export type BulkNote = 'mac' | 'login' | 'stopped' | 'unverified' | 'unchanged' | 'lost' | 'unsupported' | 'refused';
export type BulkResult = { id: string; state: 'waiting' | 'running' | 'done' | 'failed' | 'skipped'; note?: BulkNote; host?: string; error?: unknown };
export type BulkPatch = { password?: string; host?: string };

type Login = { host: string; port?: number; vendor: string; user: string; password: string };
type Net = { dhcp: boolean; address: string; mask: string; gateway: string; dns1: string; dns2: string; mac?: string };
export type RunTool = (method: 'device.connect' | 'password.change' | 'network.set', login: Login, extra: Record<string, unknown>) => Promise<unknown>;

const macKey = (s?: string) => (s ?? '').toLowerCase().replace(/[^0-9a-f]/g, '');
/** A wrong password or a locked account. */
export const refusedLogin = (e: unknown) => /AUTH|LOCKED/.test(String((e as { code?: string }).code ?? ''));

/** `count` addresses from `first` on, or [] when they would leave its last-number range (1–254). */
export function addressRange(first: string, count: number): string[] {
  const p = first.trim().split('.').map(Number);
  if (p.length !== 4 || p.some((n) => !Number.isInteger(n) || n < 0 || n > 255) || p[3] < 1 || p[3] + count - 1 > 254) return [];
  return Array.from({ length: count }, (_, i) => `${p[0]}.${p[1]}.${p[2]}.${p[3] + i}`);
}

export async function runBulk(items: BulkItem[], job: BulkJob, run: RunTool,
  onChange: (all: BulkResult[]) => void, onDone: (item: BulkItem, patch: BulkPatch) => unknown): Promise<BulkResult[]> {
  const all: BulkResult[] = items.map((x) => ({ id: x.id, state: 'waiting' }));
  const set = (i: number, r: Omit<BulkResult, 'id'>) => {
    all[i] = { id: all[i].id, ...r };
    onChange([...all]);
  };
  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    const login: Login = { host: item.host, port: item.port, vendor: item.vendor, user: item.user, password: item.password };
    set(i, { state: 'running' });
    try {
      const dev = await run('device.connect', login, {}) as { vendor: string; network?: Net; caps: { password: boolean; network: boolean } };
      const mac = dev.network?.mac;
      if (item.mac && mac && macKey(mac) !== macKey(item.mac)) { set(i, { state: 'skipped', note: 'mac' }); continue; }
      login.vendor = dev.vendor;
      if (job.kind === 'password') {
        if (!dev.caps.password) { set(i, { state: 'skipped', note: 'unsupported' }); continue; }
        const r = await run('password.change', login, { newPassword: job.password }) as { verified: boolean };
        // Kept only once the device signs in with it: a saved password that fails locks accounts.
        if (!r.verified) { set(i, { state: 'failed', note: 'unverified' }); continue; }
        await onDone(item, { password: job.password });
        set(i, { state: 'done' });
      } else {
        if (!dev.caps.network || !dev.network) { set(i, { state: 'skipped', note: 'unsupported' }); continue; }
        const network: Net = { ...dev.network, dhcp: false, address: job.addresses[i] };
        const r = await run('network.set', login, { network, mac: item.mac }) as { state: string; host: string };
        if (r.state === 'back' || r.state === 'applied') {
          await onDone(item, { host: job.addresses[i] });
          set(i, { state: 'done', host: job.addresses[i] });
        } else set(i, { state: 'failed', note: r.state === 'unchanged' ? 'unchanged' : 'lost', host: r.host });
      }
    } catch (e) {
      if (refusedLogin(e)) {
        set(i, { state: 'failed', note: 'login', error: e });
        for (let j = i + 1; j < items.length; j++) set(j, { state: 'skipped', note: 'stopped' });
        break;
      }
      set(i, { state: 'failed', note: 'refused', error: e });
    }
  }
  return all;
}
