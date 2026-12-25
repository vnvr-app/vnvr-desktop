<script lang="ts">
  // What happens when a vehicle goes in or out (ai.visits.alerts): which
  // passes are told about, how, and when. Saving says what changes first.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { cellsToSchedule, scheduleHours, scheduleToCells } from '../lib/alert-rules.ts';
  import type { VisitAlerts } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import WeekGrid from './WeekGrid.svelte';
  import NotifyMissing from './NotifyMissing.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    onclose: () => void;
    onsaved: (a: VisitAlerts) => void;
  }
  let { onclose, onsaved }: Props = $props();

  let draft = $state<VisitAlerts | null>(null);
  let timed = $state(false);
  let cells = $state('');
  let asking = $state(false);
  let busy = $state(false);
  let error = $state('');

  app.core?.visitAlerts().then(
    (a) => {
      draft = a;
      timed = !!a.schedule;
      cells = scheduleToCells(a.schedule);
    },
    (e) => (error = aiErrorText(e)),
  );

  const EVENTS = [
    { id: 'in' as const, label: () => t('A vehicle comes in') },
    { id: 'out' as const, label: () => t('A vehicle goes out') },
    { id: 'unknown' as const, label: () => t('A vehicle not on the list passes') },
    { id: 'overstay' as const, label: () => t('A vehicle stays longer than the gate allows') },
  ];
  const next = $derived(draft ? { ...draft, schedule: timed ? cellsToSchedule(cells) : '' } : null);
  const chosen = $derived(EVENTS.filter((e) => next?.[e.id]));
  const active = $derived(!!next && chosen.length > 0 && (next.notice || next.message));

  async function save() {
    if (!app.core || !next) return;
    busy = true;
    error = '';
    try {
      onsaved(await app.core.setVisitAlerts(next));
      onclose();
    } catch (e) {
      error = aiErrorText(e);
      asking = false;
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open title={t('When a vehicle passes a gate')} {onclose}>
  <div class="va">
    {#if draft}
      <fieldset>
        <legend>{t('Tell me when')}</legend>
        {#each EVENTS as e (e.id)}<label><input type="checkbox" bind:checked={draft[e.id]} />{e.label()}</label>{/each}
      </fieldset>
      <fieldset>
        <legend>{t('What to do')}</legend>
        <label><input type="checkbox" bind:checked={draft.notice} />{t('Show in the notification centre')}</label>
        <label><input type="checkbox" bind:checked={draft.message} />{t('Send to Telegram, Zalo and webhook (those turned on)')}</label>
        <label><input type="checkbox" bind:checked={draft.picture} disabled={!draft.message} />{t('With the picture of the vehicle')}</label>
      </fieldset>
      {#if draft.message}<NotifyMissing />{/if}
      <label><input type="checkbox" bind:checked={timed} />{t('Only at certain hours')}</label>
      {#if timed}<WeekGrid value={cells} label={t('Hours with alerts')} onLabel={t('Alert')} offLabel={t('No alert')} onchange={(v) => (cells = v)} />{/if}
      <p>{t('At most 60 an hour; more are not sent. Gates and vehicles inside too long are set in the vehicle log.')}</p>
    {:else if !error}
      <p>{t('Loading…')}</p>
    {/if}
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={onclose}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={!draft} onclick={() => (asking = true)}>{t('Save')}</button>
  {/snippet}
</Dialog>

<Dialog open={asking} size="sm" title={t('Save these alerts?')} onclose={() => (asking = false)}>
  {#if active}
    <p>{t('You are told when:')}</p>
    <ul>{#each chosen as e (e.id)}<li>{e.label()}</li>{/each}</ul>
    {#if next?.message}<p>{t('Plates and vehicle names leave this computer in the messages.')}</p>{/if}
    {#if timed}<p>{t('Only during {n} hours a week.', { n: scheduleHours(next?.schedule) })}</p>{/if}
  {:else}
    <p>{t('No alert is sent for vehicles going in or out. They are still written to the log.')}</p>
  {/if}
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (asking = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void save()}>{t('Save')}</button>
  {/snippet}
</Dialog>

<style>
  .va { display: flex; flex-direction: column; gap: var(--space-4); font-size: 13px; }
  .va fieldset { border: 0; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
  .va legend { font-weight: 600; margin-bottom: 6px; padding: 0; }
  .va label { display: flex; align-items: flex-start; gap: var(--space-2); }
  .va p { margin: 0; color: var(--ink-muted); }
</style>
