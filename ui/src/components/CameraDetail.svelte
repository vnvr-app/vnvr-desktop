<script lang="ts" module>
  export type DetailTab = 'camera' | 'playback' | 'events' | 'ai' | 'settings';
  // The tab stays while switching cameras and pages, until VNVR closes,
  // except Playback: a replay lasts only while its tab is open, so leaving
  // the view or the Live page comes back to live, not to a reloaded replay.
  let remembered = $state<{ tab: DetailTab }>({ tab: 'camera' });
</script>

<script lang="ts">
  // Under a maximized camera: a row of tabs with
  // icons, as on the phone, whose content changes in place while the video
  // stays. Replaces the right-hand Inspector and the side band in that view.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import type { ChannelKey } from '../lib/wall.ts';
  import CameraInfoBand from './CameraInfoBand.svelte';
  import GuardBand from './GuardBand.svelte';
  import { guard } from '../lib/guard.svelte.ts';
  import Inspector from './Inspector.svelte';
  import CameraAIStats from './CameraAIStats.svelte';
  import CameraPlayback from './CameraPlayback.svelte';
  import { inlinePlayback } from '../lib/inline-playback.svelte.ts';
  import { untrack, onDestroy } from 'svelte';
  import History from '@lucide/svelte/icons/history';
  import Info from '@lucide/svelte/icons/info';
  import Bell from '@lucide/svelte/icons/bell';
  import ScanEye from '@lucide/svelte/icons/scan-eye';
  import Settings from '@lucide/svelte/icons/settings';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import Mic from '@lucide/svelte/icons/mic';
  import MicOff from '@lucide/svelte/icons/mic-off';
  import Camera from '@lucide/svelte/icons/camera';
  import { tiles } from '../lib/tile-actions.svelte.ts';
  import type { Component } from 'svelte';

  let { channelKey }: { channelKey: ChannelKey } = $props();

  const device = $derived(app.lookup(channelKey).device);
  const channel = $derived(app.lookup(channelKey).channel);

  const TABS: { id: DetailTab; icon: Component<any>; label: () => string }[] = [
    { id: 'camera', icon: Info, label: () => t('Camera') },
    { id: 'playback', icon: History, label: () => t('Playback') },
    { id: 'events', icon: Bell, label: () => t('Events') },
    { id: 'ai', icon: ScanEye, label: () => t('AI') },
    { id: 'settings', icon: Settings, label: () => t('Settings') },
  ];
  const tab = $derived(remembered.tab);
  const act = $derived(tiles.current);

  // The Playback tab replays this camera in the tile above; any other tab,
  // or leaving the maximized view, returns it to live.
  $effect(() => {
    const k = channelKey;
    if (tab === 'playback') untrack(() => inlinePlayback.open(k));
    else untrack(() => inlinePlayback.close());
  });
  onDestroy(() => {
    inlinePlayback.close();
    if (remembered.tab === 'playback') remembered.tab = 'camera';
  });
  /** An event or detection: replay it here, from a few seconds before. */
  function replayAt(at: number) {
    inlinePlayback.open(channelKey, at);
    remembered.tab = 'playback';
  }

  function onTabKey(e: KeyboardEvent) {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    e.stopPropagation();
    const i = TABS.findIndex((x) => x.id === tab);
    const next = TABS[(i + (e.key === 'ArrowRight' ? 1 : TABS.length - 1)) % TABS.length];
    remembered.tab = next.id;
    (e.currentTarget as HTMLElement).querySelector<HTMLElement>(`[data-tab="${next.id}"]`)?.focus();
  }
</script>

