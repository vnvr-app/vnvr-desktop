<script lang="ts">
  // One customer: details, their projects, delete (only with no project left).
  import Confirm, { type Ask } from './Confirm.svelte';
  import type { ProjectForm } from './ProjectDialog.svelte';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { openProject, siteNav } from '../../../lib/site/nav.svelte.ts';
  import { cameraCount } from '../../../lib/site/records.ts';
  import { statusBadge } from '../../../lib/site/records-text.ts';
  import Plus from '@lucide/svelte/icons/plus';

  let { customerId, form = $bindable() }: { customerId: string; form: ProjectForm | null } = $props();
  const c = $derived(site.data.customers.find((x) => x.id === customerId));
  const projects = $derived(site.data.projects.filter((p) => p.customerId === customerId));
  let ask = $state<Ask | null>(null);

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast(t('Copied {text}', { text }));
    } catch {
      toast(t('Could not copy'));
    }
  }

  function remove() {
    const who = c!;
    ask = {
      title: t('Delete customer?'),
      lines: [who.name, who.phone ?? ''].filter(Boolean),
      risk: t('Their name, phone, address and note are deleted from this computer and cannot be brought back.'),
      ok: t('Delete customer'),
      danger: true,
      run: async () => {
        await site.call('customer.delete', { id: who.id });
        siteNav.customerId = null;
      },
    };
  }
</script>

{#if c}
  <div class="vn-col">
    <div class="head">
      <h2>{c.name}</h2>
      <button class="vn-btn vn-btn--ghost" onclick={() => (form = { kind: 'customer', id: c.id })}>{t('Edit customer')}</button>
      <button class="vn-btn vn-btn--primary" onclick={() => (form = { kind: 'new', customerId: c.id })}><Plus class="vn-ico" />{t('Add project')}</button>
    </div>
    {#if c.phone || c.address || c.note}
      <div class="vn-card">
        <dl>
          {#if c.phone}<div><dt>{t('Phone')}</dt><dd>{c.phone} <button class="vn-btn vn-btn--ghost" onclick={() => copy(c.phone!)}>{t('Copy')}</button></dd></div>{/if}
          {#if c.address}<div><dt>{t('Address')}</dt><dd>{c.address}</dd></div>{/if}
          {#if c.note}<div><dt>{t('Note')}</dt><dd>{c.note}</dd></div>{/if}
        </dl>
      </div>
    {/if}
    <div class="vn-card list">
      {#each projects as p (p.id)}
        {@const badge = statusBadge(p.status, p.scheduledAt)}
        <button class="item" onclick={() => openProject(p.id)}>
          <span class="main">
            <b>{p.name}</b>
            <span>{p.address || t('No address yet')} · {t('{count, plural, one {# camera} other {# cameras}}', { count: cameraCount(site.data.devices.filter((d) => d.projectId === p.id && !d.removedAt)) })}</span>
          </span>
          <span class="vn-badge {badge.tone}">{badge.text}</span>
        </button>
      {:else}
        <p class="empty">{t('No projects yet.')}</p>
      {/each}
    </div>
    {#if !projects.length}<button class="vn-btn vn-btn--danger delete" onclick={remove}>{t('Delete customer')}</button>{/if}
  </div>
{:else}
  <p class="empty">{t('This customer was removed.')}</p>
{/if}
<Confirm bind:ask />

<style>
  .head { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  h2 { flex: 1 1 200px; margin: 0; font-size: 20px; line-height: 28px; font-weight: 600; overflow-wrap: anywhere; }
  dl { margin: 0; display: flex; flex-direction: column; gap: var(--space-3); overflow-wrap: anywhere; }
  dt { font-size: 13px; color: var(--ink-muted); }
  dd { margin: 0; }
  .list { padding: var(--space-2); gap: 2px; }
  .item { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3); border: 0; border-radius: var(--radius-md); background: none; color: var(--ink); font: inherit; text-align: left; cursor: pointer; }
  .item:hover { background: var(--bg-200); }
  .main { flex: 1; min-width: 0; display: flex; flex-direction: column; overflow-wrap: anywhere; }
  .main span { font-size: 13px; color: var(--ink-muted); }
  .empty { margin: 0; padding: var(--space-3); color: var(--ink-muted); }
  .delete { align-self: flex-start; }
</style>
