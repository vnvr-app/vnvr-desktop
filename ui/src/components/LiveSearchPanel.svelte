<script lang="ts">
  // "Search with AI" on the Live wall: watch
  // the cameras of the view from now on for people or vehicles, list each one
  // as it shows up, and say so on screen. Search kinds are modules: licence
  // plates come next.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { keyOf, parseKey, type ChannelKey } from '../lib/wall.ts';
  import { clock } from '../lib/timeline.ts';
  import { eventPicture } from '../lib/event-pictures.ts';
  import { liveSearch as ls } from '../lib/liveSearch.svelte.ts';
  import EventQuickView from './EventQuickView.svelte';
  import NotifyMissing from './NotifyMissing.svelte';
  import Bell from '@lucide/svelte/icons/bell';
  import Send from '@lucide/svelte/icons/send';
  import SquareDashed from '@lucide/svelte/icons/square-dashed';
  import { aiStateLabel } from '../lib/ai-text.ts';
  import type { AIStatus, DeviceEvent } from '../core/index.ts';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import User from '@lucide/svelte/icons/user';
  import Car from '@lucide/svelte/icons/car';
  import RectangleHorizontal from '@lucide/svelte/icons/rectangle-horizontal';
  import X from '@lucide/svelte/icons/x';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    /** The cameras of the view on screen. */
    keys: ChannelKey[];
  }
  let { keys }: Props = $props();

  let error = $state('');
  let status = $state<AIStatus | null>(null);

  $effect(() => {
    const core = app.core;
    if (!core) return;
    void core.aiStatus().then((s) => (status = s), () => {});
    return core.onAIStatus((s) => (status = s));
  });
  /** The AI cannot run here yet: its files are missing, or it failed. */
  const blocked = $derived(status?.state === 'missing' || status?.state === 'downloading' || status?.state === 'failed');
  /** What is on screen is not what is being watched (cameras or kinds changed). */
  const changed = $derived(
    ls.running && (ls.keys.join() !== keys.join() || ls.startedKinds.join() !== ls.kinds.join() || ls.startedNotify !== ls.notify),
  );
  let quick = $state<DeviceEvent | null>(null);

  async function start() {
    if (!app.core) return;
    error = '';
    try {
      await ls.start(app.core, keys, (k) => parseKey(k));
    } catch (e) {
      error = errorText(e);
    }
  }


  const camName = (e: DeviceEvent) => app.lookup(keyOf(e.deviceId, e.channel)).channel?.name ?? `CH${e.channel}`;
  const what = (e: DeviceEvent) => (e.kind === 'person' ? t('Person') : t('Vehicle'));

  let pics = $state<Record<number, string | null>>({});
  $effect(() => {
    const core = app.core;
    if (!core) return;
    for (const e of ls.results) if (e.snapshot && pics[e.id] === undefined) void eventPicture(core, e.id).then((u) => (pics[e.id] = u));
  });

</script>