{#if device && channel}
  <div class="cd">
    <div class="cd-bar">
      <div class="vn-tabs cd-tabs" role="tablist" aria-label={t('Camera details')} tabindex="-1" onkeydown={onTabKey}>
        {#each TABS as x (x.id)}
          <button role="tab" data-tab={x.id} aria-selected={tab === x.id} tabindex={tab === x.id ? 0 : -1} onclick={() => (remembered.tab = x.id)}><x.icon />{x.label()}</button>
        {/each}
      </div>
      {#if act && act.online}
        <div class="cd-actions" role="group" aria-label={t('Actions')}>
          <button class="vn-btn vn-btn--sm" class:cd-on={act.listening} disabled={!act.hasSound && !act.listening} aria-pressed={act.listening} title={act.listening ? t('Turn sound off') : act.hasSound ? t('Listen to the camera') : t('This stream has no sound. Try HD, or turn audio on for the camera.')} aria-label={act.listening ? t('Turn sound off') : act.hasSound ? t('Listen to the camera') : t('This stream has no sound. Try HD, or turn audio on for the camera.')} onclick={act.toggleListen}>
            {#if act.listening}<Volume2 />{:else}<VolumeX />{/if}
          </button>
          {#if act.canTalk}
            <button class="vn-btn vn-btn--sm" class:cd-talk={act.talking !== 'off'} aria-pressed={act.talking !== 'off'} title={act.talking === 'off' ? t('Talk to the camera') : t('Stop talking')} aria-label={act.talking === 'off' ? t('Talk to the camera') : t('Stop talking')} onclick={act.toggleTalk}>
              <i class="cd-ico">{#if act.talking === 'off'}<MicOff />{:else}<Mic />{/if}</i>
            </button>
          {/if}
          <button class="vn-btn vn-btn--sm" title={t('Snapshot')} aria-label={t('Snapshot')} onclick={act.snapshot}><Camera /></button>
          <button class="vn-btn vn-btn--sm cd-record" class:cd-rec={act.recording} disabled={!act.canRecord} aria-pressed={act.recording} title={act.recording ? t('Stop recording') : t('Record')} aria-label={act.recording ? t('Stop recording') : t('Record')} onclick={act.toggleClip}>
            {#if act.recording}<i class="cd-stop" aria-hidden="true"></i><b class="cd-time">{act.recorded}</b>{:else}<i class="cd-dot" aria-hidden="true"></i>{/if}
          </button>
        </div>
      {/if}
    </div>
    <div class="cd-body" role="tabpanel">
      {#if guard.on && guard.events && tab !== 'playback' && !device.remote}
        <GuardBand deviceId={device.id} channel={channel.index} onplay={replayAt} />
      {/if}
      {#if tab === 'playback'}
        <CameraPlayback {channelKey} />
      {:else if tab === 'camera'}
        <div class="cd-cols">
          <div class="cd-info"><CameraInfoBand {channelKey} part="info" /></div>
          <div class="cd-col"><Inspector {channelKey} embedded only={['actions']} /></div>
          {#if app.lookup(channelKey).channel?.hasPtz}<div class="cd-row"><Inspector {channelKey} embedded only={['ptz']} /></div>{/if}
        </div>
      {:else if tab === 'events'}
        <CameraInfoBand {channelKey} part="events" onplay={replayAt} />
      {:else if tab === 'ai'}
        <div class="cd-full cd-stack"><CameraAIStats {channelKey} onplay={replayAt} /><Inspector {channelKey} embedded only={['ai']} /></div>
      {:else}
        <div class="cd-full"><Inspector {channelKey} embedded only={['record', 'alerts', 'security']} /></div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .cd { box-sizing: border-box; display: flex; flex-direction: column; height: 100%; min-height: 0; border: 1px solid var(--line-100); border-radius: var(--radius-lg); background: var(--bg-100); }
  .cd-bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-4); padding: 0 var(--space-4); border-bottom: 1px solid var(--line-100); }
  .cd-tabs { flex: 1; min-width: 0; flex-wrap: wrap; border-bottom: 0; margin: 0; }
  .cd-tabs button { display: inline-flex; align-items: center; gap: 8px; }
  .cd-tabs button :global(svg) { width: 16px; height: 16px; }
  /* One group: the buttons share their borders, only the ends are rounded. */
  .cd-actions { display: flex; margin: 6px 0 6px auto; }
  .cd-actions button { position: relative; border-radius: 0; border: 1px solid var(--line-100); margin-left: -1px; }
  .cd-actions button:first-child { margin-left: 0; border-radius: var(--radius-md) 0 0 var(--radius-md); }
  .cd-actions button:last-child { border-radius: 0 var(--radius-md) var(--radius-md) 0; }
  .cd-actions button:hover, .cd-actions .cd-on, .cd-actions .cd-rec, .cd-actions button:focus-visible { z-index: 1; }
  .cd-actions button { display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-width: 36px; }
  .cd-actions button :global(svg) { width: 16px; height: 16px; }
  .cd-actions .cd-on { border-color: var(--video-ring); color: var(--video-ring); }
  /* Record is a red dot; while recording, a red square that breathes, with the time. */
  .cd-dot, .cd-stop { flex: none; width: 12px; height: 12px; margin: 0 2px; background: var(--live, #e5484d); }
  .cd-dot { border-radius: 50%; box-shadow: 0 0 0 2px color-mix(in srgb, var(--live, #e5484d) 28%, transparent); transition: transform .12s; }
  .cd-actions .cd-record:hover:not(:disabled) .cd-dot { transform: scale(1.2); }
  .cd-actions .cd-record:disabled .cd-dot { background: currentColor; box-shadow: none; }
  .cd-stop { border-radius: 2px; animation: cd-breathe 1.2s ease-in-out infinite; }
  .cd-time { font: 600 12px/1 var(--font-mono); font-variant-numeric: tabular-nums; }
  .cd-actions .cd-rec, .cd-actions .cd-talk { border-color: var(--live, #e5484d); color: var(--live, #e5484d); background: color-mix(in srgb, var(--live, #e5484d) 12%, transparent); }
  /* Talking: a ring spreads from the microphone. */
  .cd-ico { display: inline-grid; place-items: center; border-radius: 50%; }
  .cd-talk .cd-ico { animation: cd-ring 1.4s ease-out infinite; }
  .cd-actions button:active:not(:disabled) :global(svg) { transform: scale(.88); }
  @keyframes cd-breathe { 50% { opacity: .35; transform: scale(.82); } }
  @keyframes cd-ring { from { box-shadow: 0 0 0 0 color-mix(in srgb, var(--live, #e5484d) 60%, transparent); } to { box-shadow: 0 0 0 9px transparent; } }
  @media (prefers-reduced-motion: reduce) { .cd-stop, .cd-talk .cd-ico { animation: none; } }
  .cd-body { flex: 1; min-height: 0; overflow-y: auto; padding: var(--space-4); }
  .cd-cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: var(--space-4); align-items: start; }
  .cd-cols > :global(.app-inspector) { grid-column: 1 / -1; }
  .cd-full { width: 100%; }
  .cd-row { grid-column: 1 / -1; min-width: 0; }
  .cd-stack { display: flex; flex-direction: column; gap: var(--space-5); }
  .cd-stack :global(.vn-section) { margin: 0; }
  .cd-info { min-width: 0; }
  @media (max-width: 1100px) { .cd-cols { grid-template-columns: minmax(0, 1fr); } }
  /* Embedded inspector: its sections flow in columns instead of one long stack. */
  .cd-body :global(.app-inspector--embedded) { height: auto; border: 0; background: none; }
  .cd-body :global(.app-inspector--embedded .app-inspector__body) { padding: 0; overflow: visible; display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-4); align-items: start; }
  .cd-body :global(.app-inspector--embedded .vn-section) { margin: 0; }
  .cd-col :global(.app-inspector--embedded .app-inspector__body) { grid-template-columns: minmax(0, 1fr); }
</style>
