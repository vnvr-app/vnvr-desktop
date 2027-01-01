<script lang="ts">
  import UsageStatus from './UsageStatus.svelte';
  import { innerWidth } from 'svelte/reactivity/window';
  import { usageLook, usagePlace } from '../lib/usage-style.svelte.ts';
  // One compact 48px row: brand, where you are, wall layout, role and icons.
  import { t, LANGUAGES } from '../lib/i18n.svelte.ts';
  import { app, settingsTabLabel } from '../lib/app.svelte.ts';
  import { LAYOUTS } from '../lib/wall.ts';
  import Globe from '@lucide/svelte/icons/globe';
  import User from '@lucide/svelte/icons/user';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import Check from '@lucide/svelte/icons/check';
  import PanelRight from '@lucide/svelte/icons/panel-right';
  import Sun from '@lucide/svelte/icons/sun';
  import Moon from '@lucide/svelte/icons/moon';
  import Monitor from '@lucide/svelte/icons/monitor';
  import Bell from '@lucide/svelte/icons/bell';
  import Settings from '@lucide/svelte/icons/settings';
  import CircleHelp from '@lucide/svelte/icons/circle-help';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import { notices } from '../lib/notices.svelte.ts';
  import { noticeAge, noticeText } from '../lib/notices.ts';
  import { currentLanguage } from '../lib/i18n.svelte.ts';
  import { THEMES, type Theme } from '../lib/theme.ts';
  import CircleArrowUp from '@lucide/svelte/icons/circle-arrow-up';
  import { updates, versionLabel } from '../lib/updates.svelte.ts';
  import logoUrl from '../../design/logo/vnvr-icon-small.svg?url';

  type Menu = 'theme' | 'language';
  let openMenu = $state<Menu | null>(null);
  let themeWrap: HTMLElement | undefined = $state();
  let langWrap: HTMLElement | undefined = $state();
  let bellWrap: HTMLElement | undefined = $state();

  const THEME_ICONS = { system: Monitor, dark: Moon, light: Sun } as const;
  const themeLabel = (th: Theme) => (th === 'dark' ? t('Dark') : th === 'light' ? t('Light') : t('System'));
  const ThemeIcon = $derived(THEME_ICONS[app.theme]);

  function toggle(menu: Menu) {
    openMenu = openMenu === menu ? null : menu;
    notices.open = false;
  }

  function toggleNotices() {
    openMenu = null;
    notices.toggle();
  }

  const unreadLabel = $derived(notices.unread > 99 ? '99+' : String(notices.unread));

  const roleLabel = $derived.by(() => {
    switch (app.hello?.role) {
      case 'hub':
        return t('Hub');
      case 'client':
        return t('Client');
      case 'standalone':
        return t('Standalone');
      default:
        return '';
    }
  });

  const pageLabel = $derived.by(() => {
    switch (app.page) {
      case 'home':
        return t('Home');
      case 'playback':
        return t('Playback');
      case 'events':
        return t('Events');
      case 'ai':
        return t('Monitoring');
      case 'scenarios':
        return t('Scenarios');
      case 'models':
        return t('AI');
      case 'hub':
        return t('Hub');
      case 'tools':
        return t('Tools');
      case 'account':
        return t('Account');
      default:
        return '';
    }
  });

  const tabLabel = $derived(settingsTabLabel(app.settingsTab));

  const version = $derived(versionLabel(updates.appVersion));
  const offered = $derived(updates.offered);

  // The version opens About and checks again (About shows the result).
  function openAbout() {
    app.openSettings('about');
    if (!updates.available) void updates.check();
  }

  function onWindowClick(e: MouseEvent) {
    if (notices.open && bellWrap && !bellWrap.contains(e.target as Node)) notices.open = false;
    const wrap = openMenu === 'theme' ? themeWrap : openMenu === 'language' ? langWrap : undefined;
    if (wrap && !wrap.contains(e.target as Node)) openMenu = null;
  }

  function onWindowKey(e: KeyboardEvent) {
    if (notices.open && e.key === 'Escape') {
      notices.open = false;
      e.preventDefault();
    }
    if (openMenu && e.key === 'Escape') {
      openMenu = null;
      e.preventDefault();
    }
  }
</script>

