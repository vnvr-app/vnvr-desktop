<script lang="ts">
  // The Account page: VNVR Cloud sign-in, plan, usage and licence.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import CloudCard from './CloudCard.svelte';
</script>

<div class="app-page">
  <h1 class="vn-text-title-lg app-page__title">{t('Account')}</h1>
  <CloudCard hubId={app.hub?.role === 'hub' ? (app.hub.hubId ?? '') : ''} />
</div>
