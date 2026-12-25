<script lang="ts">
  // Plate search: the plates
  // VNVR AI read on the cameras on screen, live or in the recordings now. Every result says how it matched
  // ("Off by 1 character (1≠3)", "Look-alike 1↔7") and how sure the read
  // is; a camera that could not read plates says so instead of finding
  // nothing. A result opens the recording 5 s before the vehicle.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { keyOf, parseKey } from '../lib/wall.ts';
  import { clock, DAY_MS, type View } from '../lib/timeline.ts';
  import { canSearch, confidenceLabel, displayPlate, editedPositions, explainMatch, plateClassName, plateColorLabel } from '../lib/plates.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import type { AIPlateClassesResult, AIPlatesSearchParams, ChannelCoverage, PlateCamera, PlateHit, PlateMode, ScanProgress } from '../core/index.ts';
  import PlateClassesDialog from './PlateClassesDialog.svelte';
  import Settings2 from '@lucide/svelte/icons/settings-2';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import ImageOff from '@lucide/svelte/icons/image-off';

  interface Props {
    keys: string[];
    day: number;
    view: View;
    onjump: (k: string, at: number) => void;
  }
  let { keys, day, view, onjump }: Props = $props();

  const MODES: PlateMode[] = ['fuzzy', 'exact', 'prefix', 'pattern'];
  let text = $state('');
  let mode = $state<PlateMode>('fuzzy');
  let span = $state<'day' | 'view'>('day');
  let busy = $state(false);
  let error = $state('');
  let results = $state<PlateHit[]>([]);
  let unread = $state.raw<PlateHit[]>([]);
  let unreadTotal = $state(0);
  let cameras = $state<PlateCamera[]>([]);
  let searched = $state(false);
  /** Plate types (what plate colours mean); none when off. */
  let classes = $state<AIPlateClassesResult | null>(null);
  /** The type picked: '' all, 'none' plates of no type, else a class id. */
  let kind = $state('');
  let editTypes = $state(false);

  $effect(() => {
    app.core?.plateClasses().then((r) => (classes = r), () => (classes = null));
  });
  const types = $derived(classes?.effective ?? []);
  const PLATE_BG: Record<string, string> = { white: '#f4f4f0', yellow: '#f2c230', blue: '#1f4fa8', red: '#c0281f', green: '#2e8b45', black: '#151515' };

  const zoomed = $derived(view.len < DAY_MS);
  /** No text with a type picked: every plate of that type. */
  const byType = $derived(!text.trim() && kind !== '');
  const ok = $derived(keys.length > 0 && (byType || canSearch(text, mode)));
  const blind = $derived(cameras.filter((c) => c.readability === 'none'));
  const partial = $derived(cameras.filter((c) => c.readability === 'partial'));

  /** The reading of recordings this search started. */
  let job = $state.raw<ScanProgress | null>(null);
  let coverage = $state.raw<ChannelCoverage[]>([]);
  let scanError = $state('');
  let asked: AIPlatesSearchParams | null = null;
  const running = $derived(job?.state === 'running');
  const unrecorded = $derived(coverage.some((c) => c.unrecorded.length > 0));

  // As the recordings are read, ask again for what is stored now.
  $effect(() => {
    const core = app.core;
    if (!core) return;
    return core.onScanProgress((p) => {
      if (p.jobId !== job?.jobId) return;
      const more = p.found !== job.found || p.state !== job.state;
      job = p;
      if (more) void refresh();
    });
  });

  async function refresh() {
    const params = asked;
    if (!app.core || !params) return;
    try {
      const r = await app.core.aiPlatesSearch(params);
      if (params !== asked) return;
      results = r.results;
      unread = r.unread ?? [];
      unreadTotal = r.unreadTotal ?? 0;
      cameras = r.cameras;
    } catch (e) {
      error = errorText(e);
    }
  }

  async function stop() {
    if (!app.core || !job) return;
    try {
      await app.core.cancelScan(job.jobId);
      job = { ...job, state: 'cancelled' };
    } catch (e) {
      error = errorText(e);
    }
  }

  $effect(() => {
    void keys.join();
    void day;
    job = null;
    coverage = [];
    scanError = '';
    asked = null;
    results = [];
    unread = [];
    unreadTotal = 0;
    cameras = [];
    searched = false;
    error = '';
  });

  const modeLabel = (m: PlateMode) => (m === 'fuzzy' ? t('Close match') : m === 'exact' ? t('Exact') : m === 'prefix' ? t('Starts with') : t('Pattern'));
  const modeHint = (m: PlateMode) =>
    m === 'fuzzy'
      ? t('Also finds plates read with one wrong or look-alike character (1↔7, 0↔D, 8↔B).')
      : m === 'exact'
        ? t('Only plates read exactly like this.')
        : m === 'prefix'
          ? t('Plates that start with this, e.g. a province and series: 51F.')
          : t('? stands for one character, * for any: 27H*, *2222, 27?2222.');

  async function search() {
    if (!app.core || !ok) return;
    if (running) await stop();
    busy = true;
    error = '';
    job = null;
    try {
      const from = span === 'view' ? view.start : day;
      const to = span === 'view' ? view.start + view.len : day + DAY_MS;
      const params: AIPlatesSearchParams = {
        channels: keys.map((k) => parseKey(k)),
        from: new Date(from).toISOString(),
        to: new Date(Math.min(to, Date.now())).toISOString(),
        plate: byType ? { text: '', mode: 'all' } : { text, mode },
        ...(kind ? { classes: [kind] } : {}),
      };
      const r = await app.core.aiPlatesSearch({ ...params, scan: true });
      asked = params;
      results = r.results;
      unread = r.unread ?? [];
      unreadTotal = r.unreadTotal ?? 0;
      cameras = r.cameras;
      coverage = r.coverage ?? [];
      scanError = r.scanError ? t(r.scanError) : '';
      searched = true;
      job = r.jobId ? await app.core.scanStatus(r.jobId) : null;
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  const camName = (deviceId: string, channel: number) => app.lookup(keyOf(deviceId, channel)).channel?.name ?? `CH${channel}`;
  const img = (b64?: string) => (b64 ? `data:image/jpeg;base64,${b64}` : '');
  /** The plate with the characters that differ from the query marked. */
  const chars = (h: PlateHit) => {
    const shown = h.plate ? h.display : '';
    const marks = h.match.mode === 'fuzzy' && !h.match.alt ? editedPositions(h.match) : new Set<number>();
    // Positions are in the normalised text; skip the dash and dot.
    let i = 0;
    return [...shown].map((c) => {
      const isChar = /[A-Z0-9]/.test(c);
      const mark = isChar && marks.has(i);
      if (isChar) i++;
      return { c, mark };
    });
  };
</script>

<div class="app-ps">
  <form class="app-ps__form" onsubmit={(e) => { e.preventDefault(); void search(); }}>
    <label class="app-ps__label" for="ps-text">{t('Licence plate')}</label>
    <input id="ps-text" class="vn-input app-ps__input" bind:value={text} placeholder="51F-123.45" autocomplete="off" spellcheck="false" maxlength="16" />
    <div class="app-ps__modes" role="group" aria-label={t('How to match')}>
      {#each MODES as m (m)}
        <button type="button" class="app-ps__chip" aria-pressed={mode === m} onclick={() => (mode = m)}>{modeLabel(m)}</button>
      {/each}
    </div>
    <p class="app-ps__hint">{modeHint(mode)}</p>
    {#if types.length}
      <div class="app-ps__types">
        <span class="app-ps__label">{t('Plate type')}</span>
        <div class="app-ps__modes" role="group" aria-label={t('Plate type')}>
          <button type="button" class="app-ps__chip" aria-pressed={kind === ''} onclick={() => (kind = '')}>{t('All')}</button>
          {#each types as k (k.id)}
            <button type="button" class="app-ps__chip" aria-pressed={kind === k.id} onclick={() => (kind = k.id)}>
              {#each k.colors ?? [] as c (c)}<span class="app-ps__sw" style:background={PLATE_BG[c]} aria-hidden="true"></span>{/each}{plateClassName(k.name)}
            </button>
          {/each}
          <button type="button" class="app-ps__chip" aria-pressed={kind === 'none'} onclick={() => (kind = 'none')}>{t('No type')}</button>
        </div>
        {#if byType}<p class="app-ps__hint">{t('No plate number typed: finds every plate of this type.')}</p>{/if}
      </div>
    {/if}
    <button type="button" class="vn-btn vn-btn--ghost vn-btn--sm app-ps__types-btn" onclick={() => (editTypes = true)}><Settings2 />{types.length ? t('Plate types…') : t('Tell plate types by colour…')}</button>
    <div class="vn-seg" role="group" aria-label={t('When')}>
      <button type="button" aria-pressed={span === 'day'} onclick={() => (span = 'day')}>{t('Whole day')}</button>
      <button type="button" aria-pressed={span === 'view'} disabled={!zoomed} onclick={() => (span = 'view')} title={zoomed ? '' : t('Zoom in on the timeline to pick a shorter time.')}>{t('Time on the timeline')}</button>
    </div>
    <button class="vn-btn vn-btn--primary" type="submit" disabled={busy || !ok}>
      {#if busy}<LoaderCircle class="app-spin" />{t('Searching…')}{:else}<ScanSearch />{t('Find plate')}{/if}
    </button>
  </form>

  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}

  {#if searched}
    {#if job}
      <div class="app-ps__scan" role="status">
        {#if running}
          <LoaderCircle class="app-spin" />
          <span>{t('Reading plates in the recordings: {done} of {total} pieces.', { done: job.chunksDone, total: job.chunksTotal })}</span>
          <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={stop}>{t('Stop')}</button>
        {:else if job.state === 'cancelled'}
          <span>{t('Stopped. What was found so far is kept; search again to go on.')}</span>
        {:else if job.state === 'failed'}
          <span class="app-ps__warn">{t('The recordings could not be analysed: {error}', { error: job.error ?? '' })}</span>
        {:else}
          <span>{t('All recordings of this time were read.')}{job.failed ? ` ${t('{count, plural, one {# piece could not be read from the recorder.} other {# pieces could not be read from the recorder.}}', { count: job.failed })}` : ''}</span>
        {/if}
      </div>
    {/if}
    {#if scanError}<div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{t('The recordings are not being read: {reason}. Only plates read before are shown.', { reason: scanError })}</div></div>{/if}
    {#if unrecorded}<p class="app-ps__note">{t('Part of this time has no recording: vehicles then are only found if they were read live.')}</p>{/if}
    {#each blind as c (c.deviceId + c.channel)}
      <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>
        {t('{camera} could not read plates in this time: {read} of {count} vehicles. It may be too far, at an angle or blurred; the camera settings page has tips.', { camera: camName(c.deviceId, c.channel), read: c.read, count: c.vehicles })}
      </div></div>
    {/each}
    {#each partial as c (c.deviceId + c.channel)}
      <p class="app-ps__note">{t('{camera} read only some plates: {read} of {count} vehicles.', { camera: camName(c.deviceId, c.channel), read: c.read, count: c.vehicles })}</p>
    {/each}
    {#if !running && !cameras.some((c) => c.vehicles > 0)}
      <p class="app-ps__note">{t('No plate was read in this time, neither live nor in the recordings.')}</p>
    {/if}

    {#if !running || results.length}<div class="app-ps__count">{t('{count, plural, =0 {No plate found.} one {# plate found} other {# plates found}}', { count: results.length })}</div>{/if}
    <ul class="app-ps__list">
      {#each results as h (h.id)}
        <li>
          <button class="app-ps__item" onclick={() => onjump(keyOf(h.deviceId, h.channel), Date.parse(h.first) - 5000)}>
            <span class="app-ps__pics">
              <span class="app-ps__plate">{#if h.plateJpeg}<img data-zoom src={img(h.plateJpeg)} alt={t('Plate')} />{:else}<ImageOff />{/if}</span>
              <span class="app-ps__veh">{#if h.vehicleJpeg}<img data-zoom src={img(h.vehicleJpeg)} alt={t('Vehicle')} />{:else}<ImageOff />{/if}</span>
            </span>
            <span class="app-ps__text">
              <span class="app-ps__top">
                {#if h.plate}
                  <b class="app-ps__num">{#each chars(h) as ch, i (i)}<span class:app-ps__diff={ch.mark}>{ch.c}</span>{/each}</b>
                {:else}
                  <b class="app-ps__num app-ps__num--unread">{t('Unreadable')}</b>
                {/if}
                <span class="app-ps__badge app-ps__badge--{h.confidence}" title={t('Read score {score}', { score: Math.round(h.score * 100) / 100 })}>{confidenceLabel(h.confidence)}</span>
                {#if h.className || (h.color && h.color !== 'unknown')}
                  <span class="app-ps__type" title={plateColorLabel(h.color)}>
                    {#if h.color && PLATE_BG[h.color]}<span class="app-ps__sw" style:background={PLATE_BG[h.color]} aria-hidden="true"></span>{/if}{h.className ? plateClassName(h.className) : plateColorLabel(h.color)}
                  </span>
                {/if}
              </span>
              <span class="app-ps__why">
                {#if !h.plate && h.match.alt}
                  {t('Best guess {plate}: watch the video to check.', { plate: displayPlate(h.match.alt, h.class === 'motorcycle') })}
                {:else}
                  {explainMatch(h.match, h.class === 'motorcycle')}
                {/if}
              </span>
              <span class="app-ps__meta">{clock(Date.parse(h.first))} · {classLabel(h.class === 'motorcycle' ? 'motorbike' : h.class)}{keys.length > 1 ? ` · ${camName(h.deviceId, h.channel)}` : ''}</span>
            </span>
          </button>
        </li>
      {/each}
    </ul>
    {#if unreadTotal}
      <div class="app-ps__count">{t('{count, plural, one {# vehicle without a readable plate} other {# vehicles without a readable plate}}', { count: unreadTotal })}</div>
      <p class="app-ps__note">{t('The one you look for may be among them: check by eye, and open the recording.')}{unreadTotal > unread.length ? ` ${t('The newest {n} are shown; narrow the time to see the others.', { n: unread.length })}` : ''}</p>
      <ul class="app-ps__unread">
        {#each unread as h (h.id)}
          <li>
            <button onclick={() => onjump(keyOf(h.deviceId, h.channel), Date.parse(h.first) - 5000)}>
              {#if h.vehicleJpeg}<img data-zoom src={img(h.vehicleJpeg)} alt={t('Vehicle')} />{:else}<ImageOff />{/if}
              <span>{clock(Date.parse(h.first))} · {classLabel(h.class === 'motorcycle' ? 'motorbike' : h.class)}{keys.length > 1 ? ` · ${camName(h.deviceId, h.channel)}` : ''}</span>
            </button>
          </li>
        {/each}
      </ul>
    {/if}
    {#if results.length}
      <p class="app-ps__note">{t('Read by the computer and may be wrong. Watch the video before drawing conclusions.')}</p>
    {/if}
  {/if}
</div>

<PlateClassesDialog open={editTypes} onclose={() => (editTypes = false)} onsaved={(r) => { classes = r; if (kind && kind !== 'none' && !r.effective.some((k) => k.id === kind)) kind = ''; }} />

<style>
  .app-ps { display: flex; flex-direction: column; gap: var(--space-3); }
  .app-ps__unread { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-2); }
  .app-ps__unread button { display: flex; flex-direction: column; gap: 4px; width: 100%; padding: 4px; border: 1px solid var(--line-100); border-radius: var(--radius-md); background: none; color: inherit; font: inherit; font-size: 12px; text-align: left; cursor: pointer; }
  .app-ps__unread img { width: 100%; aspect-ratio: 4 / 3; object-fit: contain; background: var(--bg-200); }
  .app-ps__scan { display: flex; align-items: center; gap: var(--space-2); font-size: 13px; color: var(--ink-muted); }
  .app-ps__scan span { flex: 1; }
  .app-ps__scan :global(svg) { width: 16px; height: 16px; flex-shrink: 0; }
  .app-ps__warn { color: var(--danger-ink, var(--ink)); }
  .app-ps__form { display: flex; flex-direction: column; gap: var(--space-2); }
  .app-ps__label { font-size: 13px; font-weight: 500; }
  .app-ps__input { font-family: var(--font-mono, ui-monospace, monospace); font-size: 16px; letter-spacing: .04em; text-transform: uppercase; }
  .app-ps__modes { display: flex; flex-wrap: wrap; gap: 6px; }
  .app-ps__chip { padding: 3px 10px; border: 1px solid var(--line-100); border-radius: 999px; background: none; color: inherit; font: inherit; font-size: 13px; cursor: pointer; }
  .app-ps__chip[aria-pressed='true'] { border-color: var(--brand); color: var(--brand); }
  .app-ps__hint, .app-ps__note { margin: 0; font-size: 12px; color: var(--ink-muted); }
  .app-ps .vn-seg { align-self: flex-start; }
  .app-ps__count { color: var(--ink-muted); font-size: 13px; }
  .app-ps__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
  .app-ps__item { display: flex; gap: var(--space-2); width: 100%; padding: 6px; border: 0; border-radius: var(--radius-md); background: none; color: inherit; font: inherit; text-align: left; cursor: pointer; }
  .app-ps__item:hover { background: var(--bg-200); }
  .app-ps__pics { display: flex; flex-direction: column; gap: 4px; flex: none; width: 84px; }
  .app-ps__plate, .app-ps__veh { display: grid; place-items: center; width: 84px; border-radius: 4px; overflow: hidden; background: var(--bg-200); color: var(--ink-muted); }
  .app-ps__plate { height: 36px; }
  .app-ps__veh { height: 56px; }
  .app-ps__plate img, .app-ps__veh img { width: 100%; height: 100%; object-fit: contain; }
  .app-ps__veh img { object-fit: cover; }
  .app-ps__plate :global(svg), .app-ps__veh :global(svg) { width: 16px; height: 16px; }
  .app-ps__text { display: flex; flex-direction: column; gap: 2px; min-width: 0; font-size: 13px; }
  .app-ps__top { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .app-ps__num { font-family: var(--font-mono, ui-monospace, monospace); font-size: 15px; font-weight: 600; letter-spacing: .03em; }
  .app-ps__num--unread { font-family: inherit; font-size: 13px; font-weight: 500; color: var(--warn); letter-spacing: 0; }
  .app-ps__diff { color: var(--warn); text-decoration: underline; text-underline-offset: 3px; }
  .app-ps__badge { padding: 0 6px; border-radius: 999px; font-size: 11px; line-height: 18px; white-space: nowrap; border: 1px solid currentColor; }
  .app-ps__badge--high { color: var(--ok, #1a7f37); }
  .app-ps__badge--medium { color: var(--warn); }
  .app-ps__badge--low, .app-ps__badge--unreadable { color: var(--danger, #c62828); }
  .app-ps__why { color: var(--ink); }
  .app-ps__types { display: flex; flex-direction: column; gap: 6px; }
  .app-ps__types-btn { align-self: flex-start; }
  .app-ps__sw { display: inline-block; width: 14px; height: 10px; margin-right: 5px; border-radius: 2px; border: 1px solid var(--line-200, #888); vertical-align: -1px; }
  .app-ps__type { display: inline-flex; align-items: center; padding: 0 6px; border-radius: 999px; font-size: 11px; line-height: 18px; white-space: nowrap; background: var(--bg-200); }
  .app-ps__meta { color: var(--ink-muted); font-size: 12px; }
</style>
