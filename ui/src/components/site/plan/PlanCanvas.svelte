<script lang="ts">
  // One floor drawn in SVG, and the mouse on it. Keyboard handling is the editor's.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { HEIGHT, MARGIN, UNITS_PER_METRE, WIDTH, conePath, handleAt, noteLetter, type Selection } from '../../../lib/installer-shared/plan/geometry.ts';
  import type { PlanSession } from './session.svelte.ts';

  let { session, cursor, onpointer, svg = $bindable() }: {
    session: PlanSession;
    /** The keyboard's crosshair, when it is in use. */
    cursor: { x: number; y: number } | null;
    onpointer: () => void;
    svg?: SVGSVGElement;
  } = $props();

  const VIEW_W = WIDTH + MARGIN * 2;
  const VIEW_H = HEIGHT + MARGIN * 2;
  /** A mouse that moves less than this (screen pixels) is a click, so a click never nudges. */
  const SLOP = 3;
  const GRID = (() => {
    let d = '';
    for (let x = 0; x <= WIDTH; x += UNITS_PER_METRE) d += `M${x} 0V${HEIGHT}`;
    for (let y = 0; y <= HEIGHT; y += UNITS_PER_METRE) d += `M0 ${y}H${WIDTH}`;
    return d;
  })();

  const floor = $derived(session.floor!);
  const is = (kind: Selection['t'], i: number) => session.sel?.t === kind && session.sel.i === i;
  const turning = $derived(session.sel?.t === 'cam' ? floor.cams[session.sel.i] : undefined);
  const handle = $derived(turning ? handleAt(turning) : undefined);

  let down: { id: number; x: number; y: number; moved: boolean } | null = null;

  function at(e: PointerEvent): [number, number] {
    const r = svg!.getBoundingClientRect();
    return [((e.clientX - r.left) * VIEW_W) / r.width - MARGIN, ((e.clientY - r.top) * VIEW_H) / r.height - MARGIN];
  }

  function pointerdown(e: PointerEvent) {
    if (e.button !== 0 || down) return;
    e.preventDefault();
    svg!.focus({ preventScroll: true });
    onpointer();
    if (!session.begin(...at(e), t('Area'))) return;
    down = { id: e.pointerId, x: e.clientX, y: e.clientY, moved: false };
    svg!.setPointerCapture(e.pointerId);
  }
  function pointermove(e: PointerEvent) {
    if (down?.id !== e.pointerId) return;
    if (!down.moved && Math.hypot(e.clientX - down.x, e.clientY - down.y) < SLOP) return;
    down.moved = true;
    session.update(...at(e));
  }
  function pointerup(e: PointerEvent) {
    if (down?.id !== e.pointerId) return;
    down = null;
    session.finish();
  }
  function pointercancel(e: PointerEvent) {
    if (down?.id !== e.pointerId) return;
    down = null;
    session.cancel();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<svg
  bind:this={svg}
  class:draw={session.mode !== 'pick'}
  viewBox="{-MARGIN} {-MARGIN} {VIEW_W} {VIEW_H}"
  role="application"
  tabindex="0"
  aria-label={t('Floor plan drawing')}
  onpointerdown={pointerdown}
  onpointermove={pointermove}
  onpointerup={pointerup}
  onpointercancel={pointercancel}
>
  <rect x="0" y="0" width={WIDTH} height={HEIGHT} fill="var(--bg-100)" />
  <path d={GRID} stroke="var(--line-100)" stroke-width="1" fill="none" />
  {#each floor.roads as [x, y, w, h], i (i)}
    <rect {x} {y} width={w} height={h} fill="var(--bg-300)" stroke={is('road', i) ? 'var(--brand)' : 'none'} stroke-width="2" />
    <!-- The centre line follows the longer side. -->
    <line x1={w >= h ? x : x + w / 2} y1={w >= h ? y + h / 2 : y} x2={w >= h ? x + w : x + w / 2} y2={w >= h ? y + h / 2 : y + h} stroke="var(--warn)" stroke-width="2" stroke-dasharray="12 10" />
  {/each}
  {#each floor.cams as cam, i (i)}
    <path d={conePath(cam)} fill="var(--brand)" opacity={is('cam', i) ? 0.28 : 0.16} />
  {/each}
  {#each floor.walls as [x1, y1, x2, y2], i (i)}
    <line {x1} {y1} {x2} {y2} stroke={is('wall', i) ? 'var(--brand)' : 'var(--ink-subtle)'} stroke-width="4" stroke-linecap="round" />
  {/each}
  {#each floor.labels as [x, y, text], i (i)}
    <text {x} {y} text-anchor="middle" font-size="11" fill={is('label', i) ? 'var(--brand)' : 'var(--ink-muted)'}>{text || '…'}</text>
  {/each}
  {#each floor.notes as n, i (i)}
    <rect x={n.x - 11} y={n.y - 11} width="22" height="22" rx="5" fill="var(--tone-amber)" stroke={is('note', i) ? 'var(--ink)' : 'none'} stroke-width="2" />
    <text x={n.x} y={n.y + 4} text-anchor="middle" font-size="12" fill="var(--on-tone-amber)">{noteLetter(i)}</text>
  {/each}
  {#each floor.cams as cam, i (i)}
    <circle cx={cam.x} cy={cam.y} r="13" fill="var(--bg-100)" stroke={is('cam', i) ? 'var(--ink)' : 'var(--brand)'} stroke-width={is('cam', i) ? 3 : 2} />
    <text x={cam.x} y={cam.y + 4} text-anchor="middle" font-size="12" fill="var(--ink)">{i + 1}</text>
  {/each}
  {#if turning && handle}
    <line x1={turning.x} y1={turning.y} x2={handle[0]} y2={handle[1]} stroke="var(--ink)" stroke-width="2" />
    <circle class="handle" cx={handle[0]} cy={handle[1]} r="10" fill="var(--brand-fill)" stroke="var(--on-brand-fill)" stroke-width="2" />
  {/if}
  {#if cursor}
    <path d="M{cursor.x - 9} {cursor.y}h18M{cursor.x} {cursor.y - 9}v18" stroke="var(--focus)" stroke-width="2" />
  {/if}
</svg>

<style>
  svg {
    display: block;
    width: 100%;
    height: auto;
    touch-action: none;
    user-select: none;
    font-weight: 600;
    border: 1px solid var(--line-100);
    border-radius: var(--radius-lg);
    background: var(--bg-000);
    box-sizing: border-box;
  }
  svg:focus-visible { outline: 2px solid var(--focus); outline-offset: 2px; }
  .draw { cursor: crosshair; }
  .handle { cursor: grab; }
</style>
