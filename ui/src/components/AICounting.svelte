<script lang="ts">
  // Counting overview on the AI page: people and
  // vehicles that crossed the counting lines, in and out, for today, yesterday,
  // 7 or 30 days, with the change against the period before and a chart by
  // hour or day. Reads ai.stats; nothing here needs pictures.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { adjusted, axis, bars, change, crossed, GROUPS, rangeOf, RANGES, sumClasses, utcOffsetMin, VEHICLES, type Group, type RangeId } from '../lib/counting.ts';
  import type { AIStatsResult } from '../core/index.ts';
  import PencilLine from '@lucide/svelte/icons/pencil-line';
  import ChartColumn from '@lucide/svelte/icons/chart-column';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ArrowDownRight from '@lucide/svelte/icons/arrow-down-right';
  import ArrowUpRight from '@lucide/svelte/icons/arrow-up-right';

  interface Props {
    /** Cameras with AI on, in page order. */
    cameras: { deviceId: string; channel: number; name: string }[];
    /** Opens a camera's AI settings (to draw a line). */
    onconfigure?: (deviceId: string, channel: number) => void;
  }
  let { cameras, onconfigure }: Props = $props();

  let range = $state<RangeId>('today');
  let camera = $state('');
  let groupId = $state(VEHICLES.id);
  let cur = $state<AIStatsResult | null>(null);
  let prev = $state<AIStatsResult | null>(null);
  let loading = $state(false);
  let error = $state('');
  let showTable = $state(false);
  let hover = $state(-1);

  const key = (c: { deviceId: string; channel: number }) => `${c.deviceId}:${c.channel}`;
  const chosen = $derived(camera ? cameras.filter((c) => key(c) === camera) : cameras.slice(0, 64));
  // A correction made now must fall inside the period, so it ends anew after one.
  const r = $derived((app.countsVersion, rangeOf(range, new Date())));
  const groups = $derived<Group[]>([VEHICLES, ...GROUPS]);
  const group = $derived(groups.find((g) => g.id === groupId) ?? VEHICLES);
  const groupLabel = (g: Group) => (g.id === 'vehicles' ? t('All vehicles') : g.id === 'heavy' ? t('Trucks and buses') : classLabel(g.id));

  $effect(() => {
    if (camera && !cameras.some((c) => key(c) === camera)) untrack(() => (camera = ''));
  });

  let seq = 0;
  $effect(() => {
    const core = app.core;
    const chans = chosen.map(({ deviceId, channel }) => ({ deviceId, channel }));
    const rr = r;
    if (!core || !chans.length) {
      cur = prev = null;
      return;
    }
    const n = ++seq;
    loading = true;
    error = '';
    const q = { channels: chans, bucket: rr.bucket, utcOffsetMin: utcOffsetMin() };
    Promise.all([
      core.aiStats({ ...q, from: rr.from.toISOString(), to: rr.to.toISOString() }),
      core.aiStats({ ...q, from: rr.prevFrom.toISOString(), to: rr.prevTo.toISOString() }).catch(() => null),
    ]).then(
      ([a, b]) => {
        if (n !== seq) return;
        cur = a;
        prev = b;
        loading = false;
      },
      (e) => {
        if (n !== seq) return;
        error = errorText(e);
        loading = false;
      },
    );
  });

  const nf = $derived(new Intl.NumberFormat(currentLanguage()));
  const hourFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit' }));
  const dayFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { day: 'numeric', month: 'numeric' }));
  const when = (d: Date) => (r.bucket === 'day' ? dayFmt.format(d) : hourFmt.format(d));

  const tiles = $derived(
    GROUPS.map((g) => {
      // A person correction belongs to the person tile; a vehicle one to no single vehicle kind.
      const c = adjusted(sumClasses(cur?.totals, g.classes), g.classes.includes('person') ? cur?.adjust?.person : undefined);
      const p = sumClasses(prev?.totals, g.classes);
      return { g, c, delta: prev ? change(crossed(c), crossed(p)) : null };
    }),
  );
  const any = $derived(!!cur && Object.values(cur.totals).some((c) => c.in + c.out + c.pass > 0));
  const list = $derived(bars(cur, group.classes, r));
  const ax = $derived(axis(Math.max(0, ...list.map((b) => Math.max(b.in, b.out)))));
  const fix = $derived(group.classes.includes('person') ? cur?.adjust?.person : group.id === 'vehicles' ? cur?.adjust?.vehicle : undefined);
  const sum = $derived(adjusted(list.reduce((s, b) => ({ in: s.in + b.in, out: s.out + b.out, pass: 0 }), { in: 0, out: 0, pass: 0 }), fix));
  const signed = (n: number) => (n > 0 ? `+${n}` : String(n));
  const one = $derived(chosen.length === 1 && !app.device(chosen[0].deviceId)?.remote ? chosen[0] : null);

  // Chart geometry (viewBox units; the SVG scales to the width).
  const W = 960;
  const H = 240;
  const PAD = { l: 44, r: 8, t: 12, b: 28 };
  const plotW = W - PAD.l - PAD.r;
  const plotH = H - PAD.t - PAD.b;
  const slot = $derived(plotW / Math.max(1, list.length));
  const barW = $derived(Math.max(2, Math.min(18, (slot - 6) / 2)));
  const y = (v: number) => PAD.t + plotH - (v / ax.top) * plotH;
  /** A bar with 4px rounded data end, anchored to the baseline. */
  function barPath(x: number, v: number): string {
    if (v <= 0) return '';
    const top = y(v);
    const base = PAD.t + plotH;
    const rad = Math.min(4, barW / 2, base - top);
    return `M${x},${base} V${top + rad} Q${x},${top} ${x + rad},${top} H${x + barW - rad} Q${x + barW},${top} ${x + barW},${top + rad} V${base} Z`;
  }
  const labelEvery = $derived(Math.max(1, Math.ceil(list.length / 12)));
