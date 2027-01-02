<script lang="ts">
  import { eventLabel, kindLabel } from '../lib/event-labels.ts';
  import EventPicture from './EventPicture.svelte';
  // Events: alarms and detections from every device, newest first, for one
  // day at a time. New events arrive live; Play opens the channel in Playback.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { keepScroll } from '../lib/keep-scroll.ts';
  import { errorText } from '../lib/errors.ts';
  import { keyOf } from '../lib/wall.ts';
  import { addDays, dateOf } from '../lib/timeline.ts';
  import { dayRange, durationSec, formatDuration, matches, mergeEvent, EVENT_GROUPS, eventGroup, type EventFilter, type EventGroup } from '../lib/events.ts';
  import { EVENT_KINDS, type DeviceEvent, type EventKind } from '../core/index.ts';
  import Bell from '@lucide/svelte/icons/bell';
  import DayInput from './DayInput.svelte';
  import EventsOffNote from './EventsOffNote.svelte';
  import EventsTabs from './EventsTabs.svelte';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import UserCheck from '@lucide/svelte/icons/user-check';
  import Play from '@lucide/svelte/icons/play';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  /** Most events one day shows; the core allows 1000. */
  const LIMIT = 500;

  /** The filter as it was left, when Back returns here. */
  const kept = app.eventsView;
  let deviceId = $state(kept?.deviceId ?? '');
  let channel = $state(kept?.channel ?? 0);
  let kind = $state<EventKind | ''>(kept?.kind ?? '');
  let date = $state(kept?.date ?? dateOf(Date.now()));
  let events = $state<DeviceEvent[]>([]);
  let loading = $state(false);
  let loadError = $state('');

  const filter = $derived<EventFilter>({ deviceId, channel, kind, date });
  const device = $derived(app.device(deviceId));
  /** Somebody recognised ('': no filter). */
  let personId = $state(kept?.personId ?? '');
  const known = $derived([...new Map(events.flatMap((e) => e.people ?? []).map((p) => [p.id, p])).values()].sort((a, b) => a.name.localeCompare(b.name)));
  $effect(() => {
    if (personId && !known.some((p) => p.id === personId)) untrack(() => (personId = ''));
  });
  const shown = $derived(personId ? events.filter((e) => e.people?.some((p) => p.id === personId)) : events);
  const groupLabel: Record<EventGroup, () => string> = {
    known: () => t('Recognised by name'),
    person: () => t('Person'),
    vehicle: () => t('Vehicles and plates'),
    violation: () => t('Violations'),
    security: () => t('Line crossing and intrusion'),
    camera: () => t('Camera faults'),
    other: () => t('Motion and other'),
  };
  /** The colours present in the list, for its key. */
  const groups = $derived(EVENT_GROUPS.filter((g) => shown.some((e) => eventGroup(e) === g)));
  const isToday = $derived(date === dateOf(Date.now()));

  // A removed device leaves its filter.
  $effect(() => {
    if (deviceId && !device) untrack(() => ((deviceId = ''), (channel = 0)));
  });

  // Load whenever the filter changes; answers to older filters are dropped.
  let gen = 0;
  $effect(() => {
    const f = filter;
    const core = app.core;
    const my = ++gen;
    untrack(() => {
      events = [];
      loadError = '';
      if (!core) return;
      loading = true;
      const { from, to } = dayRange(f.date);
      core
        .listEvents({
          deviceId: f.deviceId || undefined,
          channel: f.deviceId && f.channel ? f.channel : undefined,
          kind: f.kind || undefined,
          from: new Date(from).toISOString(),
          to: new Date(to).toISOString(),
          limit: LIMIT,
        })
        .then((list) => {
          if (my !== gen) return;
          // Live events that came in while loading are kept.
          let merged = list;
          for (const e of events) merged = mergeEvent(merged, e, LIMIT);
          events = merged;
        })
        .catch((e) => {
          if (my === gen) loadError = errorText(e);
        })
        .finally(() => {
          if (my === gen) loading = false;
        });
    });
  });

  // Live updates: a new event, or the end of one already listed.
  $effect(() => {
    const core = app.core;
    if (!core) return;
    return core.onEvent((e) => {
      if (events.some((x) => x.id === e.id) || matches(e, filter)) events = mergeEvent(events, e, LIMIT);
    });
  });

  $effect(() => {
    app.eventsView = { deviceId, channel, kind, date, personId };
  });

  function pickDevice(id: string) {
    deviceId = id;
    channel = 0;
  }

  function cameraOf(e: DeviceEvent): { device: string; channel: string; playable: boolean } {
    const d = app.device(e.deviceId);
    const c = d?.channels.find((x) => x.index === e.channel);
    return {
      device: d?.name ?? t('Removed device'),
      channel: c?.name ?? (e.channel ? t('Channel {n}', { n: e.channel }) : t('Whole device')),
      playable: !!c,
    };
  }

  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit', second: '2-digit' }));

  function play(e: DeviceEvent) {
    // Start a few seconds before the event so its beginning is on screen.
    app.openPlayback(keyOf(e.deviceId, e.channel), Date.parse(e.start) - 5000);
  }
