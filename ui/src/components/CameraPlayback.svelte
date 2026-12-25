<script lang="ts">
  // The camera detail's Playback tab: the day,
  // the transport and the timeline of this camera; the maximized tile above
  // plays the recording. Leaving the tab returns the tile to live.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { inlinePlayback as pb, SPEEDS } from '../lib/inline-playback.svelte.ts';
  import { addDays, clampView, clock, dateOf, DAY_MS, hhmm, spans, ticks, zoomView } from '../lib/timeline.ts';
  import { kindLabel } from '../lib/event-labels.ts';
  import { KIND_TONE } from '../lib/events.ts';
  import type { ChannelKey } from '../lib/wall.ts';
  import EventPicture from './EventPicture.svelte';
  import DayInput from './DayInput.svelte';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import Pause from '@lucide/svelte/icons/pause';
  import Play from '@lucide/svelte/icons/play';
  import Rewind from '@lucide/svelte/icons/rewind';
  import FastForward from '@lucide/svelte/icons/fast-forward';
  import ZoomIn from '@lucide/svelte/icons/zoom-in';
  import ZoomOut from '@lucide/svelte/icons/zoom-out';
  import Maximize from '@lucide/svelte/icons/maximize-2';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import History from '@lucide/svelte/icons/history';

  let { channelKey }: { channelKey: ChannelKey } = $props();

  const device = $derived(app.lookup(channelKey).device);
  const canSpeed = $derived(!!device?.capabilities?.includes('speed'));
  const canReplay = $derived(!device?.capabilities || device.capabilities.includes('playback'));

  const view = $derived(pb.view);
  const start = $derived(pb.start);
  const position = $derived(pb.position);
  const zoomed = $derived(view.len < DAY_MS);
  const isToday = $derived(pb.date === dateOf(pb.now));
  const bars = $derived(spans(pb.recs, view.start, view.len));
  const marks = $derived(ticks(view));
  const evMarks = $derived(
    pb.events.map((e) => ({ e, at: Date.parse(e.start) })).filter((m) => m.at >= view.start && m.at < view.start + view.len),
  );
  let barW = $state(0);
  let hover = $state<number | null>(null);
  let drag = $state<{ x: number; start: number; moved: boolean } | null>(null);
  const near = (f: number) => evMarks.filter((m) => Math.abs((m.at - view.start) / view.len - f) * barW <= 6);
  const tipLeft = (f: number) => `${Math.min(0.97, Math.max(0.03, f)) * 100}%`;
  const recordedAt = (at: number) => pb.recs.some((r) => at >= Date.parse(r.start) && at < Date.parse(r.end));
  const fraction = (e: MouseEvent, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    return Math.min(1, Math.max(0, (e.clientX - r.left) / r.width));
  };
  function onDown(e: PointerEvent) {
    if (e.button !== 0) return;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    drag = { x: e.clientX, start: view.start, moved: false };
  }
  function onMove(e: PointerEvent) {
    hover = fraction(e, e.currentTarget as HTMLElement);
    if (!drag) return;
    const dx = e.clientX - drag.x;
    if (Math.abs(dx) > 4) drag.moved = true;
    if (drag.moved && zoomed) pb.view = clampView({ start: drag.start - (dx / barW) * view.len, len: view.len }, start);
  }
  function onUp(e: PointerEvent) {
    const d = drag;
    drag = null;
    if (!d || d.moved) return;
    const f = fraction(e, e.currentTarget as HTMLElement);
    const hit = near(f)[0];
    pb.play(hit ? hit.at - 3000 : view.start + f * view.len);
  }
  function onWheel(e: WheelEvent) {
    e.preventDefault();
    const el = e.currentTarget as HTMLElement;
    if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) {
      pb.view = clampView({ start: view.start + (e.deltaX / el.getBoundingClientRect().width) * view.len, len: view.len }, start);
      return;
    }
    pb.view = zoomView(view, Math.exp(e.deltaY * 0.0025), fraction(e, el), start);
  }
  function zoomBy(f: number) {
    const pivot = position !== null && position >= view.start && position <= view.start + view.len ? (position - view.start) / view.len : 0.5;
    pb.view = zoomView(view, f, pivot, start);
  }
  function onKey(e: KeyboardEvent) {
    if (e.key === '+' || e.key === '=') zoomBy(0.5);
    else if (e.key === '-') zoomBy(2);
    else if (e.key === 'ArrowRight') pb.skip(e.shiftKey ? 3600e3 : 60e3);
    else if (e.key === 'ArrowLeft') pb.skip(e.shiftKey ? -3600e3 : -60e3);
    else if (e.key === ' ') pb.togglePause();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
  // Follow the play position when it leaves a zoomed window.
  $effect(() => {
    if (position === null || !zoomed || drag) return;
    if (position < view.start || position > view.start + view.len * 0.95) pb.view = clampView({ start: position - view.len * 0.1, len: view.len }, start);
  });
</script>

<div class="cp">
  {#if !canReplay}
    <p class="cp-note"><History />{t('{name}: playback is not supported yet', { name: app.lookup(channelKey).channel?.name ?? '' })}</p>
  {:else}
    <div class="app-pb__controls cp-controls">
      <div class="app-pb__controls-side">
        <div class="vn-seg app-pb__tools app-pb__day" role="group" aria-label={t('Day')}>
          <button onclick={() => pb.setDate(addDays(pb.date, -1))} aria-label={t('Previous day')} title={t('Previous day')}><ChevronLeft /></button>
          <DayInput value={pb.date} onchange={(d) => pb.setDate(d)} />
          <button onclick={() => pb.setDate(addDays(pb.date, 1))} disabled={isToday} aria-label={t('Next day')} title={t('Next day')}><ChevronRight /></button>
        </div>
        {#if position !== null}<span class="app-pb__clock">{clock(position)}{#if pb.speed > 1}<em> ×{pb.speed}</em>{/if}</span>{/if}
      </div>
      <div class="app-pb__transport" role="group" aria-label={t('Playback')}>
        <button onclick={() => pb.skip(-30e3)} disabled={position === null} title={t('Back 30 seconds')} aria-label={t('Back 30 seconds')}><Rewind /></button>
        <button class="app-pb__play" onclick={() => pb.togglePause()} disabled={!pb.playStart && pb.pausedAt === null} title={pb.playStart ? t('Pause (Space)') : t('Play (Space)')} aria-label={pb.playStart ? t('Pause') : t('Play')}>
          {#if pb.playStart}<Pause />{:else}<Play />{/if}
        </button>
        <button onclick={() => pb.skip(30e3)} disabled={position === null} title={t('Forward 30 seconds')} aria-label={t('Forward 30 seconds')}><FastForward /></button>
        <span class="app-pb__sep"></span>
        {#each SPEEDS as n (n)}
          <button class="app-pb__speed" aria-pressed={pb.speed === n} disabled={n > 1 && !canSpeed} onclick={() => pb.setSpeed(n)} title={n > 1 && !canSpeed ? t('This recorder cannot play faster yet.') : t('Play at {speed}×', { speed: n })}><span>{n}</span><span class="app-pb__x" aria-hidden="true">×</span></button>
        {/each}
      </div>
      <div class="app-pb__controls-side app-pb__controls-side--end">
        <div class="vn-seg app-pb__tools" role="group" aria-label={t('Zoom')}>
          <button onclick={() => zoomBy(2)} disabled={!zoomed} title={t('Zoom out')} aria-label={t('Zoom out')}><ZoomOut /></button>
          <button onclick={() => zoomBy(0.5)} disabled={view.len <= 5 * 60e3} title={t('Zoom in')} aria-label={t('Zoom in')}><ZoomIn /></button>
          <button onclick={() => (pb.view = { start, len: DAY_MS })} disabled={!zoomed} title={t('Whole day')} aria-label={t('Whole day')}><Maximize /></button>
        </div>
        <button class="vn-btn vn-btn--sm" onclick={() => app.openPlayback(channelKey, position ?? undefined)} title={t('Open the Playback page to watch several cameras')}><ExternalLink />{t('Playback page')}</button>
      </div>
    </div>

    <div class="app-pb__timeline cp-timeline">
      <div class="app-pb__track">
        {#if position !== null && position >= view.start && position < view.start + view.len}
          <span class="app-pb__tip app-pb__tip--play" style:left={tipLeft((position - view.start) / view.len)}>{clock(position)}</span>
        {/if}
        {#if hover !== null && !drag?.moved}
          {@const at = view.start + hover * view.len}
          {@const hits = near(hover)}
          <span class="app-pb__tip app-pb__tip--hover" class:app-pb__tip--pic={hits.length > 0 && !!hits[0].e.snapshot} style:left={tipLeft(hover)}>
            {#if hits.length && hits[0].e.snapshot}<EventPicture event={hits[0].e} size="md" />{/if}
            {#if hits.length}<span>{clock(hits[0].at)}<em>{kindLabel(hits[0].e.kind)}{hits.length > 1 ? ` +${hits.length - 1}` : ''}</em></span>
            {:else}{clock(at)}{#if !recordedAt(at)}<em>{t('No recording')}</em>{/if}{/if}
          </span>
        {/if}
        <div
          bind:clientWidth={barW}
          class="app-pb__bar"
          class:app-pb__bar--zoomed={zoomed}
          role="slider"
          tabindex="0"
          aria-label={t('Timeline')}
          aria-valuemin={0}
          aria-valuemax={24 * 60}
          aria-valuenow={position !== null ? Math.round((position - start) / 60e3) : 0}
          aria-valuetext={position !== null ? clock(position) : ''}
          onpointerdown={onDown}
          onpointermove={onMove}
          onpointerup={onUp}
          onpointercancel={() => (drag = null)}
          onpointerleave={() => (hover = null)}
          onwheel={onWheel}
          onkeydown={onKey}
        >
          {#each bars as b, i (i)}
            <span class="app-pb__rec" class:app-pb__rec--event={b.event} style:left="{b.left * 100}%" style:width="max({b.width * 100}%, 2px)"></span>
          {/each}
          {#if isToday && pb.now < view.start + view.len}<span class="app-pb__future" style:left="{Math.max(0, (pb.now - view.start) / view.len) * 100}%"></span>{/if}
          {#if position !== null && position >= view.start && position < view.start + view.len}
            <span class="app-pb__cursor" style:left="{((position - view.start) / view.len) * 100}%"></span>
          {/if}
          {#each evMarks as m (m.e.id)}
            <span class="app-pb__ev app-pb__ev--{KIND_TONE[m.e.kind] || 'plain'}" style:left="{((m.at - view.start) / view.len) * 100}%"></span>
          {/each}
          {#if hover !== null}<span class="app-pb__hover" style:left="{hover * 100}%"></span>{/if}
        </div>
      </div>
      <div class="app-pb__hours" aria-hidden="true">
        {#each marks as m (m)}{@const f = (m - view.start) / view.len}<span style:left="{f * 100}%" class:app-pb__tick--first={f < 0.02} class:app-pb__tick--last={f > 0.98}>{m - start >= DAY_MS ? '24:00' : hhmm(m)}</span>{/each}
      </div>
    </div>

    {#if pb.searching}
      <p class="cp-note"><LoaderCircle class="app-spin" />{t('Searching recordings…')}</p>
    {:else if pb.error && !pb.recs.length}
      <p class="cp-note"><History />{pb.error}</p>
    {:else if !pb.recs.length}
      <p class="cp-note"><History />{t('No recordings on this day.')}</p>
    {/if}
  {/if}
</div>

<style>
  .cp { display: flex; flex-direction: column; gap: var(--space-3); }
  /* Wraps instead of overlapping when the panel is narrow. */
  .cp-controls { padding: 0; display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2) var(--space-3); }
  .cp-controls > * { flex: none; }
  .cp-timeline { padding: 0; }
  .cp-note { display: flex; align-items: center; gap: var(--space-2); margin: 0; font-size: 13px; color: var(--ink-muted); }
  .cp-note :global(svg) { width: 16px; height: 16px; }
</style>