</script>

<section class="vn-section">
  <div class="vn-section__head">
    <ChartColumn class="vn-ico--lg" />
    <h2>{t('Vehicle counting')}</h2>
    <span class="app-spacer"></span>
    {#if cameras.length > 1}
      <select class="vn-input app-cnt__select" aria-label={t('Camera')} bind:value={camera}>
        <option value="">{t('All AI cameras')}</option>
        {#each cameras as c (key(c))}<option value={key(c)}>{c.name}</option>{/each}
      </select>
    {/if}
    {#if cameras.length && range === 'today'}
      <button class="vn-btn vn-btn--sm" disabled={!one} title={one ? undefined : t('Choose one camera first')} onclick={() => one && (app.countAdjust = one)}>
        <PencilLine />{t('Correct the count')}
      </button>
    {/if}
    <div class="vn-seg" role="group" aria-label={t('Period')}>
      {#each RANGES as id (id)}
        <button aria-pressed={range === id} onclick={() => (range = id)}>
          {id === 'today' ? t('Today') : id === 'yesterday' ? t('Yesterday') : id === '7d' ? t('7 days') : t('30 days')}
        </button>
      {/each}
    </div>
  </div>

  {#if !cameras.length}
    <div class="vn-card"><p class="app-cnt__small">{t('Turn on AI for a camera and draw a counting line in its AI settings to count people and vehicles going in and out.')}</p></div>
  {:else if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div><b>{t('Could not load the counts.')}</b> {error}</div></div>
  {:else if !cur && loading}
    <div class="app-cnt__loading" role="status"><LoaderCircle class="app-spin" />{t('Loading…')}</div>
  {:else if cur}
    <div class="app-cnt__tiles" class:app-cnt__tiles--busy={loading}>
      {#each tiles as { g, c, delta } (g.id)}
        <button class="vn-card app-cnt__tile" aria-pressed={groupId === g.id} onclick={() => (groupId = groupId === g.id ? VEHICLES.id : g.id)}
          title={t('Show {what} in the chart', { what: groupLabel(g) })}>
          <span class="app-cnt__tile-name">{groupLabel(g)}</span>
          <span class="app-cnt__tile-num">{nf.format(crossed(c))}</span>
          <span class="app-cnt__tile-io">
            <span><i class="app-cnt__key app-cnt__key--in"></i>{t('In')} {nf.format(c.in)}</span>
            <span><i class="app-cnt__key app-cnt__key--out"></i>{t('Out')} {nf.format(c.out)}</span>
          </span>
          {#if delta !== null}
            <span class="app-cnt__delta">
              {#if delta >= 0}<ArrowUpRight />{:else}<ArrowDownRight />{/if}
              {t('{n}% vs before', { n: delta > 0 ? `+${delta}` : delta })}
            </span>
          {/if}
        </button>
      {/each}
    </div>

    {#if cur.adjust?.vehicle}
      <p class="app-cnt__small">{t('Corrected by hand: vehicles in {in}, out {out}. Not included in the numbers per vehicle kind or in the chart.', { in: signed(cur.adjust.vehicle.in), out: signed(cur.adjust.vehicle.out) })}</p>
    {/if}

    {#if !any}
      <div class="vn-card app-cnt__empty">
        <p class="app-cnt__small">{t('Nothing counted in this period. Counting needs a counting line on the camera: open its AI settings and add one where people or vehicles pass.')}</p>
        {#if onconfigure && chosen.length === 1}
          <button class="vn-btn" onclick={() => onconfigure?.(chosen[0].deviceId, chosen[0].channel)}>{t('Open AI settings')}</button>
        {/if}
      </div>
    {:else}
      <div class="vn-card app-cnt__chart">
        <div class="app-cnt__chart-head">
          <b>{t('{what} by {unit}', { what: groupLabel(group), unit: r.bucket === 'day' ? t('day') : t('hour') })}</b>
          <span class="app-cnt__legend">
            <span><i class="app-cnt__key app-cnt__key--in"></i>{t('In')} · {nf.format(sum.in)}</span>
            <span><i class="app-cnt__key app-cnt__key--out"></i>{t('Out')} · {nf.format(sum.out)}</span>
          </span>
          <span class="app-spacer"></span>
          <label class="app-cnt__toggle"><input type="checkbox" bind:checked={showTable} />{t('Show as table')}</label>
        </div>
        {#if showTable}
          <div class="app-cnt__table-wrap">
            <table class="app-cnt__table">
              <thead><tr><th>{r.bucket === 'day' ? t('Day') : t('Hour')}</th><th>{t('In')}</th><th>{t('Out')}</th></tr></thead>
              <tbody>
                {#each list as b (b.t.getTime())}<tr><td>{when(b.t)}</td><td>{nf.format(b.in)}</td><td>{nf.format(b.out)}</td></tr>{/each}
              </tbody>
            </table>
          </div>
        {:else}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class="app-cnt__plot" onpointerleave={() => (hover = -1)}>
            <svg viewBox="0 0 {W} {H}" role="img" aria-label={t('{what} in and out by {unit}', { what: groupLabel(group), unit: r.bucket === 'day' ? t('day') : t('hour') })}>
              {#each ax.ticks as tk (tk)}
                <line class="app-cnt__grid" x1={PAD.l} x2={W - PAD.r} y1={y(tk)} y2={y(tk)} />
                <text class="app-cnt__tick" x={PAD.l - 6} y={y(tk) + 4} text-anchor="end">{nf.format(tk)}</text>
              {/each}
              <line class="app-cnt__base" x1={PAD.l} x2={W - PAD.r} y1={PAD.t + plotH} y2={PAD.t + plotH} />
              {#each list as b, i (b.t.getTime())}
                {@const x0 = PAD.l + i * slot + (slot - (barW * 2 + 2)) / 2}
                {#if hover === i}<rect class="app-cnt__hover" x={PAD.l + i * slot} y={PAD.t} width={slot} height={plotH} />{/if}
                <path class="app-cnt__bar app-cnt__bar--in" d={barPath(x0, b.in)} />
                <path class="app-cnt__bar app-cnt__bar--out" d={barPath(x0 + barW + 2, b.out)} />
                {#if i % labelEvery === 0}<text class="app-cnt__tick" x={PAD.l + i * slot + slot / 2} y={H - 8} text-anchor="middle">{when(b.t)}</text>{/if}
                <!-- Hit target: the whole slot, bigger than the bars. -->
                <rect class="app-cnt__hit" x={PAD.l + i * slot} y={PAD.t} width={slot} height={plotH} onpointerenter={() => (hover = i)} />
              {/each}
            </svg>
            {#if hover >= 0 && list[hover]}
              {@const b = list[hover]}
              <div class="app-cnt__tip" style:left="{((PAD.l + (hover + 0.5) * slot) / W) * 100}%" role="status">
                <b>{when(b.t)}</b>
                <span><i class="app-cnt__key app-cnt__key--in"></i>{t('In')} {nf.format(b.in)}</span>
                <span><i class="app-cnt__key app-cnt__key--out"></i>{t('Out')} {nf.format(b.out)}</span>
              </div>
            {/if}
          </div>
        {/if}
        <p class="app-cnt__note">{t('Counted when a person or vehicle crosses a counting line. Objects that moved through without crossing a line are not in the chart.')}</p>
      </div>
    {/if}
  {/if}
</section>

<style>
  .app-cnt__select { width: auto; max-width: 220px; }
  .app-cnt__small { font-size: 13px; color: var(--ink-muted); margin: 0; }
  .app-cnt__loading { display: flex; align-items: center; gap: var(--space-2); font-size: 13px; color: var(--ink-muted); }
  .app-cnt__tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: var(--space-3); transition: opacity .15s; }
  .app-cnt__tiles--busy { opacity: .6; }
  .app-cnt__tile { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; text-align: left; cursor: pointer; font: inherit; color: inherit; }
  .app-cnt__tile[aria-pressed='true'] { border-color: var(--brand); box-shadow: inset 0 0 0 1px var(--brand); }
  .app-cnt__tile-name { font-size: 13px; color: var(--ink-muted); }
  .app-cnt__tile-num { font-size: 28px; line-height: 34px; font-weight: 600; font-variant-numeric: tabular-nums; }
  .app-cnt__tile-io { display: flex; flex-wrap: wrap; gap: 2px var(--space-3); white-space: nowrap; font-size: 13px; color: var(--ink-muted); font-variant-numeric: tabular-nums; }
  .app-cnt__tile-io span, .app-cnt__legend span, .app-cnt__tip span { display: inline-flex; align-items: center; gap: 5px; }
  .app-cnt__delta { display: inline-flex; align-items: center; gap: 2px; font-size: 12px; color: var(--ink-muted); }
  .app-cnt__delta :global(svg) { width: 14px; height: 14px; }
  .app-cnt__key { display: inline-block; width: 10px; height: 10px; border-radius: 2px; }
  .app-cnt__key--in { background: var(--chart-in); }
  .app-cnt__key--out { background: var(--chart-out); }
  .app-cnt__empty { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; margin-top: var(--space-3); }
  .app-cnt__empty p { flex: 1; min-width: 240px; }
  .app-cnt__chart { margin-top: var(--space-3); display: flex; flex-direction: column; gap: var(--space-2); }
  .app-cnt__chart-head { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2) var(--space-4); font-size: 14px; }
  .app-cnt__chart-head b { font-weight: 500; }
  .app-cnt__legend { display: flex; gap: var(--space-3); font-size: 13px; color: var(--ink-muted); font-variant-numeric: tabular-nums; }
  .app-cnt__toggle { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: var(--ink-muted); cursor: pointer; }
  .app-cnt__plot { position: relative; }
  .app-cnt__plot svg { display: block; width: 100%; height: auto; }
  .app-cnt__grid { stroke: var(--line-100); stroke-width: 1; }
  .app-cnt__base { stroke: var(--ink-muted); stroke-width: 1; }
  .app-cnt__tick { fill: var(--ink-muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  .app-cnt__bar--in { fill: var(--chart-in); }
  .app-cnt__bar--out { fill: var(--chart-out); }
  .app-cnt__hover { fill: var(--ink); opacity: .06; }
  .app-cnt__hit { fill: transparent; }
  .app-cnt__tip { position: absolute; top: 0; transform: translateX(-50%); display: flex; flex-direction: column; gap: 2px; padding: 6px 10px; border-radius: var(--radius-md); background: var(--bg-100); border: 1px solid var(--line-100); box-shadow: var(--shadow-overlay); font-size: 13px; font-variant-numeric: tabular-nums; pointer-events: none; white-space: nowrap; }
  .app-cnt__note { font-size: 12px; color: var(--ink-muted); margin: 0; }
  .app-cnt__table-wrap { max-height: 300px; overflow: auto; }
  .app-cnt__table { width: 100%; border-collapse: collapse; font-size: 13px; font-variant-numeric: tabular-nums; }
  .app-cnt__table th, .app-cnt__table td { padding: 4px 8px; text-align: right; border-bottom: 1px solid var(--line-100); }
  .app-cnt__table th:first-child, .app-cnt__table td:first-child { text-align: left; }
</style>
