<script lang="ts">
  // The security check of one device of the site book. It changes nothing.
  import { app } from '../../../lib/app.svelte.ts';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { findingCopy, bySeverity, severityBadge, severityLabel } from '../../../lib/security.ts';
  import type { SecurityFinding } from '../../../core/index.ts';
  import type { SiteDevice } from '../../../lib/site/store.svelte.ts';
  import { failText, reason } from './text.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';

  let { device }: { device: SiteDevice } = $props();

  let result = $state<{ code?: string; findings: SecurityFinding[] } | null>(null);
  let error = $state('');
  let busy = $state(false);

  async function run() {
    busy = true;
    error = '';
    result = null;
    const id = device.id;
    try {
      const r = await app.core!.site<{ code?: string; findings: SecurityFinding[] }>('field.audit', { deviceId: id });
      if (id === device.id) result = r;
    } catch (e) {
      error = failText(e);
    } finally {
      busy = false;
    }
  }
  const id = $derived(device.id);
  $effect(() => {
    if (id) void run();
  });
</script>

<div class="vn-col">
  {#if busy}<p role="status"><LoaderCircle class="app-spin vn-ico" /> {t('Checking…')}</p>{/if}
  {#if error || result?.code}<div class="vn-banner vn-banner--danger" role="alert"><div>{error || reason(result?.code)}</div></div>{/if}
  {#if result && !result.code && !result.findings.length}<p>{t('Nothing to report from what could be checked.')}</p>{/if}
  {#if result?.findings.length}
    <ul class="app-sec__list">
      {#each [...result.findings].sort(bySeverity) as f (f.id)}
        {@const c = findingCopy(f)}
        <li class="app-sec__item">
          <div class="app-sec__head"><span class="vn-badge {severityBadge(f.severity)}">{severityLabel(f.severity)}</span><b>{c.title}</b></div>
          <p class="app-sec__text">{c.detail}</p>
          <p class="app-sec__text app-sec__fix">{c.fix}</p>
        </li>
      {/each}
    </ul>
  {/if}
  <div class="app-actions"><button class="vn-btn" disabled={busy} onclick={run}><RefreshCw />{t('Check again')}</button></div>
</div>
