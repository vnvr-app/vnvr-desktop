<script lang="ts">
  // Home: a row of small cards with how things stand (security, AI, the
  // vehicle log, today's events), then one row of the latest events. Each card
  // opens the page with the details; nothing here needs scrolling past.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { keyOf } from '../lib/wall.ts';
  import { aiStateLabel, aiStateTone } from '../lib/ai-text.ts';
  import { eventLabel } from '../lib/event-labels.ts';
  import { mergeEvent } from '../lib/events.ts';
  import { bySeverity, countFindings, findingCopy, openFindings, severityBadge, severityLabel } from '../lib/security.ts';
  import type { AIFeature, AIStatus, Device, DeviceEvent, GateInfo } from '../core/index.ts';
  import EventPicture from './EventPicture.svelte';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import ShieldAlert from '@lucide/svelte/icons/shield-alert';
  import Car from '@lucide/svelte/icons/car';
  import Bell from '@lucide/svelte/icons/bell';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';

  const RECENT = 12;

  // ---- Security ----
  const local = $derived(app.devices.filter((d) => !d.remote));
  const reports = $derived(local.map((d) => app.security[d.id]));
  const counts = $derived(countFindings(reports));
  const checked = $derived(reports.filter(Boolean).length);
  const secTone = $derived(checked === 0 ? '' : counts.critical ? 'danger' : counts.warn ? 'warn' : counts.total ? 'brand' : 'ok');
  const checking = $derived(!!app.securityChecking['*']);
  const rows = $derived(
    local
      .map((d) => ({ d, list: openFindings(app.security[d.id]).sort(bySeverity), error: app.security[d.id]?.error }))
      .filter((r) => r.list.length || r.error),
  );
  const last = $derived(
    app.securityLastRun ?? reports.reduce<string | null>((m, r) => (r && (!m || r.checkedAt > m) ? r.checkedAt : m), null),
  );
  let secOpen = $state(false);
  let secError = $state('');

  async function checkAll() {
    secError = '';
    try {
      await app.checkSecurity();
    } catch (e) {
      secError = errorText(e);
    }
  }

  function openDevice(d: Device) {
    const ch = d.channels.find((c) => c.online) ?? d.channels[0];
    if (!ch) return;
    app.page = 'live';
    app.pick(keyOf(d.id, ch.index));
    app.setInspectorOpen(true);
  }

  // ---- AI ----
  let ai = $state<AIStatus | null>(null);
  $effect(() => {
    const core = app.core;
    if (!core) return;
    void core.aiStatus().then((s) => (ai = s), () => (ai = null));
    return core.onAIStatus((s) => (ai = s));
  });
  const aiOn = $derived(ai ? ai.channels.filter((c) => c.enabled).length : 0);
  const aiCameras = $derived(app.devices.reduce((n, d) => n + (d.remote ? 0 : d.channels.length), 0));
  const featureLabel: Record<AIFeature['id'], () => string> = {
    detect: () => t('Detection'),
    count: () => t('Vehicle counting'),
    rules: () => t('Rules'),
    plates: () => t('Plates'),
    gates: () => t('Vehicle log'),
    people: () => t('Known people'),
  };
  const running = $derived((ai?.features ?? []).filter((f) => f.running > 0).map((f) => featureLabel[f.id]?.() ?? f.id));

  // ---- Vehicle log ----
  let gates = $state<GateInfo[]>([]);
  /** The gates card goes with the vehicle log's switch. */
  const gatesShown = $derived(gates.length > 0 && !ai?.off?.includes('visits'));
  $effect(() => {
    const core = app.core;
    if (!core) return;
    const load = () => void core.gates().then((g) => (gates = g.gates), () => (gates = []));
    load();
    return core.onGates(load);
  });
  const inside = $derived(gates.reduce((n, g) => n + g.status.inside, 0));
  const capacity = $derived(gates.reduce((n, g) => n + (g.capacity ?? 0), 0));
  const inToday = $derived(gates.reduce((n, g) => n + g.status.inToday, 0));
  const outToday = $derived(gates.reduce((n, g) => n + g.status.outToday, 0));
  const unknown = $derived(gates.reduce((n, g) => n + g.status.unknownInside, 0));
  const overstay = $derived(gates.reduce((n, g) => n + g.status.overstay, 0));

  function openVehicles() {
    app.aiVehicleTab = 'history';
    app.openAI('vehicles');
  }

  // ---- Events ----
  const TODAY_MAX = 1000;
  let today = $state(0);
  let unreviewed = $state(0);
  let recent = $state<DeviceEvent[]>([]);
  const midnight = () => {
    const d = new Date();
    d.setHours(0, 0, 0, 0);
    return d;
  };
  $effect(() => {
    const core = app.core;
    if (!core) return;
    const now = Date.now();
    const to = new Date(now + 60e3).toISOString();
    void core.listEvents({ from: midnight().toISOString(), to, limit: TODAY_MAX }).then((l) => (today = l.length), () => {});
    void core.listEvents({ from: new Date(now - 7 * 86400e3).toISOString(), to, limit: RECENT }).then(
      (l) => {
        let merged = l;
        for (const e of recent) merged = mergeEvent(merged, e, RECENT);
        recent = merged;
      },
      () => {},
    );
    void core.aiViolations({ status: 'new', limit: 1 }).then((r) => (unreviewed = Math.max(0, r.unreviewed)), () => {});
    return core.onEvent((e) => {
      const isNew = !recent.some((x) => x.id === e.id);
      if (isNew && Date.parse(e.start) >= midnight().getTime()) today++;
      recent = mergeEvent(recent, e, RECENT);
    });
  });

  function cameraName(e: DeviceEvent): { name: string; playable: boolean } {
    const c = app.device(e.deviceId)?.channels.find((x) => x.index === e.channel);
    return { name: c?.name ?? t('Removed camera'), playable: !!c };
  }

  function play(e: DeviceEvent) {
    app.openPlayback(keyOf(e.deviceId, e.channel), Date.parse(e.start) - 5000);
  }

  const when = (iso: string) => new Intl.DateTimeFormat(currentLanguage(), { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso));
  const time = (iso: string) => {
    const d = new Date(iso);
    const sameDay = d.toDateString() === new Date().toDateString();
    return new Intl.DateTimeFormat(currentLanguage(), sameDay ? { timeStyle: 'short' } : { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }).format(d);
  };
