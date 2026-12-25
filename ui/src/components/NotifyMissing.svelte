<script lang="ts">
  // Shown next to alert settings when no notification channel is on and set
  // up: alerts still match, but nothing leaves this computer. The button opens
  // Settings → Notifications, where the channels (Telegram, Zalo, webhook) live.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { anyProviderReady } from '../lib/notify.ts';
  import type { NotifyConfig } from '../core/index.ts';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    /** The config when the caller already has it; otherwise it is read here. */
    config?: NotifyConfig | null;
    /** Called before navigating, e.g. to close the dialog this sits in. */
    onopen?: () => void;
    compact?: boolean;
  }
  let { config, onopen, compact = false }: Props = $props();

  let loaded = $state<NotifyConfig | null>(null);
  $effect(() => {
    void app.notifyVersion;
    if (config !== undefined || !app.core) return;
    let gone = false;
    app.core.getNotifyConfig().then(
      (c) => { if (!gone) loaded = c; },
      () => {},
    );
    return () => { gone = true; };
  });
  const cfg = $derived(config !== undefined ? config : loaded);
  // Unknown (still loading, or an old core) is not "missing": say nothing.
  const missing = $derived(!!cfg && !anyProviderReady(cfg));

  function open() {
    onopen?.();
    app.openSettings('notifications');
  }
</script>

{#if missing}
  <div class="vn-banner vn-banner--warn app-nm" class:app-nm--compact={compact} role="note">
    <TriangleAlert />
    <div class="app-nm__body">
      <span>{t('No notification channel is set up: nothing is sent. Set one up in Settings → Notifications.')}</span>
      <button type="button" class="app-nm__link" onclick={open}>{t('Set up notifications')}</button>
    </div>
  </div>
{/if}

<style>
  .app-nm__body { display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-1); }
  .app-nm__link { border: 0; background: none; padding: 0; color: var(--brand); font: inherit; font-weight: 500; cursor: pointer; }
  .app-nm__link:hover { text-decoration: underline; }
  .app-nm--compact { padding: var(--space-2) var(--space-3); }
</style>
