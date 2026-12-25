<script lang="ts">
  // Which PoE switch the cameras of a site need.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { AF_DEVICE_WATTS, AT_DEVICE_WATTS, POE_RESERVE, POE_SWITCHES, poeNeed } from '../../../lib/installer-shared/calc/poe.ts';
  import Stepper from './Stepper.svelte';
  import { formatNumber } from './number.ts';

  let cameras = $state(8);
  let watts = $state(6);
  let modelId = $state('');
  const models = $derived(site.data.models.filter((m) => m.watts));
  const r = $derived(poeNeed({ cameras, watts }));
  const percent = $derived(Math.round(r.usage * 100));

  function fill(id: string) {
    modelId = id;
    const w = models.find((m) => m.id === id)?.watts;
    if (w) watts = Math.min(90, Math.max(1, Math.round(w * 10) / 10));
  }
</script>

<div class="vn-card">
  <h2 class="vn-card__title">{t('PoE calculator')}</h2>
  <div aria-live="polite">
    <p class="muted">{t('Total camera power')}</p>
    <p class="vn-text-display">{formatNumber(r.total, r.total % 1 ? 1 : 0)} W</p>
    <p>{t('Suggested: {count} × PoE switch with {ports} ports, about {watts} W', { count: r.count, ports: r.ports, watts: r.budget })}</p>
  </div>
  <div class="meter" role="progressbar" aria-label={t('PoE calculator')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={percent}>
    <div style:width="{Math.min(100, percent)}%"></div>
  </div>
  <p class="muted">{t('Uses {percent}% of the power budget, headroom included', { percent })}</p>
  {#if r.standard === 'at'}<p class="warn">{t('Over {watts} W per camera needs PoE+ (802.3at) ports.', { watts: formatNumber(AF_DEVICE_WATTS, 2) })}</p>{/if}
  {#if r.standard === 'bt'}<p class="warn">{t('Over {watts} W per camera needs PoE++ (802.3bt) ports.', { watts: formatNumber(AT_DEVICE_WATTS, 1) })}</p>{/if}
  <Stepper label={t('Number of cameras')} value={cameras} min={1} max={256} onchange={(v) => (cameras = v)} />
  <Stepper label={t('Watts per camera')} value={watts} min={1} max={90} decimals={1} onchange={(v) => { watts = v; modelId = ''; }} />
  {#if models.length}
    <label class="vn-field">
      <span class="vn-text-label">{t('Watts from a model note')}</span>
      <select class="vn-input" value={modelId} onchange={(e) => fill(e.currentTarget.value)}>
        <option value="">{t('Choose a model')}</option>
        {#each models as m (m.id)}<option value={m.id}>{m.name} · {formatNumber(m.watts!, m.watts! % 1 ? 1 : 0)} W</option>{/each}
      </select>
    </label>
  {/if}
  <div>
    <h3 class="vn-text-heading">{t('Assumptions')}</h3>
    <p class="muted">{t('{percent}% headroom is added to the total: night infrared, cable loss, an ageing supply.', { percent: Math.round(POE_RESERVE * 100) })}</p>
    <p class="muted">{t('Use the highest power on the camera’s data sheet.')}</p>
    <p class="muted">{t('Typical power budgets, not counting uplink ports:')}</p>
    <p class="vn-text-data budgets">{POE_SWITCHES.map((s) => `${s.ports} → ${s.watts} W`).join('\n')}</p>
    <p class="muted">{t('Budgets differ between models: check the switch before buying.')}</p>
  </div>
</div>

<style>
  h2, h3, p { margin: 0; }
  p + p { margin-top: var(--space-1); }
  h3 { margin-bottom: var(--space-2); }
  .muted { font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .warn { font-size: 13px; line-height: 18px; color: var(--warn); }
  .budgets { white-space: pre-line; color: var(--ink-muted); }
  .meter { height: 8px; flex: none; border-radius: var(--radius-full); background: var(--bg-300); overflow: hidden; }
  .meter div { height: 8px; background: var(--brand-fill); }
</style>
