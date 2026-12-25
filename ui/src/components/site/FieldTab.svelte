<script lang="ts">
  // Field tools that are not tied to one project: one device's diagnostics,
  // security check and view-only account, address tests and the WAN check.
  import DevicePicker from './field/DevicePicker.svelte';
  import Diagnose from './field/Diagnose.svelte';
  import Audit from './field/Audit.svelte';
  import Viewer from './field/Viewer.svelte';
  import Network from './field/Network.svelte';
  import Wan from './field/Wan.svelte';
  import { t } from '../../lib/i18n.svelte.ts';
  import { site } from '../../lib/site/store.svelte.ts';

  type Tool = 'diagnose' | 'audit' | 'viewer';
  let deviceId = $state('');
  let tool = $state<Tool | null>(null);
  const device = $derived(site.data.devices.find((d) => d.id === deviceId));
  const TOOLS: { id: Tool; label: () => string }[] = [
    { id: 'diagnose', label: () => t('Camera diagnostics') },
    { id: 'audit', label: () => t('Security check') },
    { id: 'viewer', label: () => t('View-only account') },
  ];
</script>

<section class="vn-section">
  <div class="vn-section__head"><h2>{t('One device')}</h2></div>
  <div class="vn-card">
    <div class="vn-field">
      <label for="field-device">{t('Device')}</label>
      <DevicePicker id="field-device" bind:value={() => deviceId, (v) => ((deviceId = v), (tool = null))} />
    </div>
    <div class="app-actions">
      {#each TOOLS as x (x.id)}
        <button class="vn-btn" class:vn-btn--primary={tool === x.id} aria-pressed={tool === x.id} disabled={!device} onclick={() => (tool = x.id)}>{x.label()}</button>
      {/each}
    </div>
    {#if device && tool === 'diagnose'}<Diagnose {device} />{/if}
    {#if device && tool === 'audit'}<Audit {device} />{/if}
    {#if device && tool === 'viewer'}<Viewer {device} />{/if}
  </div>
</section>

<section class="vn-section">
  <div class="vn-section__head"><h2>{t('Ping and ports')}</h2></div>
  <div class="vn-card"><Network /></div>
</section>

<section class="vn-section">
  <div class="vn-section__head"><h2>{t('Internet address')}</h2></div>
  <div class="vn-card"><Wan /></div>
</section>
