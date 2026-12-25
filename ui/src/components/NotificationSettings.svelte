<script lang="ts">
  // Settings > Notifications: only the channels alerts are sent through
  // (Telegram, Zalo, webhook). Which events alert is set where they happen:
  // camera alerts in the camera's properties, AI alerts on the AI page. Every alert goes to each channel that is on.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { PROVIDERS } from '../lib/notify.ts';
  import type { NotifyConfig } from '../core/index.ts';
  import NotifyProviderCard from './NotifyProviderCard.svelte';
  import Bell from '@lucide/svelte/icons/bell';

  let config = $state<NotifyConfig | null>(null);
  let unavailable = $state(false);

  $effect(() => {
    if (!app.core) return;
    let gone = false;
    app.core.getNotifyConfig().then(
      (c) => { if (!gone) config = c; },
      () => { if (!gone) unavailable = true; },
    );
    return () => { gone = true; };
  });
</script>

<section class="vn-section">
  <div class="vn-section__head"><Bell class="vn-ico--lg" /><h2>{t('Notification channels')}</h2></div>
  <div class="vn-card vn-col" style:gap="var(--space-2)">
    {#if unavailable}
      <p class="app-settings__note">{t('Alerts are not available with this VNVR service.')}</p>
    {:else}
      <p class="app-settings__note">
        {t('Where VNVR sends alerts. Every alert goes to each channel that is on. The computer running VNVR must stay on and online.')}
      </p>
      <p class="app-settings__note">
        {t('Which events alert is chosen per camera: camera alerts (covered, video lost, motion…) in the camera’s properties, AI alerts (people, vehicles) on the Monitoring page.')}
      </p>
    {/if}
  </div>
</section>

{#if config}
  {#each PROVIDERS as id (id)}
    <NotifyProviderCard {id} {config} onsaved={(c) => { config = c; app.notifyVersion++; }} />
  {/each}
{:else if !unavailable}
  <p class="app-settings__note">{t('Loading…')}</p>
{/if}
