<script lang="ts">
  // The fleet list and the roll call of a gate:
  // the company's vehicles by plate, with a name and group; pasted from a
  // spreadsheet in one go; and for a day, which of them came, are inside, or
  // did not show up.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { displayPlate } from '../lib/plates.ts';
  import type { FleetVehicle, GateInfo, RollCallRow } from '../core/index.ts';
  import UserCheck from '@lucide/svelte/icons/user-check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import FleetGrid from './FleetGrid.svelte';

  interface Props {
    gate: GateInfo;
  }
  let { gate }: Props = $props();

  let fleet = $state<FleetVehicle[]>([]);
  let error = $state('');
  let day = $state<'today' | 'yesterday'>('today');
  let roll = $state<RollCallRow[]>([]);
  let view = $state<'roll' | 'list'>('roll');

  async function load() {
    const core = app.core;
    if (!core) return;
    try {
      const d = new Date();
      d.setHours(0, 0, 0, 0);
      const from = day === 'today' ? d : new Date(d.getTime() - 24 * 3600e3);
      const to = day === 'today' ? new Date(Date.now() + 60e3) : d;
      const [f, r] = await Promise.all([core.fleet(''), core.rollCall(gate.id, from.toISOString(), to.toISOString())]);
      fleet = f.vehicles;
      roll = r.vehicles;
      error = '';
    } catch (e) {
      error = aiErrorText(e);
    }
  }

  $effect(() => {
    void day;
    void gate.id;
    untrack(() => void load());
  });
  $effect(() => app.core?.onGates(() => void load()));

  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit' }));
  const at = (s?: string) => (s ? timeFmt.format(new Date(s)) : '—');
  const present = $derived(roll.filter((r) => r.visits > 0 || r.inside));
  const absent = $derived(roll.filter((r) => r.visits === 0 && !r.inside));

</script>

<div class="gf">
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  <div class="gf-bar">
    <div class="vn-seg" role="group" aria-label={t('View')}>
      <button aria-pressed={view === 'roll'} onclick={() => (view = 'roll')}><UserCheck />{t('Roll call')}</button>
      <button aria-pressed={view === 'list'} onclick={() => (view = 'list')}>{t('List ({n})', { n: fleet.length })}</button>
    </div>
    {#if view === 'roll'}
      <div class="vn-seg" role="group" aria-label={t('Day')}>
        <button aria-pressed={day === 'today'} onclick={() => (day = 'today')}>{t('Today')}</button>
        <button aria-pressed={day === 'yesterday'} onclick={() => (day = 'yesterday')}>{t('Yesterday')}</button>
      </div>
    {/if}
  </div>

  {#if view === 'list'}
    <FleetGrid onchange={() => void load()} />
  {:else if !fleet.length}
    <div class="gf-empty vn-card">
      <b>{t('No vehicle on the list yet')}</b>
      <p>{t('Add your vehicles to see who came today and to be alerted when a vehicle not on the list comes in.')}</p>
      <div><button class="vn-btn vn-btn--soft" onclick={() => (view = 'list')}>{t('Open the vehicle list')}</button></div>
    </div>
  {:else if view === 'roll'}
    <p class="gf-sum"><b>{present.length}</b> {t('of {n} vehicles came', { n: roll.length })}{#if absent.length} · <b>{absent.length}</b> {t('did not come')}{/if}</p>
    <table class="gf-table">
      <thead><tr><th>{t('Plate')}</th><th>{t('Vehicle')}</th><th>{t('Group')}</th><th>{t('First in')}</th><th>{t('Last out')}</th><th>{t('Now')}</th></tr></thead>
      <tbody>
        {#each [...present, ...absent] as r (r.vehicle.id)}
          <tr class:gf-absent={r.visits === 0 && !r.inside}>
            <td class="vn-mono">{displayPlate(r.vehicle.plate)}</td>
            <td>{r.vehicle.name}</td>
            <td class="gf-muted">{r.vehicle.group}</td>
            <td>{at(r.firstIn)}</td>
            <td>{at(r.lastOut)}</td>
            <td>
              {#if r.inside}<span class="vn-badge vn-badge--brand">{t('Inside')}</span>
              {:else if r.visits}<span class="vn-badge vn-badge--ok">{t('Came and left')}</span>
              {:else}<span class="vn-badge">{t('Did not come')}</span>{/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</div>

<style>
  .gf { display: flex; flex-direction: column; gap: var(--space-3); }
  .gf-bar { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .gf-bar .vn-seg button { display: inline-flex; align-items: center; gap: 4px; }
  .gf-bar .vn-seg :global(svg) { width: 14px; height: 14px; }
  .gf-muted { color: var(--ink-muted); font-size: 12px; margin: 0; }
  .gf-sum { margin: 0; font-size: 14px; }
  .gf-empty { display: flex; flex-direction: column; gap: var(--space-2); }
  .gf-empty p { margin: 0; color: var(--ink-muted); }
  .gf-table { width: 100%; border-collapse: collapse; font-size: 13px; }
  .gf-table th { text-align: left; font-size: 12px; font-weight: 600; color: var(--ink-muted); padding: 6px 8px; border-bottom: 1px solid var(--line-100); }
  .gf-table td { padding: 6px 8px; border-bottom: 1px solid var(--line-100); }
  .gf-absent td { color: var(--ink-muted); }
</style>
