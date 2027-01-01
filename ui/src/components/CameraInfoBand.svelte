<script lang="ts">
  // Under a maximized camera, in the room the 16:9 picture leaves: what the
  // camera is and its latest events. It never takes space from the video.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { VENDOR_LABELS, deviceAddress } from '../lib/device-form.ts';
  import { mergeEvent } from '../lib/events.ts';
  import { eventLabel } from '../lib/event-labels.ts';
  import type { ChannelKey } from '../lib/wall.ts';
  import type { DeviceEvent, StreamInfo } from '../core/index.ts';
  import EventPicture from './EventPicture.svelte';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import History from '@lucide/svelte/icons/history';
  import PlayCircle from '@lucide/svelte/icons/circle-play';
  import Cctv from '@lucide/svelte/icons/cctv';
  import User from '@lucide/svelte/icons/user';

  /** side: laid out as a column beside the picture (a wide window) instead of a row below it. */
  /** part: both halves (default), only the camera's info, or only its events (the detail tabs). */
  /** onplay: replay an event in place (the detail tabs) instead of opening the Playback page. */
  let { channelKey, compact = false, side = false, part = 'both', onplay }: { channelKey: ChannelKey; compact?: boolean; side?: boolean; part?: 'both' | 'info' | 'events'; onplay?: (at: number) => void } = $props();

  const target = $derived(app.lookup(channelKey));
  const device = $derived(target.device);
  const channel = $derived(target.channel);
  /** Devices watching this camera through this Hub right now. */
  const viewers = $derived(device && channel ? app.remoteViewers(device.id, channel.index) : []);
  const status = $derived(app.liveStatus[channelKey]);
  const stream = $derived(app.streamOf(channelKey));

  const RECENT = $derived(part === 'events' ? 40 : 12);
  let events = $state<DeviceEvent[]>([]);
  let loading = $state(false);
  $effect(() => {
    const core = app.core;
    const d = device?.id;
    const ch = channel?.index;
    events = [];
    if (!core || !d || !ch) return;
    let gone = false;
    loading = true;
    const to = new Date();
    const from = new Date(to.getTime() - 7 * 864e5);
    core.listEvents({ deviceId: d, channel: ch, from: from.toISOString(), to: to.toISOString(), limit: RECENT }).then(
      (list) => { if (!gone) events = list.slice(0, RECENT); },
      () => {},
    ).finally(() => { if (!gone) loading = false; });
    const off = core.onEvent((e) => {
      if (!gone && e.deviceId === d && e.channel === ch) events = mergeEvent(events, e, RECENT);
    });
    return () => { gone = true; off(); };
  });

  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit' }));
  const dayFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }));
  const when = (iso: string) => {
    const at = new Date(iso);
    return at.toDateString() === new Date().toDateString() ? timeFmt.format(at) : dayFmt.format(at);
  };
  const streamText = (s: StreamInfo) =>
    [s.codec === 'h265' ? 'H.265' : s.codec === 'h264' ? 'H.264' : '', s.width && s.height ? `${s.width}×${s.height}` : ''].filter(Boolean).join(' · ') || '—';

  function play(e: DeviceEvent) {
    if (onplay) return onplay(Date.parse(e.start) - 5000);
    app.openPlayback(channelKey, Date.parse(e.start) - 5000);
  }
</script>

