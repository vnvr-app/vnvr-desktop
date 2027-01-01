<script lang="ts">
  // Plate lookup, on the Monitoring page: every vehicle kept, of all cameras,
  // read or not, narrowed by plate, camera, kind, vehicle list, day and hour.
  // It reads again every ten seconds while the first page is on screen.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { keyOf } from '../lib/wall.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { confidenceLabel, plateClassName } from '../lib/plates.ts';
  import { errorText } from '../lib/errors.ts';
  import { emptyView, filterCount, plateLog, toFilter } from '../lib/plate-log.svelte.ts';
  import { RpcError, type PlateLogCounts, type PlateLogHit } from '../core/index.ts';
  import DayInput from './DayInput.svelte';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import Search from '@lucide/svelte/icons/search';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import Play from '@lucide/svelte/icons/play';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  const PAGE = 30;
  const EVERY_MS = 10_000;
  const CLASSES = ['car', 'motorcycle', 'truck', 'bus'];

  const v = $derived(plateLog.view);
  /** Typed, and searched for with Enter or the button. */
  let typed = $state(plateLog.view.text);
  let page = $state(0);
  let list = $state.raw<PlateLogHit[]>([]);
  let total = $state(0);
  let counts = $state.raw<PlateLogCounts | null>(null);
  let updatedAt = $state<number | null>(null);
  let busy = $state(false);
  let error = $state('');
  let old = $state(false);
  let groups = $state.raw<string[]>([]);

  let seq = 0;
  async function load() {
    const core = app.core;
    if (!core) return;
    const n = ++seq;
    busy = true;
    try {
      const r = await core.plateLog({ ...toFilter(plateLog.view), offset: page * PAGE, limit: PAGE });
      if (n !== seq) return;
      list = r.plates;
      total = r.total;
      counts = r.counts;
      updatedAt = Date.now();
      error = '';
    } catch (e) {
      if (n !== seq) return;
      if (RpcError.from(e).code === -32601) old = true;
      else error = errorText(e);
    } finally {
      if (n === seq) busy = false;
    }
  }

  // A filter or a page changed.
  $effect(() => {
    if (!app.core) return;
    void JSON.stringify(plateLog.view);
    void page;
    untrack(() => void load());
  });
  $effect(() => {
    if (!plateLog.auto || page > 0 || old) return;
    const id = setInterval(() => !document.hidden && !busy && void load(), EVERY_MS);
    return () => clearInterval(id);
  });
  $effect(() => {
    app.core?.fleet().then((r) => (groups = [...new Set(r.vehicles.map((x) => x.group ?? '').filter(Boolean))].sort((a, b) => a.localeCompare(b))), () => (groups = []));
  });

  function set(p: Partial<typeof plateLog.view>) {
    page = 0;
    Object.assign(plateLog.view, p);
  }
  function search() {
    if (typed.trim() === plateLog.view.text && page === 0) void load();
    else set({ text: typed.trim() });
  }
  function clear() {
    typed = '';
    page = 0;
    plateLog.view = emptyView();
  }

  const devices = $derived(app.devices.filter((d) => !d.remote));
  const pages = $derived(Math.max(1, Math.ceil(total / PAGE)));
  const num = $derived(new Intl.NumberFormat(currentLanguage()));
  const clock = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit', second: '2-digit' }));
  const dated = $derived(new Intl.DateTimeFormat(currentLanguage(), { day: '2-digit', month: '2-digit', year: 'numeric' }));
  const stats = $derived(
    counts && [
      { label: t('Total'), n: counts.total, hint: t('Vehicles are kept for 30 days.') },
      { label: t('Today'), n: counts.today },
      { label: t('Plate read'), n: counts.read, tone: 'ok' },
      { label: t('Unreadable'), n: counts.unread, tone: 'warn' },
      { label: t('In the vehicle list'), n: counts.listed, tone: 'brand', hint: t('Plates read exactly as in the list of Vehicle history.') },
    ],
  );
  const camera = (h: PlateLogHit) => app.device(h.deviceId)?.channels.find((c) => c.index === h.channel);
  const img = (b: string) => `data:image/jpeg;base64,${b}`;
</script>

