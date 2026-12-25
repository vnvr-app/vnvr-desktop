<script lang="ts">
  // The devices of one project: add, take from the unassigned ones, and act
  // on each (records/DeviceList).
  import DeviceList from './records/DeviceList.svelte';
  import Confirm, { type Ask } from './records/Confirm.svelte';
  import type { DeviceTarget } from './records/DeviceDialog.svelte';
  import Dialog from '../Dialog.svelte';
  import { t } from '../../lib/i18n.svelte.ts';
  import { toast } from '../../lib/toast.svelte.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { afterSave } from '../../lib/site/records.svelte.ts';
  import { cameraCount, unassignedOf, whereText } from '../../lib/site/records.ts';
  import Plus from '@lucide/svelte/icons/plus';

  let { projectId }: { projectId: string } = $props();

  const project = $derived(site.data.projects.find((p) => p.id === projectId));
  const own = $derived(site.data.devices.filter((d) => d.projectId === projectId && !d.removedAt));
  const loose = $derived(unassignedOf(site.data.devices));

  let target = $state<DeviceTarget | null>(null);
  let taking = $state(false);
  let chosen = $state<string[]>([]);
  let ask = $state<Ask | null>(null);

  // "One camera": the new project opens with the add form.
  $effect(() => {
    if (!afterSave.addDevice) return;
    afterSave.addDevice = false;
    target = { projectId };
  });

  function assign() {
    const picked = loose.filter((d) => chosen.includes(d.id));
    taking = false;
    ask = {
      title: t('Assign to a project?'),
      lines: [...picked.map((d) => `${d.name} (${whereText(d)})`), `${t('Not in a project')} → ${project?.name ?? ''}`],
      risk: t('A handover of this project includes these devices and, if you choose so, their logins.'),
      ok: t('Assign'),
      run: async () => {
        await site.call('device.assign', { ids: picked.map((d) => d.id), projectId });
        toast(t('Saved to {name}.', { name: project?.name ?? '' }));
      },
    };
  }
</script>

<section class="vn-section">
  <div class="head">
    <h2>{t('{count, plural, one {# camera} other {# cameras}}', { count: cameraCount(own) })} · {t('{count, plural, one {# device} other {# devices}}', { count: own.length })}</h2>
    {#if loose.length}
      <button class="vn-btn" onclick={() => ((chosen = []), (taking = true))}>{t('Take from unassigned ({count})', { count: loose.length })}</button>
    {/if}
    <button class="vn-btn vn-btn--primary" onclick={() => (target = { projectId })}><Plus class="vn-ico" />{t('Add camera')}</button>
  </div>
  <div class="vn-card">
    {#if !own.length}<p class="empty">{t('No devices yet.')}</p>{/if}
    <DeviceList devices={own} bind:target />
  </div>
</section>

<Dialog open={taking} title={t('Not in a project')} onclose={() => (taking = false)}>
  <ul class="pick">
    {#each loose as d (d.id)}
      <li><label><input type="checkbox" value={d.id} bind:group={chosen} /><span><b>{d.name}</b><br />{whereText(d)}</span></label></li>
    {/each}
  </ul>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (taking = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={!chosen.length} onclick={assign}>{t('Assign')}</button>
  {/snippet}
</Dialog>
<Confirm bind:ask />

<style>
  .head { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  h2 { flex: 1; margin: 0; font-size: 20px; line-height: 28px; font-weight: 600; }
  .empty { margin: 0; color: var(--ink-muted); }
  .pick { margin: 0; padding: 0; list-style: none; }
  .pick label { display: flex; gap: var(--space-3); align-items: center; padding: var(--space-2) 0; overflow-wrap: anywhere; }
</style>
