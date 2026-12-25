<script lang="ts">
  // Devices of the site book with what can be done to each: add to this
  // computer, edit, move, delete. With `selected`, rows can be ticked.
  import Dialog from '../../Dialog.svelte';
  import Confirm, { type Ask } from './Confirm.svelte';
  import DeviceDialog, { type DeviceTarget } from './DeviceDialog.svelte';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { app } from '../../../lib/app.svelte.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { site, type SiteDevice } from '../../../lib/site/store.svelte.ts';
  import { onComputer, whereText } from '../../../lib/site/records.ts';

  interface Props {
    devices: SiteDevice[];
    selected?: string[];
    target: DeviceTarget | null;
  }
  let { devices, selected = $bindable(), target = $bindable() }: Props = $props();

  let ask = $state<Ask | null>(null);
  let moving = $state<SiteDevice | null>(null);
  let to = $state('');

  const nameOf = (id?: string) => site.data.projects.find((p) => p.id === id)?.name ?? t('Not in a project');
  const customerOf = (id: string) => site.data.customers.find((c) => c.id === id)?.name ?? '';

  function addHere(d: SiteDevice) {
    ask = {
      title: t('Add to this computer?'),
      lines: [`${t('Device')}: ${d.name}`, `${t('Address')}: ${whereText(d)}`, `${t('User name')}: ${d.user}`],
      risk: t('VNVR signs in to it with the saved password and adds it to this computer’s own device list. The password is not shown.'),
      ok: t('Add to this computer'),
      run: async () => {
        await app.core!.site('device.addToComputer', { id: d.id });
        await app.reloadDevices();
        toast(t('{name} is now on this computer.', { name: d.name }));
      },
    };
  }

  function move(d: SiteDevice) {
    moving = d;
    to = d.projectId ?? '';
  }

  function confirmMove() {
    const d = moving!;
    const dest = to;
    moving = null;
    ask = {
      title: t('Move device?'),
      lines: [`${d.name} (${whereText(d)})`, `${nameOf(d.projectId)} → ${nameOf(dest)}`],
      risk: t('The old project no longer includes this device in its next handover or update.'),
      ok: t('Move'),
      run: async () => {
        await site.call('device.assign', { ids: [d.id], projectId: dest });
        toast(t('Saved to {name}.', { name: nameOf(dest) }));
      },
    };
  }

  function remove(d: SiteDevice) {
    ask = {
      title: t('Delete device?'),
      lines: [`${d.name} (${whereText(d)})`, `${t('Project')}: ${nameOf(d.projectId)}`],
      risk: t('It is deleted from the records with its saved password. If it is on this computer’s device list, it stays there.'),
      ok: t('Delete device'),
      danger: true,
      run: () => site.call('device.delete', { id: d.id }),
    };
  }

  const markNotMine = (d: SiteDevice) => void site.call('device.assign', { ids: [d.id], projectId: '', mine: false });

  const toggle = (id: string, on: boolean) => (selected = on ? [...(selected ?? []), id] : (selected ?? []).filter((x) => x !== id));
</script>

<ul class="list">
  {#each devices as d (d.id)}
    <li>
      {#if selected}
        <input type="checkbox" aria-label={d.name} checked={selected.includes(d.id)} onchange={(e) => toggle(d.id, e.currentTarget.checked)} />
      {/if}
      <div class="main">
        <b>{d.name}</b>
        <span>{d.model ? `${d.model} · ` : ''}{whereText(d)}</span>
        <div class="badges">
          {#if onComputer(d, app.devices)}<span class="vn-badge vn-badge--ok">{t('On this computer')}</span>{/if}
          {#if !d.hasPassword}<span class="vn-badge vn-badge--warn">{t('No password saved')}</span>{/if}
        </div>
      </div>
      <div class="actions">
        {#if !onComputer(d, app.devices)}<button class="vn-btn vn-btn--soft" onclick={() => addHere(d)}>{t('Add to this computer')}</button>{/if}
        {#if d.mine}<button class="vn-btn vn-btn--ghost" onclick={() => markNotMine(d)}>{t('Not mine')}</button>{/if}
        <button class="vn-btn vn-btn--ghost" onclick={() => (target = { id: d.id, projectId: d.projectId ?? '' })}>{t('Edit')}</button>
        <button class="vn-btn vn-btn--ghost" onclick={() => move(d)}>{t('Move')}</button>
        <button class="vn-btn vn-btn--ghost" onclick={() => remove(d)}>{t('Delete')}</button>
      </div>
    </li>
  {/each}
</ul>

<Dialog open={!!moving} title={t('Move to')} size="sm" onclose={() => (moving = null)}>
  <div class="vn-field">
    <label for="site-move">{t('Project')}</label>
    <select id="site-move" class="vn-input" bind:value={to}>
      <option value="">{t('Not in a project')}</option>
      {#each site.data.projects as p (p.id)}<option value={p.id}>{p.name} · {customerOf(p.customerId)}</option>{/each}
    </select>
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (moving = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={to === (moving?.projectId ?? '')} onclick={confirmMove}>{t('Move')}</button>
  {/snippet}
</Dialog>

<DeviceDialog bind:target bind:ask />
<Confirm bind:ask />

<style>
  .list { margin: 0; padding: 0; list-style: none; }
  li { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); padding: var(--space-3) 0; border-top: 1px solid var(--line-100); }
  li:first-child { border-top: 0; padding-top: 0; }
  .main { flex: 1 1 220px; min-width: 0; display: flex; flex-direction: column; overflow-wrap: anywhere; }
  .main b { font-weight: 500; }
  .main span { font-size: 13px; color: var(--ink-muted); }
  .badges { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .badges:not(:empty) { margin-top: var(--space-1); }
  .badges .vn-badge { font-size: 12px; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
</style>
