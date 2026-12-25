<script lang="ts">
  // What a project is: customer, address, warranty, status and appointment,
  // whether it is the open one, and whether the customer is behind.
  import Confirm, { type Ask } from './Confirm.svelte';
  import ProjectDialog, { type ProjectForm } from './ProjectDialog.svelte';
  import { t, currentLanguage } from '../../../lib/i18n.svelte.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { dayLabel } from '../../../lib/dates.ts';
  import { dateOf, dayStart } from '../../../lib/timeline.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { siteNav } from '../../../lib/site/nav.svelte.ts';
  import { STATUSES } from '../../../lib/site/records.ts';
  import { dueText, siteErrorText, statusName } from '../../../lib/site/records-text.ts';
  import { daysUntil } from '../../../lib/installer-shared/records/schedule.ts';
  import type { Project } from '../../../lib/installer-shared/records/types.ts';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';

  let { projectId }: { projectId: string } = $props();
  const p = $derived(site.data.projects.find((x) => x.id === projectId));
  const c = $derived(site.data.customers.find((x) => x.id === p?.customerId));
  const own = $derived(site.data.devices.filter((d) => d.projectId === projectId && !d.removedAt));
  const days = $derived(p?.scheduledAt ? daysUntil(p.scheduledAt) : 0);

  let form = $state<ProjectForm | null>(null);
  let ask = $state<Ask | null>(null);

  async function run(method: string, params: object) {
    try {
      await site.call(method, params);
    } catch (e) {
      toast(siteErrorText(e), { kind: 'danger' });
    }
  }
  const save = (patch: Partial<Project>) => run('project.save', { ...p, ...patch });

  function openCustomer() {
    siteNav.customerId = p!.customerId;
    siteNav.tab = 'customers';
    siteNav.projectId = null;
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast(t('Copied {text}', { text }));
    } catch {
      toast(t('Could not copy'));
    }
  }

  function remove() {
    const project = p!;
    ask = {
      title: t('Delete project?'),
      lines: [
        t('{project}, of {customer}', { project: project.name, customer: c?.name ?? '' }),
        t('{count, plural, one {# device goes back to “Not in a project”. Its login stays in the records.} other {# devices go back to “Not in a project”. Their logins stay in the records.}}', { count: own.length }),
      ],
      risk: t('The history and documents of the project are deleted and cannot be brought back.'),
      tick: t('I no longer need this project’s records'),
      ok: t('Delete project'),
      danger: true,
      run: async () => {
        await site.call('project.delete', { id: project.id });
        siteNav.projectId = null;
      },
    };
  }
</script>

{#snippet back()}
  <button class="vn-btn vn-btn--ghost back" aria-label={t('Back')} title={t('Back')} onclick={() => (siteNav.projectId = null)}><ChevronLeft /></button>
{/snippet}

{#if p}
  <div class="head">
    <div class="title">
      {@render back()}
      <h1>{p.name}</h1>
    </div>
    {#if site.data.activeProjectId === p.id}
      <span class="vn-badge vn-badge--brand">{t('Open project: cameras added now go here.')}</span>
    {:else}
      <button class="vn-btn" onclick={() => run('project.setActive', { id: p.id })}>{t('Open this project')}</button>
    {/if}
    <button class="vn-btn vn-btn--ghost" onclick={() => (form = { kind: 'project', id: p.id })}>{t('Edit project')}</button>
    <button class="vn-btn vn-btn--ghost" onclick={remove}>{t('Delete project')}</button>
  </div>

  <div class="vn-card">
    <dl>
      <div>
        <dt>{t('Customer')}</dt>
        <dd>
          <button class="app-link" onclick={openCustomer}>{c?.name ?? ''}</button>
          {#if c?.phone}<span>{c.phone}</span><button class="vn-btn vn-btn--ghost" onclick={() => copy(c.phone!)}>{t('Copy')}</button>{/if}
        </dd>
      </div>
      <div><dt>{t('Address')}</dt><dd>{p.address || t('No address yet')}</dd></div>
      <div><dt>{t('Warranty (months)')}</dt><dd>{p.warrantyMonths}</dd></div>
      <div><dt>{t('Project created')}</dt><dd>{dayLabel(p.createdAt, currentLanguage())}</dd></div>
    </dl>
    <div class="status">
      <div class="vn-seg" role="group" aria-label={t('Status')}>
        {#each STATUSES as s (s)}<button aria-pressed={p.status === s} onclick={() => p.status !== s && save({ status: s })}>{statusName(s)}</button>{/each}
      </div>
      {#if p.status === 'booked'}
        <label class="day">
          {t('Appointment')}
          <input class="vn-input" type="date" value={p.scheduledAt ? dateOf(p.scheduledAt) : ''} onchange={(e) => e.currentTarget.value && save({ scheduledAt: dayStart(e.currentTarget.value) })} />
        </label>
        {#if p.scheduledAt}
          <span class="vn-badge" class:vn-badge--danger={days < 0} class:vn-badge--warn={days === 0} class:vn-badge--brand={days > 0}>{dayLabel(p.scheduledAt, currentLanguage())} · {dueText(days)}</span>
          {#if days < 0}<span>{t('Call the customer and choose a new day.')}</span>{/if}
        {:else}
          <span>{t('No day chosen yet.')}</span>
        {/if}
      {/if}
    </div>
  </div>

  {#if p.dirty || p.pending}
    <div class="vn-banner vn-banner--warn" role="status">
      <TriangleAlert />
      <div>
        {#if p.dirty}<div>{t('The customer has not received the latest changes.')}</div>{/if}
        {#if p.pending}<div>{t('A package is waiting to be marked as delivered.')}</div>{/if}
        <button class="vn-btn" onclick={() => (siteNav.projectTab = 'handover')}>{t('Go to handover')}</button>
      </div>
    </div>
  {/if}
{:else}
  <div class="head">{@render back()}<p>{t('This project was removed.')}</p></div>
{/if}

<ProjectDialog bind:form />
<Confirm bind:ask />

<style>
  .head { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .title { flex: 1 1 240px; display: flex; align-items: center; gap: var(--space-2); min-width: 0; }
  .back { flex: none; padding-inline: var(--space-2); }
  .head p { margin: 0; }
  .head h1 { min-width: 0; margin: 0; font-size: 24px; line-height: 32px; font-weight: 700; overflow-wrap: anywhere; }
  .head .vn-badge { white-space: normal; height: auto; min-height: 22px; }
  dl { margin: 0; display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: var(--space-4); overflow-wrap: anywhere; }
  dt { font-size: 13px; color: var(--ink-muted); }
  dd { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .status { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .day { display: flex; align-items: center; gap: var(--space-2); }
  .day input { width: auto; }
</style>