</script>

{#if app.devices.length}
  <div class="ho-wrap"><div class="ho-grid" style:--n={(local.length ? 1 : 0) + 2 + (gatesShown ? 1 : 0)}>
    {#if local.length}
      <div class="ho-card">
        <div class="ho-card__head">
          <span class="ho-ico ho-ico--{secTone || 'muted'}">{#if counts.critical + counts.warn}<ShieldAlert />{:else}<ShieldCheck />{/if}</span>
          <b>{t('Security')}</b>
          <button class="vn-btn vn-btn--ghost vn-btn--icon ho-card__act" disabled={checking} onclick={checkAll} title={t('Check again')} aria-label={t('Check again')}>
            {#if checking}<LoaderCircle class="app-spin" />{:else}<RefreshCw />{/if}
          </button>
        </div>
        <div class="ho-value">
          {#if checked === 0}{checking ? t('Checking…') : t('Not checked yet.')}
          {:else if counts.total === 0}{t('No findings')}
          {:else}{t('{count, plural, one {# finding} other {# findings}}', { count: counts.total })}{/if}
        </div>
        <div class="ho-meta">
          {#if counts.critical}<span class="vn-badge vn-badge--danger">{t('{count} critical', { count: counts.critical })}</span>{/if}
          {#if counts.warn}<span class="vn-badge vn-badge--warn">{t('{count, plural, one {# warning} other {# warnings}}', { count: counts.warn })}</span>{/if}
          {#if last}<span>{t('Last checked {time}', { time: when(last) })}</span>{:else}<span>{t('Passwords, open ports and remote access of every device.')}</span>{/if}
        </div>
        {#if rows.length}
          <button class="ho-link" aria-expanded={secOpen} onclick={() => (secOpen = !secOpen)}>
            {secOpen ? t('Hide details') : t('See details')}<ChevronDown class={secOpen ? 'ho-flip' : ''} />
          </button>
        {/if}
      </div>
    {/if}

    <button class="ho-card ho-card--btn" onclick={() => app.openAI('overview')}>
      <div class="ho-card__head">
        <span class="ho-ico ho-ico--brand"><ShieldCheck /></span>
        <b>{t('Monitoring')}</b>
        {#if ai}
          <span class="ho-state">{#if aiStateTone[ai.state]}<span class="ho-dot ho-dot--{aiStateTone[ai.state]}"></span>{/if}{aiStateLabel(ai.state)}</span>
        {/if}
      </div>
      <div class="ho-value">{aiOn}<span class="ho-of"> / {aiCameras}</span> <span class="ho-unit">{t('cameras with AI')}</span></div>
      <div class="ho-meta">
        {#if running.length}<span>{running.join(' · ')}</span>{:else if aiOn === 0}<span>{t('Turn AI on for a camera to detect people and vehicles.')}</span>{/if}
      </div>
      <span class="ho-link">{t('Open Monitoring')}<ChevronRight /></span>
    </button>

    {#if gatesShown}
      <button class="ho-card ho-card--btn" onclick={openVehicles}>
        <div class="ho-card__head">
          <span class="ho-ico ho-ico--ok"><Car /></span>
          <b>{t('Vehicles inside')}</b>
        </div>
        <div class="ho-value">{inside}{#if capacity}<span class="ho-of"> / {capacity}</span>{/if}</div>
        <div class="ho-meta">
          <span>{t('{in} in, {out} out today', { in: inToday, out: outToday })}</span>
          {#if unknown}<span class="vn-badge vn-badge--warn">{t('{count} not on the list', { count: unknown })}</span>{/if}
          {#if overstay}<span class="vn-badge vn-badge--warn">{t('{count} too long', { count: overstay })}</span>{/if}
        </div>
        <span class="ho-link">{t('Vehicle history')}<ChevronRight /></span>
      </button>
    {/if}

    <button class="ho-card ho-card--btn" onclick={() => app.follow(() => (app.page = 'events'))}>
      <div class="ho-card__head">
        <span class="ho-ico ho-ico--muted"><Bell /></span>
        <b>{t('Events today')}</b>
      </div>
      <div class="ho-value">{today >= TODAY_MAX ? `${TODAY_MAX}+` : today}</div>
      <div class="ho-meta">
        {#if unreviewed}<span class="vn-badge vn-badge--warn">{t('{count, plural, one {# violation to review} other {# violations to review}}', { count: unreviewed })}</span>{:else}<span>{t('No violation to review')}</span>{/if}
      </div>
      <span class="ho-link">{t('Open Events')}<ChevronRight /></span>
    </button>
  </div></div>

  {#if secOpen && rows.length}
    <div class="vn-card ho-findings">
      <ul class="app-sec__devices">
        {#each rows as r (r.d.id)}
          {@const top = r.list[0]}
          <li>
            <button class="vn-row app-sec__device" onclick={() => openDevice(r.d)}>
              <span class="vn-row__main">
                <b>{r.d.name}</b>
                <span>
                  {#if top}{findingCopy(top).title}{#if r.list.length > 1}{' '}{t('and {count} more', { count: r.list.length - 1 })}{/if}{:else}{t('The last check could not reach the device.')}{/if}
                </span>
              </span>
              {#if top}<span class="vn-badge {severityBadge(top.severity)}">{severityLabel(top.severity)}</span>{/if}
              <ChevronRight />
            </button>
          </li>
        {/each}
      </ul>
    </div>
  {/if}
  {#if secError}<div class="vn-banner vn-banner--danger" role="alert"><div>{secError}</div></div>{/if}

  {#if recent.length}
    <section class="ho-events">
      <div class="ho-events__head">
        <h2>{t('Recent events')}</h2>
        <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={() => app.follow(() => (app.page = 'events'))}>{t('See all')}<ChevronRight /></button>
      </div>
      <ul class="ho-events__row">
        {#each recent as e (e.id)}
          {@const cam = cameraName(e)}
          <li>
            <button class="ho-shot" aria-disabled={!cam.playable} onclick={() => cam.playable && play(e)} title={t('Open this camera in Playback')}>
              <EventPicture event={e} size="md" />
              <span class="ho-shot__cap"><b>{eventLabel(e)}</b><span class="vn-mono">{time(e.start)}</span></span>
              <span class="ho-shot__cam">{cam.name}</span>
            </button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
{/if}

<style>
  .ho-wrap { container-type: inline-size; }
  /* All cards on one row; two by two when that gets too narrow. */
  .ho-grid { display: grid; grid-template-columns: repeat(var(--n), minmax(0, 1fr)); gap: var(--space-3); }
  @container (max-width: 1000px) { .ho-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @container (max-width: 520px) { .ho-grid { grid-template-columns: 1fr; } }
  .ho-card { display: flex; flex-direction: column; gap: 6px; padding: var(--space-4); border: 1px solid var(--line-100); border-radius: var(--radius-lg); background: var(--bg-100); color: inherit; font: inherit; text-align: left; min-width: 0; }
  .ho-card--btn { cursor: pointer; }
  .ho-card--btn:hover, .ho-card--btn:focus-visible { border-color: var(--brand); outline: none; }
  .ho-card__head { display: flex; align-items: center; gap: var(--space-2); font-size: 14px; min-height: 28px; }
  .ho-card__act { margin-left: auto; }
  .ho-ico { display: inline-grid; place-items: center; width: 26px; height: 26px; border-radius: 8px; flex: none; }
  .ho-ico :global(svg) { width: 15px; height: 15px; }
  .ho-ico--ok { background: color-mix(in srgb, var(--ok) 16%, transparent); color: var(--ok); }
  .ho-ico--warn { background: color-mix(in srgb, var(--warn) 18%, transparent); color: var(--warn); }
  .ho-ico--danger { background: color-mix(in srgb, var(--danger) 16%, transparent); color: var(--danger); }
  .ho-ico--brand { background: var(--brand-soft); color: var(--brand); }
  .ho-ico--muted { background: var(--bg-200); color: var(--ink-muted); }
  .ho-state { margin-left: auto; display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--ink-muted); }
  .ho-dot { width: 7px; height: 7px; border-radius: 50%; }
  .ho-dot--ok { background: var(--ok); }
  .ho-dot--warn { background: var(--warn-dot); }
  .ho-dot--danger { background: var(--danger); }
  .ho-dot--brand { background: var(--brand); }
  .ho-value { font-size: 20px; font-weight: 600; line-height: 26px; }
  .ho-of { color: var(--ink-muted); font-weight: 500; }
  .ho-unit { font-size: 13px; font-weight: 500; color: var(--ink-muted); }
  .ho-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: 12px; color: var(--ink-muted); flex: 1; align-content: flex-start; }
  .ho-link { align-self: flex-start; display: inline-flex; align-items: center; gap: 2px; padding: 0; border: 0; background: none; font: inherit; font-size: 12px; font-weight: 600; color: var(--brand); cursor: pointer; }
  .ho-link :global(svg) { width: 14px; height: 14px; transition: rotate .15s; }
  .ho-link :global(.ho-flip) { rotate: 180deg; }
  .ho-findings { padding: var(--space-3) var(--space-4); gap: 0; }
  .ho-events { display: flex; flex-direction: column; gap: var(--space-3); }
  .ho-events__head { display: flex; align-items: center; justify-content: space-between; }
  .ho-events__head h2 { margin: 0; font-size: 16px; font-weight: 600; }
  /* One row: as many pictures as fit, the rest hidden. */
  .ho-events__row { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); grid-template-rows: auto; grid-auto-rows: 0; column-gap: var(--space-3); row-gap: 0; overflow: hidden; }
  .ho-shot { width: 100%; display: flex; flex-direction: column; gap: 4px; padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: left; cursor: pointer; }
  .ho-shot :global(.app-evpic) { width: 100%; height: auto; aspect-ratio: 16 / 9; border-radius: var(--radius-md); border: 1px solid var(--line-100); box-sizing: border-box; }
  .ho-shot:hover :global(.app-evpic), .ho-shot:focus-visible :global(.app-evpic) { border-color: var(--brand); }
  .ho-shot:focus-visible { outline: none; }
  .ho-shot[aria-disabled='true'] { cursor: default; opacity: .7; }
  .ho-shot__cap { display: flex; justify-content: space-between; gap: 6px; font-size: 12px; }
  .ho-shot__cap span { color: var(--ink-muted); }
  .ho-shot__cam { font-size: 12px; color: var(--ink-muted); overflow-wrap: anywhere; }
</style>
