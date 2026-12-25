<script lang="ts">
  // PTZ pad (8 directions + home), zoom and presets 1–8 for one channel.
  // Press and hold moves (resent every 250 ms), release stops.
  import { onDestroy } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { PAD, PTZ_PRESETS, PtzHold, vectorFor, zoomVector, type PtzDirection, type PtzVector } from '../lib/ptz.ts';
  import { ErrorCode, RpcError, type Channel, type Device } from '../core/index.ts';
  import ArrowUp from '@lucide/svelte/icons/arrow-up';
  import ArrowDown from '@lucide/svelte/icons/arrow-down';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import ArrowRight from '@lucide/svelte/icons/arrow-right';
  import ArrowUpLeft from '@lucide/svelte/icons/arrow-up-left';
  import ArrowUpRight from '@lucide/svelte/icons/arrow-up-right';
  import ArrowDownLeft from '@lucide/svelte/icons/arrow-down-left';
  import ArrowDownRight from '@lucide/svelte/icons/arrow-down-right';
  import House from '@lucide/svelte/icons/house';
  import Minus from '@lucide/svelte/icons/minus';
  import Plus from '@lucide/svelte/icons/plus';

  interface Props {
    device: Device;
    channel: Channel;
    channelKey: string;
  }
  let { device, channel, channelKey }: Props = $props();

  let error = $state('');
  let activePreset = $state<number | null>(null);

  const icons = {
    'up-left': ArrowUpLeft,
    up: ArrowUp,
    'up-right': ArrowUpRight,
    left: ArrowLeft,
    right: ArrowRight,
    'down-left': ArrowDownLeft,
    down: ArrowDown,
    'down-right': ArrowDownRight,
  } as const;

  const labels: Record<PtzDirection, () => string> = {
    'up-left': () => t('Up and left'),
    up: () => t('Up'),
    'up-right': () => t('Up and right'),
    left: () => t('Left'),
    right: () => t('Right'),
    'down-left': () => t('Down and left'),
    down: () => t('Down'),
    'down-right': () => t('Down and right'),
  };

  function fail(e: unknown) {
    if (RpcError.from(e).code === ErrorCode.Unsupported) app.markPtzUnavailable(channelKey);
    else error = errorText(e);
  }

  const core = app.core!;
  const hold = new PtzHold(
    (v) => core.ptzMove({ deviceId: device.id, channel: channel.index, ...v }),
    () => core.ptzStop(device.id, channel.index),
    fail,
  );

  function press(e: PointerEvent, v: PtzVector) {
    if (e.button !== 0) return;
    try {
      // Keep receiving pointerup even if the pointer slides off the button.
      (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    } catch {
      // Synthetic pointers cannot be captured; release still arrives on the button.
    }
    error = '';
    hold.start(v);
  }

  function release() {
    hold.release();
  }

  // Keyboard on the pad itself: Space/Enter hold like a press.
  function keyPress(e: KeyboardEvent, v: PtzVector) {
    if ((e.key === ' ' || e.key === 'Enter') && !e.repeat) {
      e.preventDefault();
      error = '';
      hold.start(v);
    }
  }

  function keyRelease(e: KeyboardEvent) {
    if (e.key === ' ' || e.key === 'Enter') release();
  }

  async function goto(preset: number) {
    error = '';
    try {
      await core.ptzPreset(device.id, channel.index, preset);
      activePreset = preset;
    } catch (e) {
      fail(e);
    }
  }

  onDestroy(() => hold.release());
</script>

<!-- Pad, zoom and presets in one row when there is room; presets wrap below when narrow. -->
<div class="app-ptzwrap">
<div class="app-ptz">
  <div class="vn-ptz" role="group" aria-label={t('Pan and tilt')}>
    {#each PAD as dir (dir)}
      {#if dir === 'home'}
        <button aria-label={t('Home (preset 1)')} title={t('Home (preset 1)')} onclick={() => goto(1)}><House /></button>
      {:else}
        {@const Icon = icons[dir]}
        <button
          aria-label={labels[dir]()}
          title={labels[dir]()}
          onpointerdown={(e) => press(e, vectorFor(dir))}
          onpointerup={release}
          onpointercancel={release}
          onlostpointercapture={release}
          onkeydown={(e) => keyPress(e, vectorFor(dir))}
          onkeyup={keyRelease}
          onblur={release}
        ><Icon /></button>
      {/if}
    {/each}
  </div>
  <div class="vn-col" style:gap="var(--space-2)">
    <span class="vn-overline">{t('Zoom')}</span>
    <div class="app-actions">
      {#each [{ sign: -1 as const, label: t('Zoom out'), Icon: Minus }, { sign: 1 as const, label: t('Zoom in'), Icon: Plus }] as z (z.sign)}
        <button
          class="vn-btn vn-btn--icon"
          aria-label={z.label}
          title={z.label}
          onpointerdown={(e) => press(e, zoomVector(z.sign))}
          onpointerup={release}
          onpointercancel={release}
          onlostpointercapture={release}
          onkeydown={(e) => keyPress(e, zoomVector(z.sign))}
          onkeyup={keyRelease}
          onblur={release}
        ><z.Icon /></button>
      {/each}
    </div>
  </div>
</div>

<div class="vn-col app-ptzwrap__presets" style:gap="var(--space-2)">
  <span class="vn-overline">{t('Presets')}</span>
  <div class="app-presets" role="group" aria-label={t('Presets')}>
    {#each PTZ_PRESETS as p (p)}
      <button class="vn-btn" aria-pressed={activePreset === p} aria-label={t('Go to preset {number}', { number: p })} onclick={() => goto(p)}>{p}</button>
    {/each}
  </div>
</div>
</div>

{#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
