// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// Whether cameras behind this router can be reached from outside: the router's WAN address
// (read by the installer on the router's page) against the address the internet sees.

export type WanVerdict = 'cgnat' | 'nat' | 'public' | 'differs';

const octets = (s: string) => {
  const p = s.trim().split('.');
  return p.length === 4 && p.every((x) => /^\d{1,3}$/.test(x) && +x <= 255) ? p.map(Number) : null;
};

/** null: not an IPv4 address. `outside` may be empty or IPv6, then only the range is judged. */
export function wanVerdict(router: string, outside: string): WanVerdict | null {
  const p = octets(router);
  if (!p) return null;
  const [a, b] = p;
  if (a === 100 && b >= 64 && b <= 127) return 'cgnat';
  if (a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168)) return 'nat';
  const out = octets(outside);
  if (!out) return null;
  return out.join('.') === p.join('.') ? 'public' : 'differs';
}

/** The "ip=" line of the speed test server's /cdn-cgi/trace. */
export const traceIp = (body: string) => /^ip=([0-9a-fA-F.:]+)$/m.exec(body)?.[1] ?? '';
