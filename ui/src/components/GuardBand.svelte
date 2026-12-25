<script lang="ts">
  // Under the camera, when chosen in its monitoring menu: its latest
  // detections.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { eventLabel } from '../lib/event-labels.ts';
  import { mergeEvent } from '../lib/events.ts';
  import type { DeviceEvent } from '../core/index.ts';
  import EventPicture from './EventPicture.svelte';

  let { deviceId, channel, onplay }: { deviceId: string; channel: number; onplay: (at: number) => void } = $props();

  const SHOWN = 10;
  let events = $state.raw<DeviceEvent[]>([]);

  $effect(() => {
    const core = app.core;
    const d = deviceId;
    const c = channel;
    events = [];
    if (!core) return;
    let gone = false;
    const to = new Date();
    core.listEvents({ deviceId: d, channel: c, from: new Date(to.getTime() - 864e5).toISOString(), to: to.toISOString(), limit: 100 }).then(
      (list) => { if (!gone) events = list.filter((e) => e.source === 'ai').slice(0, SHOWN); },
      () => {},
    );
    const offEvent = core.onEvent((e) => {
      if (e.deviceId === d && e.channel === c && e.source === 'ai') events = mergeEvent(events, e, SHOWN);
    });
    return () => {
      gone = true;
      offEvent();
    };
  });

  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit', second: '2-digit' }));
</script>

<section class="gb">
  <ul class="gb-events">
    {#each events as e (e.id)}
      <li class="vn-card">
        <EventPicture event={e} />
        <button class="gb-ev" title={t('Open this camera in Playback')} onclick={() => onplay(Date.parse(e.start) - 5000)}>
          <b>{eventLabel(e)}</b><span class="vn-mono">{timeFmt.format(Date.parse(e.start))}</span>
        </button>
      </li>
    {:else}
      <li class="gb-none">{t('No detections from this camera in the last 24 hours.')}</li>
    {/each}
  </ul>
</section>

<style>
  .gb { margin-bottom: var(--space-3); }
  .gb-events { list-style: none; margin: 0; padding: 0 0 var(--space-1); display: flex; gap: var(--space-2); overflow-x: auto; }
  .gb-events li.vn-card { flex: none; display: flex; flex-direction: row; align-items: center; gap: var(--space-2); padding: var(--space-2); }
  .gb-ev { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 0; border: 0; background: none; color: inherit; font: inherit; font-size: 12px; text-align: left; cursor: pointer; }
  .gb-ev span, .gb-none { color: var(--ink-muted); font-size: 12px; }
</style>
