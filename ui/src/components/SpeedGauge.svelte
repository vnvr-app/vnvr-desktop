<script lang="ts" module>
  export type GaugeTone = 'download' | 'upload';
  /**
   * The dial's colours, start to end of the arc (same as the phone app,
   * vnvr-mobile src/tools/SpeedGauge.tsx): sky blue to mint for download,
   * violet to pink for upload. Used on the speed test only.
   */
  export const TONES: Record<GaugeTone, string[]> = {
    download: ['#2d9cff', '#4fd8f5', '#5ef0e6', '#6ffca2'],
    upload: ['#6a40d0', '#b36cf7', '#f472f4', '#ff6fb4'],
  };
  /** Each phase's colours outside the dial: the cards' wash and accent. */
  export const PHASE_COLORS: Record<'ping' | GaugeTone, { gradient: string[]; accent: string }> = {
    ping: { gradient: ['#14b8a6', '#4fd8f5'], accent: '#0fa3b1' },
    download: { gradient: TONES.download, accent: '#2d9cff' },
    upload: { gradient: TONES.upload, accent: '#9b5cf0' },
  };
  export const gaugeAccent = (tone: GaugeTone): string => (tone === 'upload' ? '#b36cf7' : '#2fb8e6');
</script>

<script lang="ts">
  // The speed dial, drawn like the phone app's: a thick 270° track filling
  // with the phase's gradient up to the needle, a glow in the wedge behind
  // it fading to the centre, labels darkening once passed, a tapering needle
  // on a spring that trembles while measuring, and a pulse while pinging.
  import { onDestroy } from 'svelte';
  import { GAUGE_STOPS, gaugeFraction } from '../lib/speed.ts';
  import type { Snippet } from 'svelte';

  let { size = 300, mbps, tone, pulse = false, wobble = false, reading }: {
    size?: number;
    mbps: number;
    tone: GaugeTone;
    pulse?: boolean;
    wobble?: boolean;
    reading?: Snippet;
  } = $props();

  const SWEEP = 270;
  const HALF = SWEEP / 2;
  const RAD = Math.PI / 180;
  const uid = `sg${Math.random().toString(36).slice(2, 8)}`;

  const target = $derived(gaugeFraction(mbps));

  // One position (0…1) drives the arc, the glow and the needle: a spring
  // towards the target (stiffness 110, damping 17, as on the phone) plus a
  // small random tremble (about ±1°) while a speed is being measured.
  let pos = $state(0);
  let vel = 0;
  let shake = 0;
  let shakeTo = 0;
  let shakeNext = 0;
  let raf = 0;
  let last = 0;
  function frame(now: number) {
    const dt = Math.min(0.05, last ? (now - last) / 1000 : 0.016);
    last = now;
    const base = pos - shake;
    const a = 110 * (target - base) - 17 * vel;
    vel += a * dt;
    let nb = base + vel * dt;
    if (wobble) {
      if (now >= shakeNext) {
        shakeTo = ((Math.random() * 2 - 1) * 1.1) / SWEEP;
        shakeNext = now + 60 + Math.random() * 60;
      }
    } else shakeTo = 0;
    shake += (shakeTo - shake) * Math.min(1, dt * 18);
    if (Math.abs(target - nb) < 0.0005 && Math.abs(vel) < 0.0005 && !wobble && Math.abs(shake) < 0.0001) {
      nb = target;
      vel = 0;
      shake = 0;
      pos = nb;
      raf = 0;
      last = 0;
      return;
    }
    pos = nb + shake;
    raf = requestAnimationFrame(frame);
  }
  $effect(() => {
    void target;
    void wobble;
    if (!raf) raf = requestAnimationFrame(frame);
  });
  onDestroy(() => raf && cancelAnimationFrame(raf));

  const p = $derived(Math.max(0, Math.min(1, pos)));
  const colors = $derived(TONES[tone]);

  const stroke = $derived(Math.round(size * 0.08));
  const cx = $derived(size / 2);
  const cy = $derived(size / 2);
  const r = $derived(size / 2 - stroke / 2 - 2);
  const inner = $derived(r - stroke / 2);
  const len = $derived(r * SWEEP * RAD);
  const gr = $derived(inner / 2);
  const glowLen = $derived(gr * SWEEP * RAD);
  const n = GAUGE_STOPS.length - 1;
  const labelR = $derived(inner - 18);

  function point(rad: number, deg: number) {
    return { x: cx + rad * Math.sin(deg * RAD), y: cy - rad * Math.cos(deg * RAD) };
  }
  function arcPath(rad: number) {
    const s = point(rad, -HALF);
    const e = point(rad, HALF);
    return `M ${s.x} ${s.y} A ${rad} ${rad} 0 1 1 ${e.x} ${e.y}`;
  }
  const gStart = $derived(point(r, -HALF));
  const gEnd = $derived(point(r, 60));
  const arcBottom = $derived(cy + r * Math.cos((180 - HALF) * RAD) + stroke / 2 + 2);
  const labelLow = $derived(cy + labelR * Math.cos((180 - HALF) * RAD) + 8);
  const readTop = $derived(labelLow + 2);
  const READ_H = 84;
  const height = $derived(Math.max(arcBottom, readTop + READ_H));
  const labels = $derived(GAUGE_STOPS.map((v, i) => ({ v, at: point(labelR, -HALF + (SWEEP * i) / n), passed: target > 0 && target >= i / n - 1e-6 })));
