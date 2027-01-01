<script lang="ts">
  import LoadRing from './LoadRing.svelte';
  import CopyReport from './CopyReport.svelte';
  // Quick look at a detection without leaving the page: the recording from
  // a few seconds before it (QUICK_LEAD_MS), with its picture one click away
  // and a way into Playback for more.
  import Dialog from './Dialog.svelte';
  import VideoSurface, { type SurfaceStatus } from './VideoSurface.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { keyOf } from '../lib/wall.ts';
  import ZoomControl from './ZoomControl.svelte';
  import { PictureZoom, zoomable } from '../lib/zoom.svelte.ts';
  import { clock } from '../lib/timeline.ts';
  import { eventPicture } from '../lib/event-pictures.ts';
  import type { DeviceEvent } from '../core/index.ts';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import History from '@lucide/svelte/icons/history';
  import Image from '@lucide/svelte/icons/image';
  import Video from '@lucide/svelte/icons/video';

  /** The recording starts this long before the detection. */
  const QUICK_LEAD_MS = 5000;

  interface Props {
    event: DeviceEvent | null;
    onclose: () => void;
  }
  let { event, onclose }: Props = $props();

  const zoom = new PictureZoom();
  let status = $state<SurfaceStatus>('connecting');
  let shown = $state(false);
  let report = $state<(() => string) | null>(null);
  let fallback = $state<'' | 'converted' | 'repaired' | 'sub' | 'compat' | 'none' | 'busy' | 'full'>('');
  let view = $state<'video' | 'picture'>('video');
  /** Bumped by Replay to open the recording again from the start. */
  let round = $state(0);
  let picture = $state<string | null>(null);

  const start = $derived(event ? new Date(Date.parse(event.start) - QUICK_LEAD_MS).toISOString() : '');
  const cam = $derived(event ? app.lookup(keyOf(event.deviceId, event.channel)).channel?.name ?? `CH${event.channel}` : '');
  const what = $derived(event?.kind === 'person' ? t('Person') : event?.kind === 'vehicle' ? t('Vehicle') : t('Something'));
  /** Too recent: the recorder may not have written it yet. */
  const fresh = $derived(event ? Date.now() - Date.parse(event.start) < 20_000 : false);

  $effect(() => {
    // A new event: start over on its video.
    void event?.id;
    zoom.reset();
    view = 'video';
    shown = false;
    status = 'connecting';
    picture = null;
  });
  $effect(() => {
    const core = app.core;
    if (!core || !event?.snapshot) return;
    void eventPicture(core, event.id).then((u) => (picture = u));
  });

  function replay() {
    shown = false;
    status = 'connecting';
    round++;
  }

  function openPlayback() {
    if (!event) return;
    app.openPlayback(keyOf(event.deviceId, event.channel), Date.parse(event.start) - QUICK_LEAD_MS);
    onclose();
  }
</script>

<Dialog open={!!event} size="lg" title={event ? `${what} · ${cam} · ${clock(Date.parse(event.start))}` : ''} {onclose}>
  {#if event}
    <div class="app-qv">
      <div class="app-qv__stage app-tile" class:app-zoom={zoom.on} use:zoomable={{ zoom, free: true }} data-theme="dark">
        {#if view === 'video'}
          {#key `${event.id}:${round}`}
            <VideoSurface deviceId={event.deviceId} channel={event.channel} stream="main" fit="contain" playbackStart={start} {zoom} bind:status bind:shown bind:report bind:fallback notice={false} />
          {/key}
          {#if !shown}
            <div class="app-qv__state">
              {#if fallback === 'none'}
                <span>{t('This computer cannot play H.265.')}</span>
                <span>{t('Set the video to H.264 in the camera settings.')}</span>
              {:else if status === 'sealed'}
                <span>{t('This device encrypts its video. Enter the stream encryption password.')}</span>
                <span>{t('Open Edit device to enter it.')}</span>
              {:else if status === 'offline'}
                <span>{fresh ? t('The recording of this moment is not ready yet. Try again in a few seconds.') : t('No recording of this moment.')}</span>
                <button class="vn-btn vn-btn--sm" onclick={replay}><RotateCcw size={14} />{t('Try again')}</button>
              {:else}
                <LoadRing label={t('Opening the recording from {time}…', { time: clock(Date.parse(start)) })} />
              {/if}
            </div>
          {/if}
        {:else if picture}
          <img src={picture} style:transform={zoom.css} draggable="false" alt={t('Picture of the detection')} />
        {/if}
        {#if view === 'video' && report}<div class="app-qv__report"><CopyReport {report} /></div>{/if}
        {#if view === 'video' ? shown : picture}<div class="app-qv__zoom"><ZoomControl {zoom} /></div>{/if}
      </div>
      <p class="app-qv__note">{t('From {lead} seconds before the detection. Found by the computer and may be wrong.', { lead: QUICK_LEAD_MS / 1000 })}</p>
    </div>
  {/if}
  {#snippet footer()}
    {#if view === 'video'}
      {#if event?.snapshot}<button class="vn-btn" onclick={() => (view = 'picture')}><Image size={15} />{t('Picture')}</button>{/if}
      <button class="vn-btn" onclick={replay}><RotateCcw size={15} />{t('Replay')}</button>
    {:else}
      <button class="vn-btn" onclick={() => (view = 'video')}><Video size={15} />{t('Video')}</button>
    {/if}
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--primary" onclick={openPlayback}><History size={15} />{t('Open in Playback')}</button>
  {/snippet}
</Dialog>

<style>
  .app-qv { display: flex; flex-direction: column; gap: var(--space-2); }
  .app-qv__stage { position: relative; aspect-ratio: 16 / 9; width: min(100%, calc((100vh - 280px) * 16 / 9)); margin: 0 auto; background: #000; border-radius: var(--radius-md); overflow: hidden; }
  .app-qv__stage img { width: 100%; height: 100%; object-fit: contain; }
  .app-qv__state { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: var(--space-2); color: #e5e7eb; font-size: 13px; text-align: center; padding: var(--space-4); }
  .app-qv__report { position: absolute; top: var(--space-2); right: var(--space-2); }
  .app-qv__note { margin: 0; font-size: 12px; color: var(--ink-muted); }
</style>
