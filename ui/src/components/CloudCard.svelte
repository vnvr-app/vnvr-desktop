<script lang="ts">
  import CardArt from './CardArt.svelte';
  // VNVR Cloud on the Hub page (docs/reference/relay-licence.md): the plan the
  // relay reports, how much HD remote viewing is left this month (a share,
  // not GB), what happens after it (Starter: no more relaying, only direct
  // connections; paid: standard quality), the licence key and the way to upgrade.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { licenceStatusText, planLabel, quotaReached, usedShare } from '../lib/cloud.ts';
  import { hubErrorText } from '../lib/hub.ts';
  import { openExternal, type HubCloud } from '../core/index.ts';
  import Cloud from '@lucide/svelte/icons/cloud';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import LogIn from '@lucide/svelte/icons/log-in';
  import Dialog from './Dialog.svelte';

  let { hubId = '' }: { hubId?: string } = $props();

  let cloud = $state<HubCloud | null>(null);
  let key = $state('');
  let busy = $state(false);
  let error = $state('');

  $effect(() => {
    const core = app.core;
    if (!core) return;
    let gone = false;
    void core.hubCloud(true).then((c) => { if (!gone) cloud = c; }, () => undefined);
    const off = core.onHubCloud((c) => (cloud = c));
    // Usage moves while devices watch through the relay.
    const id = setInterval(() => void core.hubCloud(true).then((c) => { if (!gone) cloud = c; }, () => undefined), 60_000);
    return () => { gone = true; off(); clearInterval(id); };
  });

  const date = (iso?: string) => (iso ? new Intl.DateTimeFormat(currentLanguage(), { dateStyle: 'medium' }).format(new Date(iso)) : '');
  const usage = $derived(cloud?.usage);
  const share = $derived(usedShare(usage));
  const full = $derived(quotaReached(cloud));
  const resetText = $derived(date(usage?.resetAt));
  const recentBusy = $derived(cloud?.lastLimit === 'turn_sessions' && !!cloud.lastLimitAt && Date.now() - Date.parse(cloud.lastLimitAt) < 3600e3);
  // The free plan's limits are hard on VNVR's relay: past them it hands out no
  // TURN (TURN_REQUIRE_LICENCE). Paid plans keep it and get standard quality.
  const starter = $derived(cloud?.plan === 'free');
  const canUpgrade = $derived(cloud?.relayMode === 'cloud' && cloud.plan !== 'cloud');
  const keyOk = $derived(/^vnvr1\.[\w-]+\.[\w-]+$/.test(key.trim()));

  const account = $derived(cloud?.account);
  // Signed out, this Hub is on the local network only: the plan, its usage
  // and the licence key have nothing to say yet.
  const signedOut = $derived(!!account && !account.email);
  /** The confirmation open: leaving the account, or deleting it. */
  let asking = $state<'signout' | 'delete' | null>(null);
  let accountError = $state('');

  async function act(run: () => Promise<HubCloud>) {
    busy = true;
    accountError = '';
    try {
      cloud = await run();
    } catch (e) {
      accountError = hubErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function useCloud() {
    await app.core!.hubConfig({ relayMode: 'cloud' });
    return app.core!.hubCloud(true);
  }

  const openSignIn = (url: string) => void openExternal(url).catch(() => undefined);

  async function signIn() {
    await act(() => app.core!.cloudLogin());
    if (cloud?.account?.login) openSignIn(cloud.account.login.url);
  }

  function confirmLeave() {
    const del = asking === 'delete';
    asking = null;
    void act(() => app.core!.cloudSignOut(del));
  }

  // The Hub page's "Sign in" lands here and starts at once.
  $effect(() => {
    if (!app.cloudSignInWanted || !cloud?.account) return;
    app.cloudSignInWanted = false;
    if (!cloud.account.email) void signIn();
  });

  async function saveLicence(v: string) {
    busy = true;
    error = '';
    try {
      cloud = await app.core!.setCloudLicence(v);
      key = '';
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="vn-section">
  <div class="vn-section__head"><Cloud class="vn-ico--lg" /><h2>{t('VNVR Cloud')}</h2></div>
  <div class="vn-card">
    {#if !cloud}
      <p class="app-settings__note"><LoaderCircle class="app-spin" /> {t('Checking the plan…')}</p>
    {:else}
      <div class="vn-feature vn-feature--panel vn-feature--sky" style:min-height="140px">
        <CardArt pattern="cloud" />
        {#if planLabel(cloud)}<div class="vn-feature__chips"><span class="vn-feature__chip">{planLabel(cloud)}</span></div>{/if}
        <h3>{t('Watch from anywhere, cameras stay off the internet')}</h3>
        {#if signedOut}
          <span class="vn-feature__foot"><span>{t('Starter plan: free, with limits on HD remote viewing.')}</span></span>
        {:else if canUpgrade}
          <span class="vn-feature__foot">
            <span>{t('HD through VNVR servers, more devices at once.')}</span>
            <button class="vn-btn" onclick={() => void openExternal('https://vnvr.app/cloud').catch(() => undefined)}><ExternalLink />{t('Upgrade')}</button>
          </span>
        {/if}
      </div>

      {#if account}
        <div class="app-setting app-setting--stack">
          {#if account.email}
            <div class="vn-row" style:border="0" style:padding="0">
              <div class="vn-row__main">
                <b>{t('Signed in')}</b>
                <span>{account.email}</span>
              </div>
              <button class="vn-btn" disabled={busy} onclick={() => (asking = 'signout')}>{t('Sign out')}</button>
              <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => (asking = 'delete')}>{t('Delete account')}</button>
            </div>
          {:else if account.login}
            <div class="app-setting__label">
              <b>{t('Finish signing in in your browser')}</b>
              <span>{t('Type this code on the sign-in page. Never give it to anyone.')}</span>
            </div>
            <p class="vn-mono app-cloud__code">{account.login.code}</p>
            <div class="app-inline">
              <button class="vn-btn vn-btn--primary" onclick={() => openSignIn(account.login!.url)}><ExternalLink />{t('Open the sign-in page')}</button>
              <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={() => void act(() => app.core!.cloudLoginCancel())}>{t('Cancel')}</button>
              <LoaderCircle class="app-spin" />
            </div>
          {:else}
            <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>
              <b>{t('Sign in to use VNVR Cloud.')}</b>
              {t('Without signing in, paired devices watch on this network only.')}
            </div></div>
            <div class="app-inline">
              <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void signIn()}><LogIn />{t('Sign in')}</button>
              <span class="app-settings__note">{t('With Google or a code sent to your email.')}</span>
            </div>
          {/if}
          {#if accountError}<p class="app-settings__note app-cloud__error" role="alert">{accountError}</p>{/if}
        </div>
      {/if}

      {#if signedOut}
        <!-- nothing more until someone signs in -->
      {:else if app.hub && app.hub.role !== 'hub'}
        <div class="app-inline">
          <span class="app-settings__note">{t('Turn on this computer’s Hub to watch from away.')}</span>
          <button class="vn-btn vn-btn--primary" onclick={() => app.openHub('hub')}>{t('Open the Hub page')}</button>
        </div>
      {:else if cloud.relayMode === 'lan'}
        <div class="app-inline">
          <span class="app-settings__note">{t('Remote access is LAN only, so no relay and no relayed traffic are used.')}</span>
          <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void act(useCloud)}>{t('Use VNVR Cloud')}</button>
        </div>
      {:else if cloud.relayMode === 'self'}
        <p class="app-settings__note">{t('Your own relay sets its own limits. VNVR does not count or limit anything on it.')}</p>
      {:else if !usage}
        <p class="app-settings__note">
          {cloud.relayState === 'online' ? t('The relay did not report a plan. It may be an older version.') : t('The plan and usage show once the Hub is connected to the relay.')}
        </p>
      {:else}
        {#if full}
          <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>
            <b>{t("This month's HD remote viewing is used up.")}</b>
            {starter
              ? t('Devices that cannot connect directly cannot watch until {date}. Devices that connect directly still watch.', { date: resetText })
              : t('Every device can still watch. Devices that cannot connect directly see standard quality until {date}.', { date: resetText })}
          </div></div>
        {:else if recentBusy}
          <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>
            {starter
              ? t('{count, plural, one {# device was already watching through VNVR servers, so another one could only connect directly.} other {# devices were already watching through VNVR servers, so another one could only connect directly.}}', { count: usage.turnSessionsCap })
              : t('{count, plural, one {# device was already watching in HD through VNVR servers, so another one got standard quality.} other {# devices were already watching in HD through VNVR servers, so another one got standard quality.}}', { count: usage.turnSessionsCap })}
          </div></div>
        {/if}

        <div class="app-setting app-setting--stack">
          <div class="app-setting__label">
            <b>{t('HD remote viewing this month')}</b>
            <span>{t('Most devices connect directly and use none of this. It counts only video that has to go through VNVR servers.')}</span>
          </div>
          {#if share !== null}
            <div class="app-disk">
              <div class="app-disk__bar" role="meter" aria-label={t('HD remote viewing this month')} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)}
                aria-valuetext={t('{percent}% used', { percent: Math.round(share * 100) })}>
                <span class="app-disk__vnvr" class:app-cloud__full={full} style:width="{share * 100}%"></span>
              </div>
              <div class="app-disk__legend">
                <span class="vn-mono">{t('{percent}% used', { percent: Math.round(share * 100) })}</span>
                <span class="app-spacer"></span>
                <span>{t('Starts again on {date}', { date: resetText })}</span>
              </div>
            </div>
            <p class="app-settings__note">
              {starter
                ? t('After that, devices that cannot connect directly cannot watch until the month starts again or you upgrade. Devices that connect directly still watch.')
                : t('After that, every device can still watch; devices that cannot connect directly see standard quality until the month starts again.')}
            </p>
          {:else}
            <p class="app-settings__note">{t('No monthly limit: every device watches in HD.')}</p>
          {/if}
          {#if usage.turnSessionsCap > 0}
            <p class="app-settings__note">
              {starter
                ? t('{count, plural, one {# device at a time can watch through VNVR servers; more devices can watch only if they connect directly.} other {# devices at a time can watch through VNVR servers; more devices can watch only if they connect directly.}}', { count: usage.turnSessionsCap })
                : t('{count, plural, one {# device at a time can watch in HD through VNVR servers; more devices still watch, at standard quality.} other {# devices at a time can watch in HD through VNVR servers; more devices still watch, at standard quality.}}', { count: usage.turnSessionsCap })}
            </p>
          {/if}
        </div>
      {/if}

      {#if cloud.relayMode !== 'lan' && !signedOut && hubId}
        <div class="app-setting app-setting--stack">
          <div class="app-setting__label">
            <b><label for="cloud-licence">{t('Licence key')}</label></b>
            <span>{t('Paste the key you received for this Hub. The relay checks the key by itself.')}</span>
          </div>
          {#if cloud.licence}
            <div class="vn-row" style:border="0" style:padding="0">
              <div class="vn-row__main">
                <b class="vn-mono">{cloud.licence.id}</b>
                <span>{t('Valid until {date}', { date: date(cloud.licence.expires) })}</span>
              </div>
              <span class="vn-badge" class:vn-badge--ok={cloud.licence.status === 'ok'} class:vn-badge--warn={!['ok', 'pending'].includes(cloud.licence.status)}>
                {#if cloud.licence.status === 'pending'}<LoaderCircle class="app-spin" size={12} />{:else}<span class="vn-badge__dot"></span>{/if}{licenceStatusText(cloud.licence.status)}
              </span>
              <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => void saveLicence('')}>{t('Remove')}</button>
            </div>
          {/if}
          <div class="vn-field" class:vn-field--error={!!error}>
            <div class="app-inline">
              <input id="cloud-licence" class="vn-input vn-input--mono" placeholder="vnvr1.…" spellcheck="false" autocomplete="off" bind:value={key}
                aria-describedby="cloud-licence-help" aria-invalid={!!error} onkeydown={(e) => e.key === 'Enter' && keyOk && void saveLicence(key.trim())} />
              <button class="vn-btn" disabled={busy || !keyOk} onclick={() => void saveLicence(key.trim())}>{cloud.licence ? t('Replace') : t('Save')}</button>
            </div>
            <span class="vn-field__help" id="cloud-licence-help">
              {#if error}{error}{:else if hubId}{t('Keys are tied to a Hub. This Hub is {id}.', { id: hubId })}{/if}
            </span>
          </div>
        </div>
      {/if}
    {/if}
  </div>
</section>

<Dialog open={asking === 'signout'} size="sm" title={t('Sign out of VNVR Cloud?')} onclose={() => (asking = null)}>
  <p>{t('This Hub leaves {email}. Devices away from home cannot watch until you sign in again; this network keeps working.', { email: account?.email ?? '' })}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (asking = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" onclick={confirmLeave}>{t('Sign out')}</button>
  {/snippet}
</Dialog>

<Dialog open={asking === 'delete'} size="sm" title={t('Delete your VNVR account?')} onclose={() => (asking = null)}>
  <p>{t('The account {email} and its address are deleted from VNVR. This cannot be undone. Cameras and recordings on this computer are not touched.', { email: account?.email ?? '' })}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (asking = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" onclick={confirmLeave}>{t('Delete account')}</button>
  {/snippet}
</Dialog>

<style>
  .app-cloud__code { font-size: 22px; font-weight: 600; letter-spacing: 2px; margin: var(--space-2) 0; }
  .app-cloud__error { color: var(--danger); }
</style>
