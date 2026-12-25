<script lang="ts">
  // Devices in no project: add, pick some and assign them, or mark them as
  // the installer's own.
  import Confirm, { type Ask } from './Confirm.svelte';
  import DeviceList from './DeviceList.svelte';
  import type { DeviceTarget } from './DeviceDialog.svelte';
  import { siteErrorText } from '../../../lib/site/records-text.ts';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { unassignedOf, whereText } from '../../../lib/site/records.ts';
  import Plus from '@lucide/svelte/icons/plus';

  const loose = $derived(unassignedOf(site.data.devices));
  const mine = $derived(site.data.devices.filter((d) => d.mine && !d.projectId && !d.removedAt));
  let picked = $state<string[]>([]);
  const chosen = $derived(loose.filter((d) => picked.includes(d.id)));
  let to = $state('');
  let target = $state<DeviceTarget | null>(null);
  let mineTarget = $state<DeviceTarget | null>(null);
  let ask = $state<Ask | null>(null);

  function assign() {
    const p = site.data.projects.find((x) => x.id === to);
    if (!p) return;
    const list = chosen;
    ask = {
      title: t('Assign to a project?'),
      lines: [...list.map((d) => `${d.name} (${whereText(d)})`), `${t('Not in a project')} → ${p.name}`],
      risk: t('A handover of this project includes these devices and, if you choose so, their logins.'),
      ok: t('Assign'),
      run: async () => {
        await site.call('device.assign', { ids: list.map((d) => d.id), projectId: p.id });
        picked = [];
        toast(t('Saved to {name}.', { name: p.name }));
      },
    };
  }

  async function markMine() {
    try {
      await site.call('device.assign', { ids: chosen.map((d) => d.id), projectId: '', mine: true });
      picked = [];
    } catch (e) {
      toast(siteErrorText(e), { kind: 'danger' });
    }
  }
</script>

<div class="vn-col">
  <div class="head">
    <h2>{t('Not in a project')}</h2>
    <button class="vn-btn vn-btn--primary" onclick={() => (target = { projectId: '' })}><Plus class="vn-ico" />{t('Add device')}</button>
  </div>
  <p class="note">{t('Devices added while no project was open are here. Mark your own cameras as “Mine” to stop the reminder.')}</p>
  <div class="vn-card">
    {#if !loose.length}<p class="note">{t('No device is waiting for a project.')}</p>{/if}
    <DeviceList devices={loose} bind:selected={picked} bind:target />
    {#if loose.length}
      <div class="assign">
        <select class="vn-input" aria-label={t('Project')} bind:value={to}>
          <option value="">{t('Choose a project')}</option>
          {#each site.data.projects as p (p.id)}
            <option value={p.id}>{p.name} · {site.data.customers.find((c) => c.id === p.customerId)?.name ?? ''}</option>
          {/each}
        </select>
        <button class="vn-btn vn-btn--primary" disabled={!chosen.length || !to} onclick={assign}>{t('Assign to project')}</button>
        <button class="vn-btn" disabled={!chosen.length} onclick={markMine}>{t('Mine')}</button>
      </div>
    {/if}
  </div>
  {#if mine.length}
    <h2>{t('Mine')}</h2>
    <div class="vn-card"><DeviceList devices={mine} bind:target={mineTarget} /></div>
  {/if}
</div>
<Confirm bind:ask />

<style>
  .head { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .head h2 { flex: 1; }
  h2 { margin: 0; font-size: 20px; line-height: 28px; font-weight: 600; }
  .note { margin: 0; color: var(--ink-muted); }
  .assign { display: flex; flex-wrap: wrap; gap: var(--space-3); align-items: center; }
  .assign select { flex: 1 1 220px; width: auto; }
</style>
