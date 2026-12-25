// The speed test's arithmetic, shared with the phone app (vnvr-mobile
// src/tools/speedMath.ts): the gauge's scale, the camera estimate, the grade.

/** The gauge's marks: equal steps on the dial, so that 5 and 500 Mbps both read well. */
export const GAUGE_STOPS = [0, 5, 10, 50, 100, 250, 500, 750, 1000] as const;

/** Mbps → 0…1 along the dial. */
export function gaugeFraction(v: number): number {
  if (!(v > 0)) return 0;
  const s = GAUGE_STOPS;
  const n = s.length - 1;
  for (let i = 0; i < n; i++) {
    if (v < s[i + 1]) return (i + (v - s[i]) / (s[i + 1] - s[i])) / n;
  }
  return 1;
}

/** Bitrates of the estimate (Mbps): a 1080p H.265 main stream, a D1 sub stream. */
export const STREAM_MBPS = { main: 2, sub: 0.5 } as const;
/** Upload kept free for everything else on the line. */
export const HEADROOM = 0.2;

/** How many streams the upload can carry out of the site at once. */
export function streamsFor(uploadMbps: number, perStream: number): number {
  if (!(uploadMbps > 0) || !(perStream > 0)) return 0;
  return Math.floor((uploadMbps * (1 - HEADROOM)) / perStream + 1e-9);
}

export type Grade = 'good' | 'fair' | 'weak';

/** Viewing this site from outside: the upload decides, a slow round trip lowers it a step. */
export function remoteGrade(uploadMbps: number, pingMs: number): Grade {
  let g: Grade = streamsFor(uploadMbps, STREAM_MBPS.main) >= 2 ? 'good' : streamsFor(uploadMbps, STREAM_MBPS.sub) >= 1 ? 'fair' : 'weak';
  if (pingMs > 150 && g !== 'weak') g = g === 'good' ? 'fair' : 'weak';
  return g;
}

/** Mbps as people read it: 0.85, 9.4, 94, 940. */
export function fmtMbps(v: number | undefined): string {
  if (v === undefined || !(v >= 0) || !Number.isFinite(v)) return '—';
  if (v < 1) return v.toFixed(2);
  if (v < 10) return v.toFixed(1);
  return Math.round(v).toString();
}

export function fmtMs(v: number | undefined): string {
  return v === undefined || !Number.isFinite(v) ? '—' : Math.round(v).toString();
}
