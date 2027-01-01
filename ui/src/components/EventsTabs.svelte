<script lang="ts">
  // The two halves of Events: what cameras saw, and what was lost.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import Bell from '@lucide/svelte/icons/bell';
  import Unplug from '@lucide/svelte/icons/unplug';
</script>

<div class="vn-tabs app-evtabs" role="tablist" aria-label={t('Events')}>
  <button role="tab" aria-selected={app.eventsTab === 'events'} onclick={() => (app.eventsTab = 'events')}><Bell />{t('Camera events')}</button>
  <button role="tab" aria-selected={app.eventsTab === 'outages'} onclick={() => (app.eventsTab = 'outages')}><Unplug />{t('Lost connections')}</button>
</div>

<style>
  .app-evtabs { flex: none; }
  .app-evtabs button { display: inline-flex; align-items: center; gap: var(--space-2); }
  .app-evtabs button :global(svg) { width: 17px; height: 17px; }
</style>