<aside class="app-lsp" aria-label={t('Search with AI')}>
  <div class="app-lsp__head">
    <ScanSearch />
    <h2>{t('Search with AI')}</h2>
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={() => (ls.open = false)} aria-label={t('Close')} title={t('Close; the search keeps running')}><X size={16} /></button>
  </div>

  <p class="app-lsp__note">{t('Watches the cameras of this view from now on and lists everyone and every vehicle that shows up.')}</p>

  {#if blocked && status}
    <div class="vn-banner vn-banner--warn" role="alert">
      <TriangleAlert />
      <div>
        {t('AI cannot run on this computer yet ({state}).', { state: aiStateLabel(status.state) })}
        <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={() => app.openAI()}>{t('Open Monitoring')}</button>
      </div>
    </div>
  {/if}

  <div class="app-lsp__form">
    <div class="app-lsp__label">{t('Find')}</div>
    <div class="app-lsp__kinds" role="group" aria-label={t('Find')}>
      <label class="app-lsp__chip"><input type="checkbox" bind:checked={ls.person} /><User size={14} />{t('People')}</label>
      <label class="app-lsp__chip"><input type="checkbox" bind:checked={ls.vehicle} /><Car size={14} />{t('Vehicles')}</label>
      <span class="app-lsp__chip app-lsp__chip--soon" title={t('Coming soon')}><RectangleHorizontal size={14} />{t('Licence plates')}<small>{t('Soon')}</small></span>
    </div>

    <div class="app-lsp__label">{t('When found')}</div>
    <div class="app-lsp__kinds" role="group" aria-label={t('When found')}>
      <label class="app-lsp__chip" title={t('The camera\'s tile flashes red for a few seconds')}><input type="checkbox" bind:checked={ls.flash} /><SquareDashed size={14} />{t('Flash tile')}</label>
      <label class="app-lsp__chip"><input type="checkbox" bind:checked={ls.sound} /><Bell size={14} />{t('Sound')}</label>
      <label class="app-lsp__chip" title={t('Sent with its picture to the notification channels in Settings')}><input type="checkbox" bind:checked={ls.notify} /><Send size={14} />{t('Telegram / Zalo')}</label>
    </div>
    {#if ls.notify}<NotifyMissing compact />{/if}

    {#if ls.running}
      <div class="app-lsp__live" role="status">
        <span class="app-lsp__dot"></span>
        <span>{t('{count, plural, one {Watching # camera since {time}} other {Watching # cameras since {time}}}', { count: ls.keys.length, time: clock(ls.since) })}</span>
      </div>
      {#if ls.restarted}
        <p class="app-lsp__note app-lsp__note--sm">{t('The VNVR service restarted; watching again since {time}.', { time: clock(ls.restarted) })}</p>
      {/if}
      <div class="app-lsp__actions">
        {#if changed}
          <button class="vn-btn vn-btn--primary" disabled={ls.busy || !keys.length || !ls.kinds.length} onclick={start}>{t('Apply changes')}</button>
        {/if}
        <button class="vn-btn" onclick={() => void ls.stop()}>{t('Stop')}</button>
      </div>
    {:else}
      <button class="vn-btn vn-btn--primary" disabled={ls.busy || blocked || !keys.length || !ls.kinds.length} onclick={start}>
        {#if ls.busy}<LoaderCircle class="app-spin" />{t('Starting…')}{:else}<ScanSearch />{t('Start watching')}{/if}
      </button>
      {#if !keys.length}<p class="app-lsp__note">{t('Add cameras to the wall first.')}</p>{/if}
    {/if}
  </div>

  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}

  {#if ls.running || ls.results.length}
    <div class="app-lsp__count">{t('{count, plural, =0 {Nothing yet.} one {# found} other {# found}}', { count: ls.results.length })}</div>
    <ul class="app-lsp__list">
      {#each ls.results as e (e.id)}
        <li>
          <button class="app-lsp__item" class:app-lsp__item--new={!!ls.flashing[keyOf(e.deviceId, e.channel)] && !e.end} onclick={() => (quick = e)} title={t('Watch from a few seconds before')}>
            <span class="app-evpic app-evpic--sm">
              {#if pics[e.id]}<img data-zoom src={pics[e.id]} alt="" />{:else if e.snapshot === false || (!e.snapshot && e.end)}<ImageOff />{/if}
            </span>
            <span class="app-lsp__text">
              <b>{clock(Date.parse(e.start))} · {what(e)}</b>
              <span>{camName(e)}{e.end ? '' : ` · ${t('now')}`}</span>
            </span>
          </button>
        </li>
      {/each}
    </ul>
    {#if ls.results.length}
      <p class="app-lsp__note app-lsp__note--sm">{t('Found by the computer and may be wrong. Watch the video before drawing conclusions.')}</p>
    {/if}
  {/if}
</aside>

<EventQuickView event={quick} onclose={() => (quick = null)} />

<style>
  .app-lsp { display: flex; flex-direction: column; gap: var(--space-3); width: 300px; min-width: 300px; padding: var(--space-3); border-left: 1px solid var(--line-100); overflow-y: auto; background: var(--bg-000); }
  .app-lsp__head { display: flex; align-items: center; gap: var(--space-2); }
  .app-lsp__head h2 { margin: 0; font-size: 15px; font-weight: 600; }
  .app-lsp__head :global(svg) { width: 18px; height: 18px; }
  .app-lsp__note { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .app-lsp__note--sm { font-size: 12px; }
  .app-lsp__form { display: flex; flex-direction: column; gap: var(--space-2); }
  .app-lsp__label { font-size: 12px; font-weight: 600; color: var(--ink-muted); margin-top: var(--space-1); }
  .app-lsp__kinds { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .app-lsp__chip { display: inline-flex; align-items: center; gap: 6px; padding: 4px 10px; border: 1px solid var(--line-100); border-radius: 999px; font-size: 13px; cursor: pointer; }
  .app-lsp__chip:has(input:checked) { border-color: var(--brand); color: var(--brand); }
  .app-lsp__chip input { margin: 0; }
  .app-lsp__chip--soon { cursor: default; color: var(--ink-subtle); border-style: dashed; }
  .app-lsp__chip--soon small { font-size: 10px; padding: 0 5px; border-radius: 999px; background: var(--bg-200); }
  .app-lsp__live { display: flex; align-items: center; gap: var(--space-2); font-size: 13px; margin-top: var(--space-2); }
  .app-lsp__dot { width: 8px; height: 8px; border-radius: 50%; background: var(--danger); animation: app-lsp-pulse 1.4s ease-in-out infinite; flex: none; }
  @keyframes app-lsp-pulse { 50% { opacity: .3; } }
  .app-lsp__actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .app-lsp__count { color: var(--ink-muted); font-size: 13px; }
  .app-lsp__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
  .app-lsp__item { display: flex; align-items: center; gap: var(--space-2); width: 100%; padding: 6px; border: 0; border-radius: var(--radius-md); background: none; color: inherit; font: inherit; text-align: left; cursor: pointer; }
  .app-lsp__item:hover { background: var(--bg-200); }
  .app-lsp__item--new { box-shadow: inset 3px 0 0 var(--danger); }
  .app-lsp__text { display: flex; flex-direction: column; font-size: 13px; min-width: 0; }
  .app-lsp__text b { font-weight: 500; }
  .app-lsp__text span { color: var(--ink-muted); }
  @media (prefers-reduced-motion: reduce) { .app-lsp__dot { animation: none; } }
</style>