<!-- Back also from the keyboard (Alt+Left, Cmd+[) and the mouse's back button. -->
<svelte:window
  onclick={onWindowClick}
  onkeydown={(e) => {
    onWindowKey(e);
    const back = (e.altKey && e.key === 'ArrowLeft') || (e.metaKey && e.key === '[');
    if (back && !e.defaultPrevented && app.trail.length && !document.querySelector('[role="dialog"], dialog[open]')) {
      e.preventDefault();
      app.back();
    }
  }}
  onmouseup={(e) => {
    if (e.button === 3 && app.trail.length && !document.querySelector('[role="dialog"], dialog[open]')) app.back();
  }}
/>

<!-- Also the window title bar: empty parts move the window, double-click maximizes. -->
<header class="vn-topbar" data-tauri-drag-region>
  <span class="vn-topbar__brand" data-tauri-drag-region><img class="vn-topbar__mark" src={logoUrl} alt="" width="28" height="28" />VNVR</span>
  {#if version}
    <button class="app-version" class:app-version--checking={updates.checking} onclick={openAbout}
      title={t('Version {version}. Check for updates', { version: updates.appVersion })}
      aria-label={t('Version {version}. Check for updates', { version: updates.appVersion })}>{version}</button>
  {/if}
  {#if offered}
    <button class="vn-badge app-rec-badge app-update-chip" onclick={() => (updates.dialogOpen = true)}
      title={t('VNVR {version} is available', { version: offered.version })}>
      <CircleArrowUp size={14} />{t('Update to {version}', { version: versionLabel(offered.version) })}
    </button>
  {/if}
  <span class="vn-topbar__sep"></span>
  {#if app.page === 'live'}
    <span class="vn-topbar__crumb" data-tauri-drag-region>
      {#if app.trail.length}
        <button class="vn-topbar__icon" aria-label={t('Back')} title={t('Back')} onclick={() => app.back()}><ArrowLeft /></button>
      {/if}
      <b data-tauri-drag-region>{t('This computer')}</b>
      <span>· {t('{count, plural, one {# camera} other {# cameras}}', { count: app.cameraCount })}</span>
    </span>
  {:else if app.page === 'settings'}
    <span class="vn-topbar__crumb">
      <button class="vn-topbar__icon" aria-label={t('Back')} title={t('Back')} onclick={() => (app.page = 'live')}><ArrowLeft /></button>
      <span>{t('Settings')}</span><span aria-hidden="true">/</span><b>{tabLabel}</b>
    </span>
  {:else}
    <span class="vn-topbar__crumb" data-tauri-drag-region>
      {#if app.trail.length}
        <button class="vn-topbar__icon" aria-label={t('Back')} title={t('Back')} onclick={() => app.back()}><ArrowLeft /></button>
      {/if}
      <b data-tauri-drag-region>{pageLabel}</b>
    </span>
  {/if}

  <span class="app-spacer" data-tauri-drag-region></span>

  {#if app.page === 'live' && app.devices.length}
    <div class="vn-seg" role="group" aria-label={t('Grid layout')}>
      {#each LAYOUTS as l, i (l)}
        <button aria-pressed={!app.maximized && app.layout === l} title={t('{count} tiles (Alt+{key})', { count: l, key: i + 1 })} onclick={() => app.changeLayout(l)}>{l}</button>
      {/each}
    </div>
    <span class="vn-topbar__sep"></span>
  {/if}

  {#if usagePlace(usageLook.style, innerWidth.current ?? 0).top}<UsageStatus look="top" />{/if}

  {#if app.recording?.enabled && (app.recording.keepAwake || app.recording.paused || app.recording.offline)}
    {@const warn = app.recording.paused || app.recording.offline}
    <!-- Red only while a camera is actually recording here; amber when paused for disk space or when the chosen folder is away. -->
    <button class="vn-badge app-rec-badge" class:vn-badge--danger={!warn} class:vn-badge--warn={warn} onclick={() => app.openSettings('recording')}
      title={app.recording.paused ? t('Paused: the disk is almost full.') : app.recording.offline ? t('The recording folder is not connected. Recordings go to the default folder until it is back.') : t('Recording on this computer. This computer is kept from sleeping while recording.')}>
      <span class="app-rec-badge__dot" class:app-rec-badge__dot--paused={warn}></span>{app.recording.paused ? t('Recording paused') : app.recording.offline ? t('Recording folder away') : t('Recording now')}
    </button>
  {/if}
  {#if app.mock}<span class="vn-badge" title={t('The interface is running on sample devices, without the VNVR service.')}>{t('Demo data')}</span>{/if}
  {#if app.hub?.role === 'hub' && app.hubSessions.length}
    <button class="vn-badge vn-badge--warn app-rec-badge app-viewers-badge" onclick={() => app.openHub('hub')} title={t('Devices viewing this Hub right now')}>
      <User size={13} />{t('Watching: {count}', { count: app.hubSessions.length })}
    </button>
  {/if}
  {#if roleLabel}
    <button class="vn-badge vn-badge--brand app-rec-badge" onclick={() => app.openHub()} title={t('Remote access')}>{roleLabel}</button>
  {/if}

  {#if app.page === 'live' && !app.maximized}
    <button
      class="vn-topbar__icon"
      class:app-topbar__on={app.inspectorOpen}
      aria-label={t('Details panel')}
      title={app.inspectorOpen ? t('Hide details') : t('Show details')}
      aria-pressed={app.inspectorOpen}
      onclick={() => app.setInspectorOpen(!app.inspectorOpen)}
    >
      <PanelRight />
    </button>
  {/if}

  <div class="app-menu-wrap" bind:this={bellWrap}>
    <button
      class="vn-topbar__icon"
      aria-label={notices.unread ? t('{count, plural, one {Notifications, # unread} other {Notifications, # unread}}', { count: notices.unread }) : t('Notifications')}
      title={t('Notifications')}
      aria-haspopup="dialog"
      aria-expanded={notices.open}
      onclick={toggleNotices}
    >
      <Bell />
      {#if notices.unread}<span class="app-bell__count" aria-hidden="true">{unreadLabel}</span>{/if}
    </button>
    {#if notices.open}
      <div class="app-notices" role="dialog" aria-label={t('Notifications')}>
        <div class="app-notices__head">
          <b>{t('Notifications')}</b>
          <span class="app-spacer"></span>
          <button class="vn-btn vn-btn--ghost vn-btn--icon app-notices__action" aria-pressed={notices.sound} aria-label={t('Sound of new notifications')} title={notices.sound ? t('Sound of new notifications: on') : t('Sound of new notifications: off')} onclick={() => notices.setSound(!notices.sound)}>{#if notices.sound}<Volume2 />{:else}<VolumeX />{/if}</button>
          {#if notices.unread}<button class="vn-btn vn-btn--ghost app-notices__action" onclick={() => void notices.markRead()}>{t('Mark all as read')}</button>{/if}
          {#if notices.items.length}<button class="vn-btn vn-btn--ghost app-notices__action" onclick={() => void notices.clear()}>{t('Clear all')}</button>{/if}
        </div>
        {#if notices.items.length}
          <ul class="app-notices__list">
            {#each notices.items as n (n.id)}
              {@const text = noticeText(n)}
              <li>
                <button class="app-notice" class:app-notice--unread={!n.read} onclick={() => notices.follow(n)}>
                  <span class="app-notice__mark app-notice__mark--{n.level}" aria-hidden="true"></span>
                  <span class="app-notice__text">
                    <span class="app-notice__title">{text.title}</span>
                    {#if text.body}<span class="app-notice__body">{text.body}</span>{/if}
                    <span class="app-notice__age">{#if !n.read}<span class="app-visually-hidden">{t('Unread')}. </span>{/if}{noticeAge(n.at, currentLanguage())}</span>
                  </span>
                </button>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="app-notices__empty">{t('No notifications.')}</p>
        {/if}
      </div>
    {/if}
  </div>

  <div class="app-menu-wrap" bind:this={themeWrap}>
    <button
      class="vn-topbar__icon"
      aria-label={t('Theme')}
      title={t('Theme: {name}', { name: themeLabel(app.theme) })}
      aria-haspopup="menu"
      aria-expanded={openMenu === 'theme'}
      onclick={() => toggle('theme')}
    >
      <ThemeIcon />
    </button>
    {#if openMenu === 'theme'}
      <div class="app-menu" role="menu" aria-label={t('Theme')}>
        {#each THEMES as th (th)}
          {@const Icon = THEME_ICONS[th]}
          <button
            role="menuitemradio"
            aria-checked={app.theme === th}
            onclick={() => {
              openMenu = null;
              void app.setTheme(th);
            }}
          >
            <Icon />
            {themeLabel(th)}
            {#if app.theme === th}<Check class="app-menu__check" />{/if}
          </button>
        {/each}
      </div>
    {/if}
  </div>

  <div class="app-menu-wrap" bind:this={langWrap}>
    <button
      class="vn-topbar__icon"
      aria-label={t('Language')}
      title={t('Language')}
      aria-haspopup="menu"
      aria-expanded={openMenu === 'language'}
      onclick={() => toggle('language')}
    >
      <Globe />
    </button>
    {#if openMenu === 'language'}
      <div class="app-menu" role="menu" aria-label={t('Language')}>
        {#each LANGUAGES as l (l.code)}
          <button
            role="menuitemradio"
            aria-checked={app.language === l.code}
            lang={l.code}
            onclick={() => {
              openMenu = null;
              void app.setLanguage(l.code);
            }}
          >
            {l.name}
            {#if app.language === l.code}<Check class="app-menu__check" />{/if}
          </button>
        {/each}
      </div>
    {/if}
  </div>

  <span class="vn-topbar__sep"></span>
  <button
    class="vn-topbar__icon"
    class:app-topbar__on={app.page === 'settings'}
    aria-label={t('Settings')}
    title={t('Settings')}
    aria-current={app.page === 'settings' ? 'page' : undefined}
    onclick={() => app.openSettings(app.settingsTab)}
  >
    <Settings />
  </button>
  <button class="vn-topbar__icon" aria-label={t('Help')} title={t('Help')} aria-haspopup="dialog" onclick={() => (app.helpOpen = true)}>
    <CircleHelp />
  </button>
</header>
