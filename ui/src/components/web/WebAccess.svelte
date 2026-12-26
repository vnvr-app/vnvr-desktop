<script lang="ts">
  // Settings on the web interface: the administrator password and signing out.
  import Globe from '@lucide/svelte/icons/globe';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import PasswordInput from '../PasswordInput.svelte';
  import { t } from '../../lib/i18n.svelte.ts';
  import { toast } from '../../lib/toast.svelte.ts';
  import { webPost } from '../../core/web.ts';
  import { webError } from '../../lib/web-error.ts';
  import { webSignOut } from '../../lib/web-sign-out.ts';

  let old = $state('');
  let next = $state('');
  let again = $state('');
  let error = $state('');
  let busy = $state(false);
  const complete = $derived(!!old && [...next].length >= 10 && next === again);

  async function change(e: SubmitEvent) {
    e.preventDefault();
    if (!complete) return;
    busy = true;
    error = '';
    try {
      await webPost('password', { old, new: next });
      old = next = again = '';
      toast(t('Password changed. Other browsers were signed out.'));
    } catch (err) {
      error = webError(err);
    } finally {
      busy = false;
    }
  }
</script>

<section class="vn-section">
  <div class="vn-section__head"><Globe class="vn-ico--lg" /><h2>{t('Web access')}</h2></div>
  <form class="vn-card" onsubmit={change}>
    <p class="app-settings__note">{t('Open this page only on your own network. Do not forward it to the internet: to watch from elsewhere, pair your phone in Remote access.')}</p>
    <div class="vn-field">
      <label for="web-old">{t('Current password')}</label>
      <PasswordInput id="web-old" bind:value={old} autocomplete="current-password" />
    </div>
    <div class="vn-field">
      <label for="web-new">{t('New password')}</label>
      <PasswordInput id="web-new" bind:value={next} autocomplete="new-password" />
      <span class="vn-field__help">{t('Use at least 10 characters')}</span>
    </div>
    <div class="vn-field">
      <label for="web-new2">{t('Type it again')}</label>
      <PasswordInput id="web-new2" bind:value={again} autocomplete="new-password" />
      {#if again && again !== next}<span class="vn-field__help">{t('The two passwords differ.')}</span>{/if}
    </div>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
    <div class="vn-row web-access__actions">
      <button type="button" class="vn-btn" onclick={() => void webSignOut()}>{t('Sign out of this browser')}</button>
      <span class="app-spacer"></span>
      <button class="vn-btn vn-btn--primary" disabled={busy || !complete}>{t('Change password')}</button>
    </div>
  </form>
</section>

<style>
  .web-access__actions { display: flex; align-items: center; gap: var(--space-2); flex-wrap: wrap; }
</style>
