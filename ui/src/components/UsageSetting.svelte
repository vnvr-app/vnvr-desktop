<script lang="ts">
  // Settings › General: how the CPU, RAM and GPU readout looks, each shown as it will be, or off.
  import { t } from '../lib/i18n.svelte.ts';
  import type { Meter } from '../lib/usage.ts';
  import { setUsageStyle, usageLook, USAGE_STYLES, type UsageStyle } from '../lib/usage-style.svelte.ts';
  import UsageMeters from './UsageMeters.svelte';

  const SAMPLE: Meter[] = [
    { name: 'CPU', level: 22, text: '22%', short: '22', unit: '%', tone: '' },
    { name: 'RAM', level: 40, text: '1.3 GB', short: '1.3', unit: 'GB', tone: '' },
    { name: 'GPU', level: 58, text: '58%', short: '58', unit: '%', tone: '' },
  ];
  function label(s: UsageStyle): string {
    switch (s) {
      case 'bars': return t('Columns', { context: 'usage' });
      case 'lines': return t('Text only', { context: 'usage' });
      case 'tracks': return t('Text and bars', { context: 'usage' });
      case 'mini': return t('Bars only', { context: 'usage' });
      case 'top': return t('In the top bar', { context: 'usage' });
      case 'off': return t('Off');
    }
  }
</script>

<div class="app-setting app-setting--stack">
  <div class="app-setting__label" id="usage-label">
    <b>{t('CPU, RAM and GPU used by VNVR')}</b><span>{t('At the foot of the left menu, or in the top bar while the window is wide enough. Press it to see what is counted.')}</span>
  </div>
  <div class="us-grid" role="radiogroup" aria-labelledby="usage-label">
    {#each USAGE_STYLES as s (s)}
      <label class="us-item">
        <input type="radio" name="usage-style" checked={usageLook.style === s} onchange={() => setUsageStyle(s)} />
        <span class="us-sample" aria-hidden="true">{#if s === 'off'}<span class="us-none"></span>{:else}<UsageMeters look={s} bars={SAMPLE} />{/if}</span>
        <span>{label(s)}</span>
      </label>
    {/each}
  </div>
</div>

<style>
  .us-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-2); }
  @media (max-width: 760px) { .us-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .us-item { position: relative; display: flex; flex-direction: column; align-items: center; justify-content: space-between; gap: var(--space-2); padding: var(--space-3) var(--space-2); border: 1px solid var(--line-100); border-radius: var(--radius-md); font-size: 13px; font-weight: 500; text-align: center; cursor: pointer; }
  .us-item:hover { background: var(--bg-200); }
  .us-item:has(:checked) { border-color: var(--brand); background: var(--brand-soft); color: var(--brand); }
  .us-item:has(:focus-visible) { outline: 2px solid var(--focus); outline-offset: 1px; }
  .us-item input { position: absolute; opacity: 0; pointer-events: none; }
  .us-sample { flex: 1; min-height: 66px; display: grid; place-items: center; }
  .us-none { width: 22px; height: 2px; border-radius: 1px; background: var(--ink-subtle); }
</style>
