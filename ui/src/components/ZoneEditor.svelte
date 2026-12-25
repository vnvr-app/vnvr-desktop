<script lang="ts">
  // Draws a channel's detection zones on its latest picture: "Add zone", then click to place points;
  // click the first point (or Finish) to close it. Drag a point to move it,
  // double-click a point (or focus it and press Delete) to remove it.
  // "Add counting line": click the start and the end; the arrow shows "in", "Reverse" swaps it. Lines filter nothing.
  // Coordinates are 0–1 of the picture; the parent saves the zones.
  import { t } from '../lib/i18n.svelte.ts';
  import { addPoint, areasOf, canAddLine, canAddZone, centroid, closeLine, closeZone, deletePoint, isLine, lineArrow, linesOf, linesOutside, MAX_LINES, MAX_POINTS, MAX_ZONE_NAME, MAX_ZONES, MIN_POINTS, movePoint, nearPoint, reverseLine, svgPoints } from '../lib/zones.ts';
  import type { Zone, ZonePoint } from '../core/index.ts';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash from '@lucide/svelte/icons/trash-2';
  import Check from '@lucide/svelte/icons/check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Spline from '@lucide/svelte/icons/move-right';
  import ArrowLeftRight from '@lucide/svelte/icons/arrow-left-right';

  interface Props {
    zones: Zone[];
    /** The camera's latest picture (data: URL), or '' while there is none. */
    picture: string;
    /** The picture is still being taken. */
    loading?: boolean;
    onchange: (zones: Zone[]) => void;
  }
  let { zones, picture, loading = false, onchange }: Props = $props();

  let surface: SVGSVGElement;
  let draft = $state<ZonePoint[] | null>(null);
  /** What draft draws: a polygon, or a counting line (2 points). */
  let drawing = $state<'area' | 'line'>('area');
  /** The draft line's end follows the pointer. */
  let hover = $state<ZonePoint | null>(null);
  let selected = $state('');
  let drag = $state<{ id: string; index: number } | null>(null);

  const sel = $derived(zones.find((z) => z.id === selected));
  const areas = $derived(areasOf(zones));
  const lines = $derived(linesOf(zones));
  const outside = $derived(linesOutside(zones));
  const label = (z: Zone) => {
    if (z.name) return z.name;
    return isLine(z) ? t('Line {n}', { n: lines.indexOf(z) + 1 }) : t('Zone {n}', { n: areas.indexOf(z) + 1 });
  };

  function at(e: PointerEvent | MouseEvent): ZonePoint {
    const r = surface.getBoundingClientRect();
    return { x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height };
  }

  function start() {
    if (!canAddZone(zones)) return;
    selected = '';
    drawing = 'area';
    draft = [];
  }

  function startLine() {
    if (!canAddLine(zones)) return;
    selected = '';
    drawing = 'line';
    draft = [];
  }

  function finish() {
    if (!draft) return;
    const z = closeZone(zones, draft);
    if (!z) return;
    onchange([...zones, z]);
    selected = z.id;
    draft = null;
  }

  function cancel() {
    draft = null;
    hover = null;
  }

  function onSurfaceDown(e: PointerEvent) {
    if (e.button !== 0) return;
    if (!draft) {
      selected = '';
      return;
    }
    const p = at(e);
    if (drawing === 'line') {
      if (!draft.length) {
        draft = addPoint(draft, p);
        return;
      }
      const z = closeLine(zones, draft[0], p);
      if (!z) return; // too short: keep waiting for the end
      onchange([...zones, z]);
      selected = z.id;
      draft = null;
      hover = null;
      return;
    }
    // A click on the first point closes the zone (12 px of the picture).
    const r = 12 / surface.getBoundingClientRect().width;
    if (draft.length >= MIN_POINTS && nearPoint(p, draft[0], r)) {
      finish();
      return;
    }
    draft = addPoint(draft, p);
  }

  function onZoneDown(e: PointerEvent, z: Zone) {
    if (draft || e.button !== 0) return;
    e.stopPropagation();
    selected = z.id;
  }

  function onHandleDown(e: PointerEvent, z: Zone, index: number) {
    if (draft || e.button !== 0) return;
    e.stopPropagation();
    selected = z.id;
    drag = { id: z.id, index };
    (e.currentTarget as Element).setPointerCapture?.(e.pointerId);
  }

  function onMove(e: PointerEvent) {
    if (draft && drawing === 'line' && draft.length) hover = at(e);
    if (!drag) return;
    const d = drag;
    onchange(zones.map((z) => (z.id === d.id ? movePoint(z, d.index, at(e)) : z)));
  }

  function removePoint(z: Zone, index: number) {
    onchange(zones.map((x) => (x.id === z.id ? deletePoint(x, index) : x)));
  }

  function onHandleKey(e: KeyboardEvent, z: Zone, index: number) {
    if (e.key === 'Delete' || e.key === 'Backspace') {
      e.preventDefault();
      removePoint(z, index);
    }
    // Arrow keys nudge the point by 1% of the picture.
    const step = { ArrowLeft: [-0.01, 0], ArrowRight: [0.01, 0], ArrowUp: [0, -0.01], ArrowDown: [0, 0.01] }[e.key];
    if (step) {
      e.preventDefault();
      const p = z.points[index];
      onchange(zones.map((x) => (x.id === z.id ? movePoint(x, index, { x: p.x + step[0], y: p.y + step[1] }) : x)));
    }
  }

  function onKey(e: KeyboardEvent) {
    if (!draft) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      cancel();
    } else if (e.key === 'Enter' && drawing === 'area') {
      e.preventDefault();
      finish();
    } else if (e.key === 'Backspace') {
      e.preventDefault();
      draft = draft.slice(0, -1);
    }
  }

  function reverse() {
    onchange(zones.map((z) => (z.id === selected ? reverseLine(z) : z)));
  }

  function removeZone() {
    onchange(zones.filter((z) => z.id !== selected));
    selected = '';
  }

  function rename(name: string) {
    onchange(zones.map((z) => (z.id === selected ? { ...z, name: name.slice(0, MAX_ZONE_NAME) || undefined } : z)));
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="app-zones" onkeydown={onKey}>
  <div class="app-zones__tools">
    {#if draft}
      {#if drawing === 'line'}
        <span class="app-zones__hint" role="status">
          {draft.length ? t('Click where the line ends.') : t('Click where the counting line starts.')}
        </span>
      {:else}
        <span class="app-zones__hint" role="status">
          {draft.length < MIN_POINTS
            ? t('Click on the picture to place the corners of the zone.')
            : t('Click the first point or Finish to close the zone. {count} of {max} points.', { count: draft.length, max: MAX_POINTS })}
        </span>
        <button type="button" class="vn-btn vn-btn--primary" disabled={draft.length < MIN_POINTS} onclick={finish}><Check />{t('Finish')}</button>
      {/if}
      <button type="button" class="vn-btn vn-btn--ghost" onclick={cancel}>{t('Cancel')}</button>
    {:else}
      <button type="button" class="vn-btn" disabled={!canAddZone(zones)} onclick={start}><Plus />{t('Add zone')}</button>
      <button type="button" class="vn-btn" disabled={!canAddLine(zones)} onclick={startLine}><Spline />{t('Add counting line')}</button>
      <span class="app-zones__hint">
        {areas.length
          ? t('{count} of {max} zones. People and vehicles are followed only while their feet or wheels are inside a zone: outside it there is no box, no count and no alert.', { count: areas.length, max: MAX_ZONES })
          : t('No zone: the whole picture counts.')}
        {#if lines.length}{' '}{t('{count} of {max} counting lines: people and vehicles crossing them are counted in or out.', { count: lines.length, max: MAX_LINES })}{/if}
      </span>
    {/if}
  </div>

  {#if outside.length}
    <div class="vn-banner vn-banner--warn" role="alert">
      <TriangleAlert />
      <div>{t('{lines} is partly outside the zone, so crossings there are not counted. Stretch the zone over both sides of the line, or delete the zone.', { lines: outside.map(label).join(', ') })}</div>
    </div>
  {/if}

  <div class="app-zones__stage" class:app-zones__stage--drawing={!!draft}>
    {#if picture}
      <img src={picture} alt={t('Latest picture of the camera')} draggable="false" />
    {:else}
      <div class="app-zones__empty">{loading ? t('Getting a picture from the camera…') : t('No picture from this camera yet. Zones can still be drawn.')}</div>
    {/if}
    <svg
      bind:this={surface}
      viewBox="0 0 1000 1000"
      preserveAspectRatio="none"
      role="application"
      aria-label={t('Detection zones')}
      onpointerdown={onSurfaceDown}
      onpointermove={onMove}
      onpointerup={() => (drag = null)}
      onpointercancel={() => (drag = null)}
    >
      {#each areas as z, i (z.id)}
        <polygon
          class="app-zones__poly app-zones__poly--{i % 4}"
          class:app-zones__poly--sel={z.id === selected}
          points={svgPoints(z.points)}
          onpointerdown={(e) => onZoneDown(e, z)}
        />
      {/each}
      {#each lines as z (z.id)}
        {@const a = lineArrow(z)}
        <g class="app-zones__line" class:app-zones__line--sel={z.id === selected} onpointerdown={(e) => onZoneDown(e, z)}>
          <polyline class="app-zones__hit" points={svgPoints(z.points)} />
          <polyline points={svgPoints(z.points)} />
          <polyline class="app-zones__arrow" points={svgPoints([a.from, a.to])} marker-end="url(#zone-arrow)" />
        </g>
      {/each}
      {#if draft && drawing === 'area' && draft.length > 1}<polyline class="app-zones__draft" points={svgPoints(draft)} />{/if}
      {#if draft && drawing === 'line' && draft.length && hover}<polyline class="app-zones__draft" points={svgPoints([draft[0], hover])} />{/if}
      <defs>
        <marker id="zone-arrow" viewBox="0 0 10 10" refX="5" refY="5" markerWidth="4" markerHeight="4" orient="auto-start-reverse">
          <path d="M0,0 L10,5 L0,10 z" class="app-zones__head" />
        </marker>
      </defs>
    </svg>
    {#each areas as z (z.id)}
      {@const c = centroid(z.points)}
      <span class="app-zones__name" style:left="{c.x * 100}%" style:top="{c.y * 100}%">{label(z)}</span>
    {/each}
    {#each lines as z (z.id)}
      {@const a = lineArrow(z, 16 / 9, 0.07)}
      <span class="app-zones__name app-zones__name--line" style:left="{z.points[0].x * 100}%" style:top="{z.points[0].y * 100}%">{label(z)}</span>
      <span class="app-zones__in" style:left="{a.to.x * 100}%" style:top="{a.to.y * 100}%">{t('In')}</span>
    {/each}
    {#if sel && !draft}
      {#each sel.points as p, j (j)}
        <button
          type="button"
          class="app-zones__handle"
          style:left="{p.x * 100}%"
          style:top="{p.y * 100}%"
          aria-label={isLine(sel)
            ? t('{end} of {line}. Drag or use the arrow keys to move.', { end: j ? t('End') : t('Start'), line: label(sel) })
            : t('Point {n} of {zone}. Drag or use the arrow keys to move, Delete to remove.', { n: j + 1, zone: label(sel) })}
          onpointerdown={(e) => onHandleDown(e, sel, j)}
          onpointermove={onMove}
          onpointerup={() => (drag = null)}
          onpointercancel={() => (drag = null)}
          ondblclick={() => removePoint(sel, j)}
          onkeydown={(e) => onHandleKey(e, sel, j)}
        ></button>
      {/each}
    {/if}
    {#if draft}
      {#each draft as p, j (j)}
        <span class="app-zones__dot" class:app-zones__dot--first={j === 0 && draft.length >= MIN_POINTS} style:left="{p.x * 100}%" style:top="{p.y * 100}%"></span>
      {/each}
    {/if}
  </div>

  {#if sel && !draft}
    <div class="app-zones__sel">
      <div class="vn-field">
        <label for="zone-name">{isLine(sel) ? t('Line name') : t('Zone name')}</label>
        <input id="zone-name" class="vn-input" maxlength={MAX_ZONE_NAME} placeholder={label(sel)} value={sel.name ?? ''} oninput={(e) => rename(e.currentTarget.value)} />
      </div>
      {#if isLine(sel)}
        <span class="app-zones__hint">{t('Crossing in the direction of the arrow counts as in, the other way as out. Drag an end to move it.')}</span>
        <button type="button" class="vn-btn" onclick={reverse}><ArrowLeftRight />{t('Reverse direction')}</button>
        <button type="button" class="vn-btn vn-btn--ghost app-zones__del" onclick={removeZone}><Trash />{t('Delete line')}</button>
      {:else}
        <span class="app-zones__hint">{t('Drag a point to move it; double-click a point to remove it.')}</span>
        <button type="button" class="vn-btn vn-btn--ghost app-zones__del" onclick={removeZone}><Trash />{t('Delete zone')}</button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .app-zones { display: flex; flex-direction: column; gap: var(--space-2); }
  .app-zones__tools { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); min-height: 36px; }
  .app-zones__hint { font-size: 13px; color: var(--ink-muted); flex: 1; min-width: 200px; }
  .app-zones__stage { position: relative; aspect-ratio: 16 / 9; background: var(--bg-300); border-radius: var(--radius-md); overflow: hidden; }
  .app-zones__stage img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: fill; user-select: none; }
  .app-zones__empty { position: absolute; inset: 0; display: grid; place-items: center; padding: var(--space-4); text-align: center; font-size: 13px; color: var(--ink-muted); }
  .app-zones__stage svg { position: absolute; inset: 0; width: 100%; height: 100%; touch-action: none; }
  .app-zones__stage--drawing svg { cursor: crosshair; }
  .app-zones__poly { stroke-width: 4; vector-effect: non-scaling-stroke; cursor: pointer; fill-opacity: .22; }
  .app-zones__poly--0 { fill: var(--brand); stroke: var(--brand); }
  .app-zones__poly--1 { fill: var(--warn); stroke: var(--warn); }
  .app-zones__poly--2 { fill: var(--ok); stroke: var(--ok); }
  .app-zones__poly--3 { fill: var(--danger); stroke: var(--danger); }
  .app-zones__poly--sel { fill-opacity: .35; stroke-width: 6; }
  .app-zones__name { position: absolute; transform: translate(-50%, -50%); font-size: 12px; font-weight: 600; color: #fff; text-shadow: 0 1px 2px rgba(0, 0, 0, .8); pointer-events: none; white-space: nowrap; }
  .app-zones__handle { position: absolute; width: 14px; height: 14px; margin: -7px 0 0 -7px; padding: 0; border-radius: 50%; background: #fff; border: 2px solid var(--brand); cursor: grab; touch-action: none; }
  .app-zones__handle:focus-visible { outline: 2px solid var(--focus); outline-offset: 2px; }
  .app-zones__draft { fill: none; stroke: #fff; stroke-width: 2; stroke-dasharray: 6 4; vector-effect: non-scaling-stroke; pointer-events: none; }
  .app-zones__dot { position: absolute; width: 10px; height: 10px; margin: -5px 0 0 -5px; border-radius: 50%; background: #fff; border: 2px solid var(--brand); pointer-events: none; }
  .app-zones__dot--first { width: 16px; height: 16px; margin: -8px 0 0 -8px; background: var(--brand); }
  .app-zones__line polyline { fill: none; stroke: var(--line-count); stroke-width: 4; vector-effect: non-scaling-stroke; cursor: pointer; }
  .app-zones__line .app-zones__hit { stroke: transparent; stroke-width: 18; }
  .app-zones__line--sel polyline:not(.app-zones__hit) { stroke-width: 6; }
  .app-zones__line .app-zones__arrow { stroke-width: 3; pointer-events: none; }
  .app-zones__head { fill: var(--line-count); }
  .app-zones__name--line { transform: translate(-10%, -150%); }
  .app-zones__in { position: absolute; transform: translate(-50%, -50%); padding: 0 6px; border-radius: var(--radius-sm); background: var(--line-count); color: #fff; font-size: 11px; font-weight: 600; pointer-events: none; }
  .app-zones__sel { display: flex; flex-wrap: wrap; align-items: flex-end; gap: var(--space-2) var(--space-3); }
  .app-zones__sel .vn-field { min-width: 200px; }
  .app-zones__del { margin-left: auto; }
</style>
