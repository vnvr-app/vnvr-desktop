<script lang="ts">
  // Search recordings with AI: instead of
  // someone watching hours of video, VNVR looks for people and vehicles in
  // the recordings of the cameras on screen. What was analysed before
  // answers at once; the rest is scanned and results arrive as they are
  // found. A result opens the recording 5 s before it.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { keyOf, parseKey } from '../lib/wall.ts';
  import { clock, DAY_MS, type View } from '../lib/timeline.ts';
  import { appearancePicture } from '../lib/event-pictures.ts';
  import type { Appearance, AppearanceKind, ChannelCoverage, ScanProgress, TimeRange } from '../core/index.ts';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import User from '@lucide/svelte/icons/user';
  import Car from '@lucide/svelte/icons/car';
  import X from '@lucide/svelte/icons/x';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Send from '@lucide/svelte/icons/send';
  import NotifyMissing from './NotifyMissing.svelte';
  import PlateSearch from './PlateSearch.svelte';
  import ColorSearch from './ColorSearch.svelte';

  interface Props {
    /** The cameras on screen. */
    keys: string[];
    /** Midnight of the day shown, and the part of it on the timeline. */
    day: number;
    view: View;
    /** Open the recording of k at a time. */
    onjump: (k: string, at: number) => void;
    onclose: () => void;
    /** What was found, for the timeline. */
    results?: Appearance[];
  }
  let { keys, day, view, onjump, onclose, results = $bindable([]) }: Props = $props();

  /** People and vehicles, or a licence plate. */
  /** Some cameras are not being analysed, so stored results have gaps. */
  let gaps = $state(false);
  app.core?.aiStatus().then((s) => (gaps = !!s.paused || !!s.idle), () => {});
  let tab = $state<'objects' | 'color' | 'plate'>('objects');
  let person = $state(true);
  let vehicle = $state(true);
  let span = $state<'day' | 'view'>('day');
  let busy = $state(false);
  let error = $state('');
  let job = $state<ScanProgress | null>(null);
  let coverage = $state<ChannelCoverage[]>([]);
  let searched = $state(false);
  // One Telegram/Zalo message when a long scan ends. Remembered.
  const NOTIFY_KEY = 'vnvr.aiSearch.notifyDone';
  let notifyDone = $state(globalThis.localStorage?.getItem(NOTIFY_KEY) === '1');

  const kinds = $derived<AppearanceKind[]>([...(person ? (['person'] as const) : []), ...(vehicle ? (['vehicle'] as const) : [])]);
  const running = $derived(job?.state === 'running');
  const zoomed = $derived(view.len < DAY_MS);

  const ms = (rs: TimeRange[]) => rs.reduce((n, r) => n + Date.parse(r.end) - Date.parse(r.start), 0);
  const hours = (n: number) => (n >= 3600e3 ? t('{h} h', { h: Math.round((n / 3600e3) * 10) / 10 }) : t('{m} min', { m: Math.max(1, Math.round(n / 60e3)) }));
  const analysed = $derived(coverage.reduce((n, c) => n + ms(c.analyzed), 0));
  const toScan = $derived(coverage.reduce((n, c) => n + ms(c.missing), 0));
  const unrecorded = $derived(coverage.reduce((n, c) => n + ms(c.unrecorded), 0));

  // Results and progress of our job as they come.
  $effect(() => {
    const core = app.core;
    if (!core) return;
    const off1 = core.onAIResult((r) => {
      if (r.jobId !== job?.jobId || results.some((a) => a.id === r.appearance.id)) return;
      results = [...results, r.appearance].sort((a, b) => a.start.localeCompare(b.start));
    });
    const off2 = core.onScanProgress((p) => {
      if (p.jobId === job?.jobId) job = p;
    });
    return () => {
      off1();
      off2();
    };
  });

  // Turning it on or off while a scan runs applies to that scan.
  async function setNotify(on: boolean) {
    notifyDone = on;
    globalThis.localStorage?.setItem(NOTIFY_KEY, on ? '1' : '0');
    if (!app.core || !job || job.state !== 'running') return;
    try {
      await app.core.scanNotify(job.jobId, on);
    } catch (e) {
      error = errorText(e);
    }
  }

  // A new search when the cameras or the day change would be surprising:
  // they only clear what is shown.
  $effect(() => {
    void keys.join();
    void day;
    results = [];
    coverage = [];
    searched = false;
    error = '';
  });

  async function search() {
    if (!app.core || !keys.length || !kinds.length) return;
    if (running && job) await cancel();
    busy = true;
    error = '';
    try {
      const from = span === 'view' ? view.start : day;
      const to = span === 'view' ? view.start + view.len : day + DAY_MS;
      const r = await app.core.aiSearch({
        channels: keys.map((k) => parseKey(k)),
        from: new Date(from).toISOString(),
        to: new Date(Math.min(to, Date.now())).toISOString(),
        kinds,
      });
      results = r.results;
      coverage = r.coverage;
      searched = true;
      job = r.jobId ? await app.core.scanStatus(r.jobId) : null;
      if (r.jobId && notifyDone) await app.core.scanNotify(r.jobId, true);
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  async function cancel() {
    if (!app.core || !job) return;
    try {
      await app.core.cancelScan(job.jobId);
      job = { ...job, state: 'cancelled', etaSec: 0 };
    } catch (e) {
      error = errorText(e);
    }
  }

  const camName = (a: Appearance) => app.lookup(keyOf(a.deviceId, a.channel)).channel?.name ?? `CH${a.channel}`;
  const dur = (a: Appearance) => {
    const s = Math.max(1, Math.round((Date.parse(a.end) - Date.parse(a.start)) / 1000));
    return s >= 60 ? t('{m} min {s} s', { m: Math.floor(s / 60), s: s % 60 }) : t('{s} s', { s });
  };
  const what = (a: Appearance) => (a.kind === 'person' ? (a.maxCount > 1 ? t('{count} people', { count: a.maxCount }) : t('Person')) : a.kind === 'vehicle' ? t('Vehicle') : t('Other'));
  const eta = (sec: number) => (sec >= 60 ? t('about {m} min left', { m: Math.ceil(sec / 60) }) : t('less than a minute left'));

  // Pictures, loaded when shown.
  let pics = $state<Record<number, string | null>>({});
  function picture(node: HTMLElement, a: Appearance) {
    if (!a.picture || !app.core) return;
    const core = app.core;
    const io = new IntersectionObserver((es) => {
      if (!es.some((x) => x.isIntersecting)) return;
      io.disconnect();
      void appearancePicture(core, a.id).then((u) => (pics[a.id] = u));
    });
    io.observe(node);
    return { destroy: () => io.disconnect() };
  }
</script>

<aside class="app-ais" aria-label={t('Search with AI')}>
  <div class="app-ais__head">
    <ScanSearch />
    <h2>{t('Search with AI')}</h2>
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={onclose} aria-label={t('Close')} title={t('Close')}><X size={16} /></button>
  </div>

  <div class="vn-seg app-ais__tabs" role="group" aria-label={t('Find')}>
    <button aria-pressed={tab === 'objects'} onclick={() => (tab = 'objects')}>{t('People and vehicles')}</button>
    <button aria-pressed={tab === 'color'} onclick={() => (tab = 'color')}>{t('Colour')}</button>
    <button aria-pressed={tab === 'plate'} onclick={() => (tab = 'plate')}>{t('Licence plate')}</button>
  </div>

  {#if gaps && tab !== 'plate'}
    <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>
      {tab === 'objects'
        ? t('Monitoring is not running on every camera: this search goes through the recordings, on the recorder where this computer has none. It takes longer and finds nothing where nothing was recorded.')
        : t('Monitoring is not running on every camera. Colour search only looks at what was analysed at the time and does not go through recordings. Use People and vehicles for that.')}
    </div></div>
  {/if}

  {#if tab === 'plate'}
    <PlateSearch {keys} {day} {view} {onjump} />
  {:else if tab === 'color'}
    <ColorSearch {keys} {day} {view} {onjump} />
  {:else}
  <div class="app-ais__form">
    <p class="app-ais__note">
      {keys.length
        ? t('{count, plural, one {Looks through the recordings of the camera on screen.} other {Looks through the recordings of the # cameras on screen.}}', { count: keys.length })
        : t('Pick a camera on the left first.')}
    </p>
    <div class="app-ais__kinds" role="group" aria-label={t('Find')}>
      <label class="app-ais__chip"><input type="checkbox" bind:checked={person} /><User size={14} />{t('People')}</label>
      <label class="app-ais__chip"><input type="checkbox" bind:checked={vehicle} /><Car size={14} />{t('Vehicles')}</label>
    </div>
    <label class="app-ais__chip app-ais__chip--notify" title={t('One message to the notification channels in Settings when a scan of the recordings ends')}>
      <input type="checkbox" checked={notifyDone} onchange={(e) => setNotify(e.currentTarget.checked)} /><Send size={14} />{t('Telegram / Zalo when done')}
    </label>
    {#if notifyDone}<NotifyMissing compact />{/if}
    <div class="vn-seg" role="group" aria-label={t('When')}>
      <button aria-pressed={span === 'day'} onclick={() => (span = 'day')}>{t('Whole day')}</button>
      <button aria-pressed={span === 'view'} disabled={!zoomed} onclick={() => (span = 'view')} title={zoomed ? '' : t('Zoom in on the timeline to pick a shorter time.')}>{t('Time on the timeline')}</button>
    </div>
    <button class="vn-btn vn-btn--primary" disabled={busy || !keys.length || !kinds.length} onclick={search}>
      {#if busy}<LoaderCircle class="app-spin" />{t('Searching…')}{:else}<ScanSearch />{t('Search')}{/if}
    </button>
  </div>

  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}

  {#if searched}
    <div class="app-ais__status" role="status" aria-live="polite">
      {#if running && job}
        <div class="app-ais__bar"><span style:width="{(job.chunksDone / Math.max(job.chunksTotal, 1)) * 100}%"></span></div>
        <div class="app-ais__line">
          <span>{t('Analysing {done} of {total} pieces of recording, {eta}.', { done: job.chunksDone, total: job.chunksTotal, eta: eta(job.etaSec) })}</span>
          <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={cancel}>{t('Stop')}</button>
        </div>
      {:else if job?.state === 'cancelled'}
        <span>{t('Stopped. What was found so far is kept; search again to go on.')}</span>
      {:else if job?.state === 'failed'}
        <span class="app-ais__warn">{t('The recordings could not be analysed: {error}', { error: job.error ?? '' })}</span>
      {:else}
        <span>{t('Done.')} {analysed + toScan > 0 ? t('{time} of recording analysed.', { time: hours(analysed + toScan) }) : ''}</span>
      {/if}
      {#if job && job.failed > 0 && job.state !== 'failed'}
        <span class="app-ais__warn">{t('{count, plural, one {# piece could not be read from the recorder.} other {# pieces could not be read from the recorder.}}', { count: job.failed })}</span>
      {/if}
      {#if unrecorded > 0}<span class="app-ais__muted">{t('{time} has no recording.', { time: hours(unrecorded) })}</span>{/if}
    </div>

    <div class="app-ais__count">
      {t('{count, plural, =0 {Nothing found yet.} one {# found} other {# found}}', { count: results.length })}
    </div>
    <ul class="app-ais__list">
      {#each results as a (a.id)}
        <li>
          <button class="app-ais__item" onclick={() => onjump(keyOf(a.deviceId, a.channel), Date.parse(a.start) - 5000)}>
            <span class="app-evpic app-evpic--sm" use:picture={a}>
              {#if pics[a.id]}<img data-zoom src={pics[a.id]} alt="" />{:else if !a.picture}<ImageOff />{/if}
            </span>
            <span class="app-ais__text">
              <b>{clock(Date.parse(a.start))} · {what(a)}</b>
              <span>{keys.length > 1 ? `${camName(a)} · ` : ''}{dur(a)}</span>
            </span>
          </button>
        </li>
      {/each}
    </ul>
    {#if results.length}
      <p class="app-ais__disclaimer">{t('Found by the computer and may be wrong. Watch the video before drawing conclusions.')}</p>
    {/if}
  {/if}
  {/if}
</aside>

<style>
  .app-ais { display: flex; flex-direction: column; gap: var(--space-3); width: 300px; min-width: 300px; padding: var(--space-3); border-left: 1px solid var(--line-100); overflow-y: auto; background: var(--bg-000); }
  .app-ais__head { display: flex; align-items: center; gap: var(--space-2); }
  .app-ais__head h2 { margin: 0; font-size: 15px; font-weight: 600; }
  .app-ais__head :global(svg) { width: 18px; height: 18px; }
  .app-ais__tabs { align-self: stretch; display: grid; grid-template-columns: auto auto auto; }
  .app-ais__tabs button { white-space: nowrap; padding-inline: 8px; }
  .app-ais__form { display: flex; flex-direction: column; gap: var(--space-3); }
  .app-ais__note, .app-ais__disclaimer { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .app-ais__disclaimer { font-size: 12px; }
  .app-ais__kinds { display: flex; gap: var(--space-2); }
  .app-ais__chip { display: inline-flex; align-items: center; gap: 6px; padding: 4px 10px; border: 1px solid var(--line-100); border-radius: 999px; font-size: 13px; cursor: pointer; }
  .app-ais__chip:has(input:checked) { border-color: var(--brand); color: var(--brand); }
  .app-ais__chip input { margin: 0; }
  .app-ais__chip--notify { align-self: flex-start; }
  .app-ais__status { display: flex; flex-direction: column; gap: 6px; font-size: 13px; }
  .app-ais__bar { height: 4px; border-radius: 2px; background: var(--bg-200); overflow: hidden; }
  .app-ais__bar span { display: block; height: 100%; background: var(--brand); transition: width .3s; }
  .app-ais__line { display: flex; align-items: center; justify-content: space-between; gap: var(--space-2); }
  .app-ais__warn { color: var(--warn); }
  .app-ais__muted, .app-ais__count { color: var(--ink-muted); font-size: 13px; }
  .app-ais__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
  .app-ais__item { display: flex; align-items: center; gap: var(--space-2); width: 100%; padding: 6px; border: 0; border-radius: var(--radius-md); background: none; color: inherit; font: inherit; text-align: left; cursor: pointer; }
  .app-ais__item:hover { background: var(--bg-200); }
  .app-ais__text { display: flex; flex-direction: column; font-size: 13px; min-width: 0; }
  .app-ais__text b { font-weight: 500; }
  .app-ais__text span { color: var(--ink-muted); }
</style>
