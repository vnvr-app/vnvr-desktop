<script lang="ts">
  // Destinations planned for later versions.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import History from '@lucide/svelte/icons/history';
  import Sparkles from '@lucide/svelte/icons/sparkles';
  import Network from '@lucide/svelte/icons/network';

  const info = $derived.by(() => {
    switch (app.page) {
      case 'playback':
        return { icon: History, title: t('Playback'), text: t('Find and play back recordings from your recorders on a 24-hour timeline.') };
      case 'ai':
        return { icon: Sparkles, title: t('AI'), text: t('Detect people and vehicles on this computer, without sending video anywhere.') };
      default:
        return { icon: Network, title: t('Hub'), text: t('Let your phone and other computers view cameras through this one.') };
    }
  });
</script>

<div class="app-empty">
  <div class="vn-card">
    <div class="vn-card__title"><info.icon class="vn-ico--lg" />{info.title}<span class="vn-badge">{t('Later version')}</span></div>
    <p>{info.text}</p>
    <p>{t('This part is available in a later version of VNVR.')}</p>
    <div class="app-actions"><button class="vn-btn" onclick={() => (app.page = 'live')}>{t('Back to the live wall')}</button></div>
  </div>
</div>