<section class="vn-card pl" aria-labelledby="pl-title">
  <div class="pl-head">
    <div class="pl-title">
      <div class="vn-section__head"><ScanSearch class="vn-ico--lg" /><h2 id="pl-title">{t('Plate lookup')}</h2></div>
      <p class="pl-note">{t('Every vehicle seen by the cameras that read plates, on all recorders.')}</p>
    </div>
    {#if stats}
      <dl class="pl-stats">
        {#each stats as s (s.label)}<div title={s.hint}><dt>{s.label}</dt><dd class={s.tone ? `pl-n--${s.tone}` : ''}>{num.format(s.n)}</dd></div>{/each}
      </dl>
    {/if}
  </div>

  {#if old}
    <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{t('This VNVR service is too old for plate lookup. Update VNVR on this computer.')}</div></div>
  {:else}
    <form class="pl-search" role="search" onsubmit={(e) => { e.preventDefault(); search(); }}>
      <input class="vn-input vn-plate pl-text" bind:value={typed} aria-label={t('Licence plate')} placeholder={t('Any part of a plate, such as 51F or 123.45')} autocomplete="off" spellcheck="false" maxlength="24" />
      <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit"><Search />{t('Look up')}</button>
      <button class="vn-btn vn-btn--lg" type="button" disabled={!filterCount(v) && !typed} onclick={clear}>{t('Clear filters')}</button>
      <button class="vn-btn vn-btn--lg {plateLog.auto ? 'vn-btn--soft' : 'vn-btn--ghost'}" type="button" aria-pressed={plateLog.auto} title={t('Reads the list again every 10 seconds')} onclick={() => (plateLog.auto = !plateLog.auto)}>
        <RefreshCw />{plateLog.auto ? t('Auto refresh: on') : t('Auto refresh: off')}
      </button>
    </form>
    <label class="pl-near"><input type="checkbox" checked={v.near} onchange={(e) => set({ near: e.currentTarget.checked })} />{t('Also plates that are nearly the same (1↔7, 0↔D, 8↔B)')}</label>

    <div class="pl-filters">
      <div class="vn-field"><label for="pl-status">{t('Status')}</label>
        <select id="pl-status" class="vn-input" value={v.status} onchange={(e) => set({ status: e.currentTarget.value as typeof v.status })}>
          <option value="">{t('All')}</option><option value="read">{t('Plate read')}</option><option value="unread">{t('Unreadable')}</option>
        </select></div>
      <div class="vn-field"><label for="pl-cam">{t('Camera')}</label>
        <select id="pl-cam" class="vn-input" value={v.camera} onchange={(e) => set({ camera: e.currentTarget.value })}>
          <option value="">{t('All cameras')}</option>
          {#each devices as d (d.id)}
            {#if d.channels.length > 1}
              <optgroup label={d.name}>
                <option value={d.id}>{t('All of {name}', { name: d.name })}</option>
                {#each d.channels as c (c.index)}<option value={keyOf(d.id, c.index)}>{c.name}</option>{/each}
              </optgroup>
            {:else if d.channels[0]}<option value={keyOf(d.id, d.channels[0].index)}>{d.channels[0].name}</option>{/if}
          {/each}
        </select></div>
      <div class="vn-field"><label for="pl-class">{t('Vehicle type')}</label>
        <select id="pl-class" class="vn-input" value={v.class} onchange={(e) => set({ class: e.currentTarget.value })}>
          <option value="">{t('All')}</option>
          {#each CLASSES as c (c)}<option value={c}>{classLabel(c)}</option>{/each}
        </select></div>
      <div class="vn-field"><label for="pl-list">{t('Vehicle list')}</label>
        <select id="pl-list" class="vn-input" value={v.list} onchange={(e) => set({ list: e.currentTarget.value })}>
          <option value="">{t('All')}</option><option value="yes">{t('In the list')}</option><option value="no">{t('Not in the list')}</option>
          {#if groups.length}<optgroup label={t('Group')}>{#each groups as g (g)}<option value="g:{g}">{g}</option>{/each}</optgroup>{/if}
        </select></div>
      <div class="vn-field"><label for="pl-from">{t('From day')}</label>
        <div class="vn-input pl-day" class:pl-day--none={!v.fromDay}><DayInput id="pl-from" value={v.fromDay} label={t('From day')} none={t('Any day')} onchange={(d) => set({ fromDay: d })} /></div></div>
      <div class="vn-field"><label for="pl-to">{t('To day')}</label>
        <div class="vn-input pl-day" class:pl-day--none={!v.toDay}><DayInput id="pl-to" value={v.toDay} label={t('To day')} none={t('Any day')} onchange={(d) => set({ toDay: d })} /></div></div>
      <div class="vn-field"><label for="pl-ft">{t('From time')}</label><input id="pl-ft" class="vn-input" type="time" value={v.fromTime} onchange={(e) => set({ fromTime: e.currentTarget.value })} /></div>
      <div class="vn-field"><label for="pl-tt">{t('To time')}</label><input id="pl-tt" class="vn-input" type="time" value={v.toTime} onchange={(e) => set({ toTime: e.currentTarget.value })} /></div>
    </div>
    {#if v.fromTime && v.toTime && v.fromTime > v.toTime}<p class="pl-note">{t('These hours run over midnight: from {from} to {to} the next day.', { from: v.fromTime, to: v.toTime })}</p>{/if}
  {/if}
</section>

{#if !old}
  <section class="vn-card pl" aria-label={t('Results')}>
    <div class="pl-bar" role="status">
      {#if updatedAt}
        <b>{t('{count, plural, =0 {No vehicle found} one {# vehicle found} other {# vehicles found}}', { count: total })}</b>
        <span class="pl-note">{t('Updated at {time}', { time: clock.format(updatedAt) })}</span>
      {:else if !error}<LoaderCircle class="app-spin" />{t('Loading…')}{/if}
    </div>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}

    {#if list.length}
      <ul class="pl-list">
        {#each list as h (h.id)}
          {@const cam = camera(h)}
          <li class="pl-item">
            <span class="pl-veh">{#if h.vehicleJpeg}<img data-zoom src={img(h.vehicleJpeg)} alt={t('Vehicle')} />{:else}<ImageOff />{/if}</span>
            <span class="pl-crop">{#if h.plateJpeg}<img data-zoom src={img(h.plateJpeg)} alt={t('Plate')} />{:else}<ImageOff />{/if}</span>
            <div class="pl-cell pl-cell--plate">
              {#if h.plate}<b class="vn-plate pl-num">{h.display || h.plate}</b><span class="pl-sure--{h.confidence}">{confidenceLabel(h.confidence)}</span>
              {:else}<b class="pl-none">{t('Unreadable')}</b>{/if}
            </div>
            <div class="pl-cell pl-cell--kind">
              <span class="pl-main">{classLabel(h.class)}</span>
              {#if h.className}<span>{plateClassName(h.className)}</span>{/if}
            </div>
            <div class="pl-cell pl-cell--list">
              {#if h.listed}<span class="vn-badge vn-badge--brand">{h.group || t('In the list')}</span>{#if h.vehicleName}<span>{h.vehicleName}</span>{/if}{/if}
            </div>
            <div class="pl-cell pl-cell--cam">
              <span class="pl-main">{cam?.name ?? t('Removed camera')}</span>
              <span>{app.device(h.deviceId)?.name ?? ''}</span>
            </div>
            <div class="pl-cell pl-cell--time">
              <span class="pl-main">{clock.format(new Date(h.first))}</span>
              <span>{dated.format(new Date(h.first))}</span>
            </div>
            <button class="vn-btn vn-btn--ghost vn-btn--icon" disabled={!cam} title={t('Open this camera in Playback')} aria-label={t('Open this camera in Playback')}
              onclick={() => app.openPlayback(keyOf(h.deviceId, h.channel), Date.parse(h.first) - 5000)}><Play /></button>
          </li>
        {/each}
      </ul>
    {:else if updatedAt && !error}
      <p class="pl-note">{filterCount(v) ? t('Nothing matches these filters. Clear some of them, or try fewer characters of the plate.') : t('No vehicle was seen yet. Plates are read on cameras with plate reading turned on in their AI settings.')}</p>
    {/if}

    {#if pages > 1 || page > 0}
      <nav class="pl-pages" aria-label={t('Pages')}>
        <button class="vn-btn vn-btn--sm" disabled={page === 0} onclick={() => page--}><ChevronLeft />{t('Newer')}</button>
        <span>{t('Page {page} of {pages}', { page: num.format(page + 1), pages: num.format(pages) })}</span>
        <button class="vn-btn vn-btn--sm" disabled={page + 1 >= pages} onclick={() => page++}>{t('Older')}<ChevronRight /></button>
        {#if page > 0 && plateLog.auto}<span class="pl-note">{t('The list refreshes by itself on the first page only.')}</span>{/if}
      </nav>
    {/if}
    {#if list.length}<p class="pl-note">{t('Read by the computer and may be wrong. Watch the video before drawing conclusions.')}</p>{/if}
  </section>
{/if}

<style>
  .pl { gap: var(--space-3); min-width: 0; container-type: inline-size; }
  .pl-head { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-3) var(--space-5, 24px); }
  .pl-title { flex: 1 1 280px; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
  .pl-note { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .pl-stats { display: flex; flex-wrap: wrap; gap: var(--space-2); margin: 0; }
  .pl-stats div { min-width: 76px; padding: 6px 12px; border: 1px solid var(--line-100); border-radius: var(--radius-md); background: var(--bg-200); }
  .pl-stats dt { font-size: 12px; color: var(--ink-muted); white-space: nowrap; }
  .pl-stats dd { margin: 0; font-size: 18px; font-weight: 600; font-variant-numeric: tabular-nums; }
  .pl-n--ok { color: var(--ok); }
  .pl-n--warn { color: var(--warn); }
  .pl-n--brand { color: var(--brand); }
  .pl-search { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  .pl-text { flex: 1 1 260px; width: auto; min-width: 0; font-size: 16px; }
  .pl-near { display: inline-flex; align-items: center; gap: var(--space-2); align-self: flex-start; font-size: 13px; cursor: pointer; }
  .pl-filters { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: var(--space-3); }
  .pl-day { display: flex; align-items: center; position: relative; }
  .pl-day--none { color: var(--ink-subtle); }
  .pl-day :global(.app-pb__date) { position: static; padding: 0; font-size: 14px; }
  .pl-bar { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); font-size: 14px; }
  .pl-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
  .pl-item { display: grid; grid-template-columns: 104px 92px minmax(130px, 1.2fr) minmax(90px, .8fr) minmax(90px, 1fr) minmax(110px, 1.2fr) 96px 36px; align-items: center; gap: var(--space-3); padding: var(--space-2) 0; border-top: 1px solid var(--line-100); }
  .pl-item:first-child { border-top: 0; }
  .pl-veh, .pl-crop { display: grid; place-items: center; border-radius: 4px; overflow: hidden; background: var(--bg-200); color: var(--ink-muted); }
  .pl-veh { width: 104px; height: 64px; }
  .pl-crop { width: 92px; height: 44px; }
  .pl-veh img { width: 100%; height: 100%; object-fit: cover; }
  .pl-crop img { width: 100%; height: 100%; object-fit: contain; }
  .pl-cell { display: flex; flex-direction: column; align-items: flex-start; gap: 3px; min-width: 0; font-size: 12px; color: var(--ink-muted); overflow-wrap: anywhere; }
  .pl-main { font-size: 14px; color: var(--ink); }
  .pl-cell--time { font-variant-numeric: tabular-nums; }
  .pl-num { font-size: 17px; color: var(--ink); }
  .pl-none { font-size: 14px; font-weight: 500; color: var(--warn); }
  .pl-sure--high { color: var(--ok); }
  .pl-sure--medium { color: var(--warn); }
  .pl-sure--low { color: var(--danger); }
  .pl-pages { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-3); font-size: 13px; font-variant-numeric: tabular-nums; }
  @container (max-width: 860px) {
    .pl-filters { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .pl-item { grid-template-columns: 104px minmax(0, 1fr) minmax(0, 1fr) 36px; }
    .pl-veh { grid-row: span 2; }
    .pl-crop { display: none; }
    .pl-cell--list:empty { display: none; }
    .pl-item > button { grid-column: 4; grid-row: 1; }
    .pl-item > .pl-cell--plate { grid-column: 2; grid-row: 1; }
    .pl-item > .pl-cell--time { grid-column: 3; grid-row: 1; }
    .pl-item > .pl-cell--cam { grid-column: 2; grid-row: 2; }
    .pl-item > .pl-cell--kind { grid-column: 3; grid-row: 2; }
    .pl-item > .pl-cell--list { grid-column: 2 / 4; grid-row: 3; }
  }
</style>
