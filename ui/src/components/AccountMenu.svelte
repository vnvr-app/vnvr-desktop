<script lang="ts">
  // Account menu at the foot of the left rail: this computer, its role
  // (standalone, Hub, viewing a Hub) and, for a Hub, its VNVR Cloud plan and
  // account (the only sign-in VNVR has). Opens upward, to the right of the rail.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { planLabel } from '../lib/cloud.ts';
  import { openExternal } from '../core/tauri.ts';
  import { hubErrorText } from '../lib/hub.ts';
  import Dialog from './Dialog.svelte';
  import { isWeb } from '../core/platform.ts';
  import { webSignOut } from '../lib/web-sign-out.ts';
  import LogOut from '@lucide/svelte/icons/log-out';
  import type { HubCloud } from '../core/types.ts';
  import CircleUserRound from '@lucide/svelte/icons/circle-user-round';
  import Network from '@lucide/svelte/icons/network';
  import Link from '@lucide/svelte/icons/link';
  import Cloud from '@lucide/svelte/icons/cloud';
  import Settings from '@lucide/svelte/icons/settings';
  import CircleHelp from '@lucide/svelte/icons/circle-help';
  import Info from '@lucide/svelte/icons/info';
  import Wand from '@lucide/svelte/icons/wand-sparkles';

  let open = $state(false);
  let wrap: HTMLElement | undefined = $state();
  let cloud = $state<HubCloud | null>(null);

  const role = $derived(app.hub?.role ?? app.hello?.role);
  const roleLabel = $derived(role === 'hub' ? t('Hub') : role === 'client' ? t('Client') : role === 'standalone' ? t('Standalone') : '');
  const name = $derived(app.hub?.name?.trim() || t('This computer'));
  const initial = $derived(name.charAt(0).toUpperCase());

  const relayLine = $derived.by(() => {
    if (role === 'client') return app.hub?.remote?.name ? t('Viewing {name}', { name: app.hub.remote.name }) : t('Viewing a Hub');
    if (role !== 'hub') return t('Cameras stay on this computer');
    switch (app.hub?.relayState) {
      case 'online':
        return t('Remote access on');
      case 'connecting':
        return t('Connecting…');
      case 'error':
        return t('Remote access is disconnected');
      default:
        return t('Remote access off');
    }
  });

  const plan = $derived(cloud ? planLabel(cloud) : '');

  let asking = $state(false);
  let failed = $state('');

  async function signOut() {
    failed = '';
    try {
      cloud = await app.core!.cloudSignOut(false);
      asking = false;
    } catch (e) {
      failed = hubErrorText(e);
    }
  }

  async function toggle() {
    open = !open;
    if (open && app.core) {
      cloud = await app.core.hubCloud().catch(() => null);
    }
  }

  function go(fn: () => void) {
    open = false;
    fn();
  }

  function onWindowClick(e: MouseEvent) {
    if (open && wrap && !wrap.contains(e.target as Node)) open = false;
  }

  function onWindowKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') {
      open = false;
      e.preventDefault();
    }
  }
</script>

<svelte:window onclick={onWindowClick} onkeydown={onWindowKey} />

<div class="app-account" bind:this={wrap}>
  <button class="app-rail__item" aria-current={app.page === 'account' ? 'page' : undefined} aria-haspopup="menu" aria-expanded={open} title={t('Account')} onclick={() => void toggle()}>
    <CircleUserRound class="vn-ico--lg" />
    <span>{t('Account')}</span>
  </button>

  {#if open}
    <div class="app-menu app-account__menu" role="menu" aria-label={t('Account')}>
      <div class="app-account__head">
        <span class="app-account__avatar" aria-hidden="true">{initial}</span>
        <span class="app-account__who">
          <b>{name}</b>
          <span>{relayLine}</span>
        </span>
        {#if roleLabel}<span class="vn-badge vn-badge--brand">{roleLabel}</span>{/if}
      </div>

      {#if role === 'hub' && plan}
        <div class="app-account__plan">
          <Cloud />
          <span class="app-spacer">{plan}</span>
          {#if cloud?.upgradeUrl && cloud.plan === 'free'}
            <button class="vn-btn vn-btn--soft app-account__upgrade" role="menuitem" onclick={() => go(() => void openExternal(cloud!.upgradeUrl))}>{t('Upgrade')}</button>
          {/if}
        </div>
      {/if}

      <span class="app-account__sep" role="separator"></span>
      {#if cloud?.account}
        <button role="menuitem" onclick={() => go(() => app.goto('account'))}>
          <Cloud />
          <span class="app-account__cloud">
            <span>{t('VNVR Cloud account')}</span>
            <small>{cloud.account.email || t('Not signed in')}</small>
          </span>
        </button>
      {/if}
      <button role="menuitem" onclick={() => go(() => app.openHub('hub'))}><Network />{t('Remote access')}</button>
      <button role="menuitem" onclick={() => go(() => app.openHub('connect'))}><Link />{t('Connect to a Hub')}</button>
      <span class="app-account__sep" role="separator"></span>
      <button role="menuitem" onclick={() => go(() => app.openSettings('general'))}><Settings />{t('Settings')}</button>
      <button role="menuitem" onclick={() => go(() => (app.setupOpen = true))}><Wand />{t('Run setup again')}</button>
      <button role="menuitem" onclick={() => go(() => (app.helpOpen = true))}><CircleHelp />{t('Help')}</button>
      <button role="menuitem" onclick={() => go(() => app.openSettings('about'))}>
        <Info /><span class="app-spacer">{t('About VNVR')}</span>
        {#if app.hello?.coreVersion}<span class="app-account__ver">{app.hello.coreVersion}</span>{/if}
      </button>
      {#if isWeb}
        <span class="app-account__sep" role="separator"></span>
        <button role="menuitem" onclick={() => go(() => void webSignOut())}><LogOut />{t('Sign out of this browser')}</button>
      {/if}
      {#if cloud?.account?.email}
        <span class="app-account__sep" role="separator"></span>
        <button role="menuitem" onclick={() => go(() => ((failed = ''), (asking = true)))}><LogOut />{t('Sign out')}</button>
      {/if}
    </div>
  {/if}
</div>

<Dialog open={asking} size="sm" title={t('Sign out of VNVR Cloud?')} onclose={() => (asking = false)}>
  <p>{t('This Hub leaves {email}. Devices away from home cannot watch until you sign in again; this network keeps working.', { email: cloud?.account?.email ?? '' })}</p>
  {#if failed}<p role="alert">{failed}</p>{/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (asking = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" onclick={() => void signOut()}>{t('Sign out')}</button>
  {/snippet}
</Dialog>

<style>
  .app-account__cloud { display: grid; min-width: 0; }
  .app-account__cloud small { font-size: 12px; color: var(--ink-muted); overflow-wrap: anywhere; }
</style>
