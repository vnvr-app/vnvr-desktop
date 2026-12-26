<script lang="ts">
  // The web interface: first the setup or sign-in page, then the app.
  import { onMount } from 'svelte';
  import { setLucideProps } from '@lucide/svelte/context';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import App from '../../App.svelte';
  import PasswordInput from '../PasswordInput.svelte';
  import logoUrl from '../../../design/logo/vnvr-icon-small.svg?url';
  import { chooseLanguage, currentLanguage, LANGUAGES, loadLanguage, systemLanguage, t } from '../../lib/i18n.svelte.ts';
  import { webPost, webStatus, type WebStatus } from '../../core/web.ts';
  import { webError } from '../../lib/web-error.ts';

  setLucideProps({ size: 16, strokeWidth: 1.75, class: 'vn-ico' });

  let status = $state<WebStatus | null>(null);
  let code = $state('');
  let password = $state('');
  let again = $state('');
  let error = $state('');
  let busy = $state(false);
  let ready = $state(false);

  async function load() {
    error = '';
    try {
      status = await webStatus();
    } catch (e) {
      error = webError(e);
    }
  }

  onMount(async () => {
    await loadLanguage(systemLanguage());
    await load();
    ready = true;
  });

  const setup = $derived(status?.setup ?? false);
  const short = $derived(setup && !!password && [...password].length < (status?.minPassword ?? 10));
  const differs = $derived(setup && !!again && again !== password);
  const complete = $derived(!!password && (!setup || (!!code.trim() && !short && again === password)));

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!complete) return;
    busy = true;
    error = '';
    try {
      if (setup) await webPost('setup', { code, password });
      else await webPost('login', { password });
      password = again = code = '';
      await load();
    } catch (err) {
      error = webError(err);
    } finally {
      busy = false;
    }
  }
</script>

{#if status?.signedIn}
  <App />
{:else if !ready}
  <div class="app-boot" role="status"><LoaderCircle class="app-spin" />{t('Connecting…')}</div>
{:else}
  <main class="web-gate">
    <div class="web-gate__card vn-card">
      <span class="vn-topbar__brand"><img class="vn-topbar__mark" src={logoUrl} alt="" width="28" height="28" />VNVR</span>
      {#if !status}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
        <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={load}>{t('Try again')}</button>
      {:else}
        <h1 class="vn-text-title">{setup ? t('Set up this server') : t('Sign in')}</h1>
        {#if setup}
          <p class="web-gate__note">{t('VNVR printed a setup code in its log when it started. Type it here, then choose the administrator password.')}</p>
        {/if}
        <form onsubmit={submit}>
          {#if setup}
            <div class="vn-field">
              <label for="web-code">{t('Setup code')}</label>
              <input id="web-code" class="vn-input vn-input--mono" bind:value={code} autocomplete="one-time-code" autocapitalize="characters" spellcheck="false" placeholder="XXXX-XXXX-XXXX" />
            </div>
          {/if}
          <div class="vn-field">
            <label for="web-password">{t('Administrator password')}</label>
            <PasswordInput id="web-password" bind:value={password} autocomplete={setup ? 'new-password' : 'current-password'} />
            {#if short}<span class="vn-field__help">{t('Use at least 10 characters')}</span>{/if}
          </div>
          {#if setup}
            <div class="vn-field">
              <label for="web-again">{t('Type it again')}</label>
              <PasswordInput id="web-again" bind:value={again} autocomplete="new-password" />
              {#if differs}<span class="vn-field__help">{t('The two passwords differ.')}</span>{/if}
            </div>
          {/if}
          {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
          <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy || !complete}>{setup ? t('Set password and continue') : t('Sign in')}</button>
        </form>
        {#if !setup}
          <p class="web-gate__note">{t('Forgot the password? On the server, run vnvr-core web-reset to get a new setup code.')}</p>
        {/if}
      {/if}
      <div class="web-gate__langs">
        {#each LANGUAGES as l (l.code)}
          <button class="vn-btn vn-btn--sm" class:vn-btn--ghost={currentLanguage() !== l.code} aria-pressed={currentLanguage() === l.code} onclick={() => void chooseLanguage(l.code)}>{l.name}</button>
        {/each}
      </div>
    </div>
  </main>
{/if}

<style>
  .web-gate { flex: 1; display: flex; align-items: center; justify-content: center; padding: var(--space-4); overflow: auto; }
  .web-gate__card { width: 380px; max-width: 100%; margin: auto; }
  .web-gate__card h1 { margin: 0; }
  .web-gate form { display: flex; flex-direction: column; gap: var(--space-4); }
  .web-gate__note { margin: 0; font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .web-gate__langs { display: flex; justify-content: center; gap: var(--space-2); }
</style>