{#if device && channel}
  <div class="app-band" class:app-band--compact={compact} class:app-band--side={side} class:app-band--part={part !== 'both'} class:app-band--events={part === 'events'}>
    {#if part !== 'events'}
    <!-- part 'info' (the camera tab): the name is a section title, like the sections beside it. -->
    <div class="app-band__info" class:vn-section={part === 'info'}>
      <div class={part === 'info' ? 'vn-section__head app-band__sechead' : 'app-band__title'}>
        {#if part === 'info'}<Cctv class="vn-ico--lg" /><h2>{channel.name}</h2>{:else}<span class="app-band__name" title={channel.name}>{channel.name}</span>{/if}
        {#if !channel.online || status === 'offline'}
          <span class="vn-badge vn-badge--warn"><span class="vn-badge__dot"></span>{t('Signal lost')}</span>
        {:else if status === 'login' || status === 'locked'}
          <span class="vn-badge vn-badge--warn"><span class="vn-badge__dot"></span>{status === 'login' ? t('Wrong user name or password.') : t('The device has locked this account.')}</span>
        {:else if status === 'sealed'}
          <span class="vn-badge vn-badge--warn"><span class="vn-badge__dot"></span>{t('Video encrypted')}</span>
        {:else if status === 'playing'}
          <span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('Online')}</span>
        {:else}
          <span class="vn-badge vn-badge--brand"><LoaderCircle class="app-spin app-badge__spin" />{t('Connecting…')}</span>
        {/if}
        {#if part === 'both'}
        <span class="app-band__tools">
          <span class="vn-seg" role="group" aria-label={t('Stream')}>
            <button aria-pressed={stream === 'main'} onclick={() => app.setStream(channelKey, 'main')} title={t('Main stream, full resolution')}>{t('HD')}</button>
            <button aria-pressed={stream === 'sub'} onclick={() => app.setStream(channelKey, 'sub')} title={t('Sub stream, lower resolution')}>{t('SD')}</button>
          </span>
          <button class="vn-btn vn-btn--sm" onclick={() => app.openPlayback(channelKey)} title={t('Open this camera in Playback')}><PlayCircle size={14} />{t('Playback')}</button>
        </span>
        {/if}
      </div>
      {#if part === 'info'}<div class="vn-card app-band__card">{@render kv()}</div>{:else}{@render kv()}{/if}
    </div>
    {/if}

    {#snippet kv()}
      <dl class="app-band__kv">
        <div><dt>{t('Channel')}</dt><dd class="vn-mono">CH{String(channel.index).padStart(2, '0')}</dd></div>
        <div><dt>{t('Device')}</dt><dd title={device.name}>{device.name}</dd></div>
        <div><dt>{t('Model')}</dt><dd title={device.info.model ?? ''}>{t(VENDOR_LABELS[device.info.vendor])}{device.info.model ? ` · ${device.info.model}` : ''}</dd></div>
        {#if device.remote}
          <div><dt>{t('Hub')}</dt><dd>{device.remote.hubName}</dd></div>
        {:else}
          <div><dt>{t('Address')}</dt><dd class:vn-mono={!deviceAddress(device, t).cloud}>{deviceAddress(device, t).text}</dd></div>
        {/if}
        <div><dt>HD</dt><dd class="vn-mono" class:app-band__on={stream === 'main'}>{streamText(channel.main)}</dd></div>
        <div><dt>SD</dt><dd class="vn-mono" class:app-band__on={stream === 'sub'}>{streamText(channel.sub)}</dd></div>
        {#if viewers.length}
          <div><dt>{t('Watching')}</dt><dd class="app-viewers" title={viewers.map((v) => v.name).join(', ')}>{viewers.length}<User size={14} aria-hidden="true" /></dd></div>
        {/if}
      </dl>
    {/snippet}

    {#if !compact && part !== 'info'}
      <div class="app-band__events">
        {#if part === 'both'}<div class="app-band__head"><History size={15} />{t('Recent events')}</div>{/if}
        {#if loading && !events.length}
          <p class="app-band__empty"><LoaderCircle class="app-spin" size={14} />{t('Loading…')}</p>
        {:else if !events.length}
          <p class="app-band__empty">{t('No events from this camera in the last 7 days.')}</p>
        {:else}
          <ul class="app-band__list">
            {#each events as e (e.id)}
              <li>
                <button class="app-band__shot" onclick={() => play(e)} title={t('Open this camera in Playback')}>
                  <EventPicture event={e} size="sm" />
                  <span class="app-band__cap">
                    <span class="vn-badge {e.people?.length ? 'vn-badge--ok' : e.kind === 'person' ? 'vn-badge--danger' : e.kind === 'vehicle' ? 'vn-badge--ok' : 'vn-badge--brand'}">{eventLabel(e)}</span>
                    <span class="vn-mono">{when(e.start)}</span>
                  </span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}
  </div>
{/if}
