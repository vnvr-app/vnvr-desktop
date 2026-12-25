<script lang="ts" module>
  /** What the dialog is for: a new customer or project, or editing one. */
  export type ProjectForm =
    | { kind: 'new'; customerId?: string }
    | { kind: 'customer'; id: string }
    | { kind: 'project'; id: string };
</script>

<script lang="ts">
  // New customer and project (full, or "one camera": only a name), and
  // editing a customer or a project.
  import { untrack } from 'svelte';
  import Dialog from '../../Dialog.svelte';
  import { siteErrorText } from '../../../lib/site/records-text.ts';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { openProject } from '../../../lib/site/nav.svelte.ts';
  import { afterSave } from '../../../lib/site/records.svelte.ts';
  import type { Customer, Project } from '../../../lib/installer-shared/records/types.ts';

  let { form = $bindable() }: { form: ProjectForm | null } = $props();

  let mode = $state<'full' | 'quick'>('full');
  let customerId = $state('');
  let name = $state('');
  let phone = $state('');
  let address = $state('');
  let note = $state('');
  let project = $state('');
  let projectAddress = $state('');
  let warranty = $state('12');
  let busy = $state(false);
  let error = $state('');

  $effect(() => {
    const f = form;
    untrack(() => {
      if (!f) return;
      const p = f.kind === 'project' ? site.data.projects.find((x) => x.id === f.id) : undefined;
      const c = f.kind === 'customer' ? site.data.customers.find((x) => x.id === f.id) : undefined;
      mode = 'full';
      customerId = p?.customerId ?? (f.kind === 'new' ? (f.customerId ?? '') : '');
      name = c?.name ?? '';
      phone = c?.phone ?? '';
      address = c?.address ?? '';
      note = c?.note ?? '';
      project = p?.name ?? '';
      projectAddress = p?.address ?? '';
      warranty = String(p?.warrantyMonths ?? 12);
      busy = false;
      error = '';
    });
  });

  const quick = $derived(form?.kind === 'new' && mode === 'quick');
  const existing = $derived(quick ? undefined : site.data.customers.find((c) => c.id === customerId));
  const needsName = $derived(form?.kind === 'customer' || (form?.kind === 'new' && !existing));
  const ok = $derived(!busy && (!needsName || !!name.trim()) && (form?.kind !== 'project' || !!project.trim()));
  const months = () => Math.min(120, Math.max(0, parseInt(warranty, 10) || 0));
  const title = $derived(form?.kind === 'customer' ? t('Edit customer') : form?.kind === 'project' ? t('Edit project') : t('Add customer or project'));

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    const f = form;
    if (!f || !ok) return;
    busy = true;
    error = '';
    // Taken before the new customer is chosen below, which leaves the quick form.
    const wasQuick = quick;
    try {
      if (f.kind === 'customer') {
        const old = site.data.customers.find((x) => x.id === f.id);
        await site.call('customer.save', { ...old, name, phone, address, note });
        toast(t('Saved.'));
      } else if (f.kind === 'project') {
        const old = site.data.projects.find((x) => x.id === f.id);
        await site.call('project.save', { ...old, name: project.trim(), address: projectAddress, warrantyMonths: months() });
        toast(t('Saved.'));
      } else {
        let owner = existing;
        if (!owner) {
          owner = await site.call<Customer>('customer.save', { name, phone });
          // Kept when the project fails to save: the next try uses it.
          customerId = owner.id;
          mode = 'full';
        }
        const saved = await site.call<Project>('project.save', {
          customerId: owner.id,
          name: (!wasQuick && project.trim()) || t('{name}’s home', { name: owner.name }),
          address: wasQuick ? undefined : projectAddress,
          warrantyMonths: months(),
        });
        await site.call('project.setActive', { id: saved.id });
        toast(t('{name} is now the open project.', { name: saved.name }));
        afterSave.addDevice = wasQuick;
        openProject(saved.id);
      }
      form = null;
    } catch (err) {
      error = siteErrorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open={!!form} {title} onclose={() => (form = null)}>
  <form id="site-project-form" class="vn-col" onsubmit={submit} novalidate>
    {#if form?.kind === 'new'}
      <div class="vn-seg mode" role="group" aria-label={t('Kind')}>
        <button type="button" aria-pressed={mode === 'full'} onclick={() => (mode = 'full')}>{t('Full details')}</button>
        <button type="button" aria-pressed={mode === 'quick'} onclick={() => (mode = 'quick')}>{t('One camera')}</button>
      </div>
      {#if quick}<p class="note">{t('Only the name is needed. A project is made for this customer, then you add the camera.')}</p>{/if}
      {#if !quick && site.data.customers.length}
        <div class="vn-field">
          <label for="site-customer">{t('Customer')}</label>
          <select id="site-customer" class="vn-input" bind:value={customerId}>
            <option value="">{t('New customer')}</option>
            {#each site.data.customers as c (c.id)}<option value={c.id}>{c.phone ? `${c.name} · ${c.phone}` : c.name}</option>{/each}
          </select>
        </div>
      {/if}
    {/if}
    {#if needsName}
      <div class="two">
        <div class="vn-field">
          <label for="site-name">{t('Customer name')}</label>
          <input id="site-name" class="vn-input" maxlength="100" bind:value={name} autocomplete="off" />
        </div>
        <div class="vn-field">
          <label for="site-phone">{t('Phone')}</label>
          <input placeholder={t('Optional')} id="site-phone" class="vn-input" type="tel" maxlength="100" bind:value={phone} autocomplete="off" />
        </div>
      </div>
    {/if}
    {#if form?.kind === 'customer'}
      <div class="vn-field">
        <label for="site-address">{t('Address')}</label>
        <input placeholder={t('Optional')} id="site-address" class="vn-input" maxlength="2000" bind:value={address} autocomplete="off" />
      </div>
      <div class="vn-field">
        <label for="site-note">{t('Note')}</label>
        <input placeholder={t('Optional')} id="site-note" class="vn-input" maxlength="2000" bind:value={note} autocomplete="off" />
      </div>
    {:else if form && !quick}
      <div class="two">
        <div class="vn-field">
          <label for="site-project">{t('Project name')}</label>
          <input id="site-project" class="vn-input" maxlength="100" placeholder={form.kind === 'project' ? t('Shop, Home') : t('Optional')} bind:value={project} autocomplete="off" />
        </div>
        <div class="vn-field">
          <label for="site-warranty">{t('Warranty (months)')}</label>
          <input id="site-warranty" class="vn-input" inputmode="numeric" bind:value={warranty} />
        </div>
      </div>
      <div class="vn-field">
        <label for="site-project-address">{t('Address')}</label>
        <input placeholder={t('Optional')} id="site-project-address" class="vn-input" maxlength="2000" bind:value={projectAddress} autocomplete="off" />
      </div>
    {/if}
    {#if error}<div class="vn-banner vn-banner--danger" role="alert">{error}</div>{/if}
  </form>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (form = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="site-project-form" disabled={!ok}>
      {form?.kind !== 'new' ? t('Save') : quick ? t('Create and add camera') : t('Create project')}
    </button>
  {/snippet}
</Dialog>

<style>
  .mode { align-self: flex-start; }
  .note { margin: 0; color: var(--ink-muted); }
  .two { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: var(--space-4); }
</style>
