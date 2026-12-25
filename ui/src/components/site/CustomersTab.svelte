<script lang="ts">
  // Customers on the left, the chosen one (or the unassigned devices) on the right.
  import CustomerPane from './records/CustomerPane.svelte';
  import UnassignedPane from './records/UnassignedPane.svelte';
  import ProjectDialog, { type ProjectForm } from './records/ProjectDialog.svelte';
  import { t } from '../../lib/i18n.svelte.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { openProject, siteNav } from '../../lib/site/nav.svelte.ts';
  import { STATUSES, cameraCount, customerRows, unassignedOf } from '../../lib/site/records.ts';
  import { statusBadge, statusName } from '../../lib/site/records-text.ts';
  import type { ProjectStatus } from '../../lib/installer-shared/records/types.ts';
  import Plus from '@lucide/svelte/icons/plus';

  /** siteNav.customerId while the unassigned devices are shown. */
  const UNASSIGNED = ':unassigned';

  let query = $state('');
  let status = $state<ProjectStatus | 'all'>('all');
  let form = $state<ProjectForm | null>(null);

  const rows = $derived(customerRows(site.data, query, status));
  const loose = $derived(unassignedOf(site.data.devices));
  const active = $derived(site.data.projects.find((p) => p.id === site.data.activeProjectId));
</script>

<section class="vn-section">
  <div class="bar">
    <button class="vn-btn vn-btn--primary" onclick={() => (form = { kind: 'new' })}><Plus class="vn-ico" />{t('Add customer or project')}</button>
    <input class="vn-input search" type="search" aria-label={t('Search')} placeholder={t('Name, phone or address')} bind:value={query} />
    <div class="vn-seg" role="group" aria-label={t('Status')}>
      <button aria-pressed={status === 'all'} onclick={() => (status = 'all')}>{t('All')}</button>
      {#each STATUSES as s (s)}<button aria-pressed={status === s} onclick={() => (status = s)}>{statusName(s)}</button>{/each}
    </div>
  </div>

  {#if active}
    <p class="active">{t('Open project: cameras added now go here.')} <button class="app-link" onclick={() => openProject(active.id)}>{active.name}</button></p>
  {/if}

  <div class="cols">
    <div class="vn-card list">
      <button class="item" aria-current={siteNav.customerId === UNASSIGNED} onclick={() => (siteNav.customerId = UNASSIGNED)}>
        <b>{t('Not in a project')}</b>
        <span>{t('{count, plural, one {# device} other {# devices}}', { count: loose.length })}</span>
      </button>
      {#each rows as { customer: c, projects, devices } (c.id)}
        <button class="item" aria-current={siteNav.customerId === c.id} onclick={() => (siteNav.customerId = c.id)}>
          <b>{c.name}</b>
          <span>
            {projects.length === 1 ? projects[0].name : t('{count, plural, one {# project} other {# projects}}', { count: projects.length })}
            · {t('{count, plural, one {# camera} other {# cameras}}', { count: cameraCount(devices) })}
          </span>
          {#if projects.length === 1}
            {@const badge = statusBadge(projects[0].status, projects[0].scheduledAt)}
            <span class="vn-badge {badge.tone}">{badge.text}</span>
          {/if}
        </button>
      {/each}
      {#if !rows.length}<p class="empty">{site.data.customers.length ? t('No customer matches.') : t('No customers yet.')}</p>{/if}
    </div>

    <div class="detail">
      {#if siteNav.customerId === UNASSIGNED}
        <UnassignedPane />
      {:else if siteNav.customerId}
        <CustomerPane customerId={siteNav.customerId} bind:form />
      {:else}
        <p class="empty">{t('Choose a customer to see their projects.')}</p>
      {/if}
    </div>
  </div>
</section>

<ProjectDialog bind:form />

<style>
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .search { flex: 1 1 220px; width: auto; }
  .active { margin: 0; color: var(--ink-muted); }
  .cols { display: grid; grid-template-columns: minmax(240px, 340px) minmax(0, 1fr); gap: var(--space-4); align-items: start; }
  @media (max-width: 760px) { .cols { grid-template-columns: minmax(0, 1fr); } }
  .list { padding: var(--space-2); gap: 2px; }
  .item { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: var(--space-3); border: 0; border-radius: var(--radius-md); background: none; color: var(--ink); font: inherit; text-align: left; cursor: pointer; overflow-wrap: anywhere; }
  .item:hover { background: var(--bg-200); }
  .item[aria-current='true'] { background: var(--brand-soft); }
  .item b { font-weight: 600; }
  .item span:not(.vn-badge) { font-size: 13px; color: var(--ink-muted); }
  .empty { margin: 0; padding: var(--space-3); color: var(--ink-muted); }
  .detail { min-width: 0; }
</style>