</script>

<div class="app-events">
  <EventsTabs />
  <div class="app-toolbar">
    <div class="app-toolbar__group">
      <select class="vn-input" aria-label={t('Device')} value={deviceId} onchange={(e) => pickDevice(e.currentTarget.value)}>
        <option value="">{t('All devices')}</option>
        {#each app.devices as d (d.id)}<option value={d.id}>{d.name}</option>{/each}
      </select>
      <select class="vn-input" aria-label={t('Channel')} bind:value={channel} disabled={!device}>
        <option value={0}>{t('All channels')}</option>
        {#each device?.channels ?? [] as c (c.index)}<option value={c.index}>{c.name}</option>{/each}
      </select>
      <select class="vn-input" aria-label={t('Event type')} bind:value={kind}>
        <option value="">{t('All types')}</option>
        {#each EVENT_KINDS as k (k)}<option value={k}>{kindLabel(k)}</option>{/each}
      </select>
      {#if known.length}
        <select class="vn-input" aria-label={t('Person recognised')} bind:value={personId}>
          <option value="">{t('Anybody')}</option>
          {#each known as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
        </select>
      {/if}
    </div>
    <span class="app-spacer"></span>
    <div class="vn-seg app-pb__day" role="group" aria-label={t('Day')}>
      <button onclick={() => (date = addDays(date, -1))} aria-label={t('Previous day')} title={t('Previous day')}><ChevronLeft /></button>
      <DayInput value={date} onchange={(d) => (date = d)} />
      <button onclick={() => (date = addDays(date, 1))} disabled={isToday} aria-label={t('Next day')} title={t('Next day')}><ChevronRight /></button>
    </div>
  </div>

  <div class="app-events__body" use:keepScroll>
    {#if device}<EventsOffNote deviceIds={[device.id]} text={t('Only events of VNVR’s AI are added.')} />{/if}
    {#if loadError}
      <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div><b>{t('Could not load events.')}</b> {loadError}</div></div>
    {:else if loading && !events.length}
      <div class="app-inspector__empty" role="status"><LoaderCircle class="app-spin" /><p>{t('Loading events…')}</p></div>
    {:else if !events.length}
      <div class="app-inspector__empty">
        <Bell class="vn-ico--lg" />
        <p>{isToday ? t('No events yet today. New ones appear here as they happen.') : t('No events on this day.')}</p>
      </div>
    {:else}
      <p class="app-events__count">
        {t('{count, plural, one {# event} other {# events}}', { count: shown.length })}{#if events.length >= LIMIT} · {t('Showing the latest {count}.', { count: LIMIT })}{/if}
      </p>
      <ul class="app-events__key" aria-label={t('Colours')}>
        {#each groups as g (g)}<li class="ev-tone ev-tone--{g}"><i></i>{groupLabel[g]()}</li>{/each}
      </ul>
      <ul class="app-events__list" aria-label={t('Events')}>
        {#each shown as e (e.id)}
          {@const cam = cameraOf(e)}
          {@const sec = durationSec(e)}
          {@const group = eventGroup(e)}
          <li class="app-events__row ev-tone ev-tone--{group}">
            {#if e.snapshot}<button class="app-events__pic" data-zoom-button title={t('Enlarge the picture')}><EventPicture event={e} /></button>{:else}<span class="app-events__pic"><EventPicture event={e} /></span>{/if}
            <span class="app-events__time vn-mono">{timeFmt.format(Date.parse(e.start))}</span>
            <span class="app-events__cam"><b>{cam.channel}</b><span>{cam.device}</span></span>
            {#if e.people?.length}
              <span class="app-events__who">
                {#each e.people as p (p.id)}
                  <button class="vn-badge ev-badge app-events__person" title={t('Open the history of {name}', { name: p.name })} onclick={() => app.openPeople(p.id)}><UserCheck />{p.name}</button>
                {/each}
              </span>
            {:else}
              <span class="vn-badge ev-badge">{eventLabel(e)}</span>
            {/if}
            <span class="app-events__dur" title={e.raw}>
              {#if sec === null}<span class="app-events__live"></span>{t('Ongoing')}{:else}{formatDuration(sec)}{/if}
            </span>
            <button class="vn-btn vn-btn--soft" onclick={() => play(e)} disabled={!cam.playable} title={t('Open this camera in Playback')}><Play />{t('Play')}</button>
          </li>
        {/each}
      </ul>
    {/if}
  </div>
</div>
