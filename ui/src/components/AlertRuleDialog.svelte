<script lang="ts">
  // One scope of the alert rule of a camera, or of the default of a whole
  // recorder (channel 0):
  //  - scope "camera": the camera's or recorder's own events (tampering,
  //    video loss, motion, line crossing…), from the camera's properties;
  //  - scope "ai": what VNVR's AI sees (people, vehicles, by zone), from the
  //    camera's AI settings.
  // A camera either follows its recorder's default for that scope or has its
  // own. Matching alerts go to every notification channel that is on.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { clockLabel } from '../lib/dates.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { kindLabel } from '../lib/event-labels.ts';
  import {
    ALERT_COOLDOWNS,
    cellsToSchedule,
    defaultPart,
    DEVICE_CHANNEL,
    normalizePart,
    ownPart,
    partFor,
    partProblems,
    scheduleHours,
    scheduleToCells,
    SCOPE_KINDS,
  } from '../lib/alert-rules.ts';
  import { cooldownLabel, partSummary, resultLabel, resultPassed, scopeLabel } from '../lib/alert-text.ts';
  import type { AlertCheck, AlertPart, AlertScope, EventKind, NotifyConfig, StoredAlertRule, Zone } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import WeekGrid from './WeekGrid.svelte';
  import EventsOffNote from './EventsOffNote.svelte';
  import NotifyMissing from './NotifyMissing.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import CircleMinus from '@lucide/svelte/icons/circle-minus';

  interface Props {
    open: boolean;
    deviceId: string;
    /** 0: the recorder's default for its cameras. */
    channel: number;
    scope: AlertScope;
    onclose: () => void;
    /** After a save, with the device's rules. */
    onsaved?: (rules: StoredAlertRule[]) => void;
  }
  let { open, deviceId, channel, scope, onclose, onsaved }: Props = $props();

  let rules = $state<StoredAlertRule[]>([]);
  let zones = $state<Zone[]>([]);
  let notify = $state<NotifyConfig | null>(null);
  let own = $state(true);
  let draft = $state<AlertPart>(defaultPart('camera'));
  let timed = $state(false);
  let cells = $state('');
  let recent = $state<AlertCheck[]>([]);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state('');
  let tried = $state(false);

  const device = $derived(app.devices.find((d) => d.id === deviceId));
  const isDevice = $derived(channel === DEVICE_CHANNEL);
  const isAI = $derived(scope === 'ai');
  const kinds = $derived(SCOPE_KINDS[scope]);
  const camName = $derived(device?.channels.find((c) => c.index === channel)?.name || t('Channel {n}', { n: channel }));
  const title = $derived(`${scopeLabel(scope)}: ${isDevice ? (device?.name ?? '') : camName}`);
  const devPart = $derived(ownPart(rules, deviceId, DEVICE_CHANNEL, scope) ?? null);
  const zoneName = (id: string) => {
    const i = zones.findIndex((z) => z.id === id);
    return i < 0 ? id : zones[i].name || t('Zone {n}', { n: i + 1 });
  };
  const part = $derived<AlertPart>({ ...draft, schedule: timed ? cellsToSchedule(cells) : '' });
  const problems = $derived(own ? partProblems(part) : []);

  $effect(() => {
    if (!open || !app.core) return;
    const core = app.core;
    let gone = false;
    loaded = false;
    error = '';
    tried = false;
    void (async () => {
      try {
        const [list, ai, nc] = await Promise.all([
          core.alertRules(),
          isDevice || !isAI ? Promise.resolve(null) : core.getAISettings(deviceId, channel).catch(() => null),
          core.getNotifyConfig().catch(() => null),
        ]);
        if (gone) return;
        rules = list;
        zones = ai?.config?.zones ?? [];
        notify = nc;
        const mine = ownPart(list, deviceId, channel, scope);
        own = isDevice || !!mine;
        const start = mine ?? partFor(list, deviceId, channel, scope).part ?? defaultPart(scope);
        draft = {
          ...defaultPart(scope),
          ...structuredClone($state.snapshot(start)),
          kinds: start.kinds.filter((k) => kinds.includes(k)),
          zones: (start.zones ?? []).filter((z) => zones.some((x) => x.id === z)),
        };
        if (isDevice || !isAI) draft.zones = [];
        timed = !!start.schedule;
        cells = scheduleToCells(start.schedule);
        loaded = true;
      } catch (e) {
        if (!gone) error = errorText(e);
      }
    })();
    // Recent checks of this camera (or recorder) in this scope, refreshed while open.
    const poll = async () => {
      try {
        const all = await core.alertsRecent();
        if (!gone) {
          recent = all
            .filter((c) => c.deviceId === deviceId && (isDevice || c.channel === channel) && (c.source === 'ai') === isAI)
            .slice(0, 8);
        }
      } catch {
        /* the list is a help, not required */
      }
    };
    void poll();
    const timer = setInterval(poll, 3000);
    return () => {
      gone = true;
      clearInterval(timer);
    };
  });

  function setKind(k: EventKind, on: boolean) {
    draft.kinds = on ? [...draft.kinds.filter((x) => x !== k), k] : draft.kinds.filter((x) => x !== k);
  }
  function setZone(id: string, on: boolean) {
    const cur = draft.zones ?? [];
    draft.zones = on ? [...cur.filter((x) => x !== id), id] : cur.filter((x) => x !== id);
  }

  async function save() {
    if (!app.core) return;
    tried = true;
    if (problems.length) return;
    busy = true;
    error = '';
    try {
      const saved = await app.core.setAlertRule(deviceId, channel, scope, own ? normalizePart(part, scope, channel) : null);
      onsaved?.(saved);
      onclose();
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  const when = (iso: string) => clockLabel(iso, currentLanguage(), true);
  const chName = (n: number) => device?.channels.find((c) => c.index === n)?.name || t('Channel {n}', { n });
</script>

<Dialog {open} {title} {onclose}>
  {#if !loaded && !error}
    <p>{t('Loading…')}</p>
  {:else if loaded}
    <div class="app-rule">
      {#if !isDevice}
        <div class="vn-seg app-rule__mode" role="group" aria-label={t('Alert rule of this camera')}>
          <button type="button" aria-pressed={!own} onclick={() => (own = false)}>{t('Same as the recorder')}</button>
          <button type="button" aria-pressed={own} onclick={() => (own = true)}>{t('Own setting for this camera')}</button>
        </div>
      {:else}
        <p class="app-rule__note">{t('The default for every camera of this recorder. A camera with its own setting does not use it.')}</p>
      {/if}
      <p class="app-rule__note">
        {isAI
          ? t('What VNVR’s AI sees on this computer: people and vehicles, in the zones you draw.')
          : t('Events the camera or recorder sends itself: covered or moved, video lost, motion, line crossing, its own person and vehicle detection.')}
      </p>

      {#if !isAI}<EventsOffNote deviceIds={[deviceId]} text={t('These alerts are not sent.')} />{/if}

      {#if !own}
        <p class="app-rule__note">
          {devPart
            ? t('This camera follows the recorder: {summary}.', { summary: partSummary(devPart) })
            : t('The recorder has no alert rule, so this camera sends no alerts.')}
        </p>
      {:else}
        <label class="app-rule__check app-rule__main">
          <input type="checkbox" bind:checked={draft.enabled} />
          <span><b>{isDevice ? t('Send alerts for this recorder’s cameras') : t('Send alerts for this camera')}</b></span>
        </label>

        <fieldset class="app-rule__set" disabled={!draft.enabled}>
          <legend>{t('Events')}</legend>
          <div class="app-rule__checks">
            {#each kinds as k (k)}
              <label class="app-rule__check">
                <input type="checkbox" checked={draft.kinds.includes(k)} onchange={(e) => setKind(k, e.currentTarget.checked)} />
                <span>{kindLabel(k)}</span>
              </label>
            {/each}
          </div>
        </fieldset>

        {#if isAI && !isDevice}
          <fieldset class="app-rule__set" disabled={!draft.enabled}>
            <legend>{t('Zones')}</legend>
            {#if zones.length}
              <div class="app-rule__checks">
                {#each zones as z (z.id)}
                  <label class="app-rule__check">
                    <input type="checkbox" checked={draft.zones?.includes(z.id)} onchange={(e) => setZone(z.id, e.currentTarget.checked)} />
                    <span>{zoneName(z.id)}</span>
                  </label>
                {/each}
              </div>
              <p class="app-rule__note">{part.zones?.length ? t('Only detections inside a chosen zone.') : t('None chosen: anywhere in the picture.')}</p>
            {:else}
              <p class="app-rule__note">{t('No zones on this camera. Draw them in the camera’s AI settings to alert only for part of the picture.')}</p>
            {/if}
          </fieldset>
        {/if}

        <fieldset class="app-rule__set" disabled={!draft.enabled}>
          <legend id="rule-when">{t('When')}</legend>
          <div class="vn-seg" role="group" aria-labelledby="rule-when">
            <button type="button" aria-pressed={!timed} onclick={() => (timed = false)}>{t('Any time')}</button>
            <button type="button" aria-pressed={timed} onclick={() => (timed = true)}>{t('Chosen hours')}</button>
          </div>
          {#if timed}
            <WeekGrid value={cells} label={t('Alert hours')} onLabel={t('Alert')} offLabel={t('No alert')} onchange={(v) => (cells = v)} />
            <p class="app-rule__note">{t('{hours} h a week. Times follow this computer’s clock.', { hours: scheduleHours(cellsToSchedule(cells)) })}</p>
          {/if}
        </fieldset>

        <div class="app-rule__row">
          <label for="rule-cooldown"><b>{t('Wait between alerts')}</b><span>{t('After an alert, this camera stays quiet this long.')}</span></label>
          <select id="rule-cooldown" class="vn-input" bind:value={draft.cooldownSec} disabled={!draft.enabled}>
            {#each ALERT_COOLDOWNS as s (s)}<option value={s}>{cooldownLabel(s)}</option>{/each}
          </select>
        </div>
        {#if isAI && draft.kinds.includes('violation')}
          <div class="app-rule__row">
            <label for="rule-budget"><b>{t('Violations: at most per hour')}</b><span>{t('For each rule type. Violations do not wait between alerts; above this, the rest of the hour goes out as one summary.')}</span></label>
            <select id="rule-budget" class="vn-input" value={draft.maxPerHour || 10} onchange={(e) => (draft.maxPerHour = Number(e.currentTarget.value))} disabled={!draft.enabled}>
              {#each [3, 5, 10, 20, 50] as n (n)}<option value={n}>{n}</option>{/each}
            </select>
          </div>
        {/if}
      {/if}

      <NotifyMissing config={notify} onopen={onclose} />

      <section class="app-rule__recent" aria-live="polite">
        <h3>{t('Recent checks')}</h3>
        {#if recent.length}
          <ul>
            {#each recent as c (c.at + c.eventId + c.result)}
              <li class:ok={resultPassed(c.result)}>
                {#if resultPassed(c.result)}<CircleCheck />{:else}<CircleMinus />{/if}
                <span class="app-rule__time">{when(c.at)}</span>
                <span>{kindLabel(c.kind)}{isDevice ? ` · ${chName(c.channel)}` : ''}</span>
                <span class="app-rule__res">{resultLabel(c.result)}</span>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="app-rule__note">{t('No event checked yet since VNVR started.')}</p>
        {/if}
      </section>
    </div>
  {/if}
  {#if tried && problems.length}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{#each problems as p (p)}<div>{p}</div>{/each}</div></div>
  {/if}
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}

  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={onclose}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy || !loaded} onclick={save}>{t('Save')}</button>
  {/snippet}
</Dialog>

<style>
  .app-rule { display: flex; flex-direction: column; gap: var(--space-4); }
  .app-rule__mode { align-self: flex-start; }
  .app-rule__note { font-size: 13px; color: var(--ink-muted); margin: 0; }
  .app-rule__check { display: inline-flex; align-items: center; gap: var(--space-2); font-size: 14px; cursor: pointer; }
  .app-rule__main b { font-weight: 500; }
  .app-rule__checks { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-5); }
  .app-rule__set { border: 0; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .app-rule__set:disabled { opacity: .55; }
  .app-rule__set legend { font-size: 14px; font-weight: 500; padding: 0; margin-bottom: var(--space-2); }
  .app-rule__set .vn-seg { align-self: flex-start; }
  .app-rule__row { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); }
  .app-rule__row label { display: flex; flex-direction: column; gap: 2px; font-size: 14px; }
  .app-rule__row label b { font-weight: 500; }
  .app-rule__row label span { font-size: 13px; color: var(--ink-muted); }
  .app-rule__row select { width: auto; }
  .app-rule__recent h3 { font-size: 14px; font-weight: 500; margin: 0 0 var(--space-2); }
  .app-rule__recent ul { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; }
  .app-rule__recent li { display: grid; grid-template-columns: 16px auto 1fr auto; align-items: center; gap: var(--space-2); font-size: 13px; color: var(--ink-muted); }
  .app-rule__recent li :global(svg) { width: 16px; height: 16px; }
  .app-rule__recent li.ok { color: var(--ok); }
  .app-rule__time { font-family: var(--font-mono); }
  .app-rule__res { text-align: right; }
</style>