</script>

<div class="sg" style:width="{size}px" style:height="{height}px" style:--sg-accent={gaugeAccent('download')}>
  <svg class="sg-dial" width={size} height={arcBottom} aria-hidden="true">
    <defs>
      <linearGradient id="{uid}-g" x1={gStart.x} y1={gStart.y} x2={gEnd.x} y2={gEnd.y} gradientUnits="userSpaceOnUse">
        {#each colors as col, i (i)}<stop offset={i / (colors.length - 1)} stop-color={col} />{/each}
      </linearGradient>
      <radialGradient id="{uid}-fade" cx={cx} cy={cy} r={inner} gradientUnits="userSpaceOnUse">
        <stop offset="0" stop-color="var(--sg-card)" stop-opacity="1" />
        <stop offset="0.5" stop-color="var(--sg-card)" stop-opacity="0.9" />
        <stop offset="1" stop-color="var(--sg-card)" stop-opacity="0.62" />
      </radialGradient>
      <linearGradient id="{uid}-needle" x1={cx} y1={cy} x2={cx} y2={cy - inner} gradientUnits="userSpaceOnUse">
        <stop offset="0" stop-color="var(--ink)" stop-opacity="0.06" />
        <stop offset="0.45" stop-color="var(--ink)" stop-opacity="0.4" />
        <stop offset="1" stop-color="var(--ink)" stop-opacity="1" />
      </linearGradient>
    </defs>
    <path d={arcPath(r)} class="sg-track" stroke-width={stroke} />
    <!-- The glow: a stroke as wide as the inner disc, so its dash is a wedge from the centre. -->
    <path d={arcPath(gr)} fill="none" stroke="url(#{uid}-g)" stroke-width={inner} stroke-dasharray="{glowLen} {glowLen}" stroke-dashoffset={glowLen * (1 - p)} />
    <circle cx={cx} cy={cy} r={inner + 0.5} fill="url(#{uid}-fade)" />
    <path d={arcPath(r)} fill="none" stroke="url(#{uid}-g)" stroke-width={stroke} stroke-dasharray="{len} {len}" stroke-dashoffset={len * (1 - p)} />
    {#each labels as l (l.v)}
      <text x={l.at.x} y={l.at.y + 4.5} class="sg-label" class:sg-label--on={l.passed} text-anchor="middle">{l.v}</text>
    {/each}
  </svg>
  <svg class="sg-needle" class:sg-needle--off={pulse} width={size} height={size} aria-hidden="true" style:transform="rotate({-HALF + SWEEP * p}deg)">
    <polygon points="{cx - 7},{cy} {cx + 7},{cy} {cx + 1.25},{cy - inner + 1} {cx - 1.25},{cy - inner + 1}" fill="url(#{uid}-needle)" />
  </svg>
  {#if pulse}
    <div class="sg-pulse" style:width="{size}px" style:height="{size}px">
      <span class="sg-ring" style:--d="{size * 0.4}px"></span>
      <span class="sg-ring sg-ring--2" style:--d="{size * 0.4}px"></span>
      <span class="sg-dot"></span>
    </div>
  {/if}
  {#if reading}
    <div class="sg-reading" style:top="{readTop}px" style:height="{READ_H}px">{@render reading()}</div>
  {/if}
</div>

<style>
  .sg { position: relative; margin: 0 auto; --sg-card: var(--bg-100, #fff); }
  .sg-dial, .sg-needle, .sg-pulse { position: absolute; top: 0; left: 0; }
  .sg-track { fill: none; stroke: var(--bg-300); }
  .sg-label { font-size: 12.5px; font-weight: 600; fill: var(--ink-subtle, var(--ink-muted)); transition: fill .3s; }
  .sg-label--on { fill: var(--ink); }
  .sg-needle { transform-origin: 50% 50%; pointer-events: none; transition: opacity .22s; }
  .sg-needle--off { opacity: 0; }
  .sg-pulse { display: grid; place-items: center; pointer-events: none; }
  .sg-pulse > * { grid-area: 1 / 1; }
  .sg-ring { width: var(--d); height: var(--d); border-radius: 50%; border: 2px solid var(--sg-accent); animation: sg-ring 1.3s cubic-bezier(.25,.46,.45,.94) infinite; }
  .sg-ring--2 { animation-name: sg-ring2; }
  .sg-dot { width: 10px; height: 10px; border-radius: 50%; background: var(--sg-accent); }
  @keyframes sg-ring { from { transform: scale(.3); opacity: .6; } to { transform: scale(1); opacity: 0; } }
  @keyframes sg-ring2 { from { transform: scale(.55); opacity: .25; } to { transform: scale(1.15); opacity: 0; } }
  .sg-reading { position: absolute; left: 0; right: 0; display: flex; flex-direction: column; align-items: center; }
  @media (prefers-reduced-motion: reduce) { .sg-ring { animation: none; opacity: .4; } }
</style>
