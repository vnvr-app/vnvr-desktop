<script lang="ts">
  import { onMount } from 'svelte';
  import { setLucideProps } from '@lucide/svelte/context';
  import { app } from './lib/app.svelte.ts';
  import { t } from './lib/i18n.svelte.ts';
  import MonitorRoot from './components/MonitorRoot.svelte';
  import { parseMonitor } from './lib/monitor.ts';
  import TopBar from './components/TopBar.svelte';
  import StatsPrompt from './components/StatsPrompt.svelte';
  import NavRail from './components/NavRail.svelte';
  import LaterPage from './components/LaterPage.svelte';
  import ToolsPage from './components/ToolsPage.svelte';
  import SitePage from './components/site/SitePage.svelte';
  import DeviceConfigDialog from './components/DeviceConfigDialog.svelte';
  import HubPage from './components/HubPage.svelte';
  import ModelsPage from './components/ModelsPage.svelte';
  import FlowsPage from './components/flows/FlowsPage.svelte';
  import AIPage from './components/AIPage.svelte';
  import LiveWall from './components/LiveWall.svelte';
  import HomePage from './components/HomePage.svelte';
  import PlaybackPage from './components/PlaybackPage.svelte';
  import EventsPage from './components/EventsPage.svelte';
  import OutagesPage from './components/OutagesPage.svelte';
  import Toaster from './components/Toaster.svelte';
  import PictureZoom from './components/PictureZoom.svelte';
  import SettingsPage from './components/SettingsPage.svelte';
  import AccountPage from './components/AccountPage.svelte';
  import AddDeviceDialog from './components/AddDeviceDialog.svelte';
  import ReceiveHandoverDialog from './components/ReceiveHandoverDialog.svelte';
  import EditDeviceDialog from './components/EditDeviceDialog.svelte';
  import ExportDeviceDialog from './components/ExportDeviceDialog.svelte';
  import CountAdjustDialog from './components/CountAdjustDialog.svelte';
  import GroupDialog from './components/GroupDialog.svelte';
  import DeviceEventsDialog from './components/DeviceEventsDialog.svelte';
  import ChannelsDialog from './components/ChannelsDialog.svelte';
  import SetupWizard from './components/SetupWizard.svelte';
  import ReportDialog from './components/ReportDialog.svelte';
  import HelpDialog from './components/HelpDialog.svelte';
  import NoDevices from './components/NoDevices.svelte';
  import History from '@lucide/svelte/icons/history';
  import Bell from '@lucide/svelte/icons/bell';
  import UpdateDialog from './components/UpdateDialog.svelte';
  import { updates } from './lib/updates.svelte.ts';
  import { notices } from './lib/notices.svelte.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import WindowControls from './components/WindowControls.svelte';
  import ConfirmPasswordDialog from './components/web/ConfirmPasswordDialog.svelte';
  import { isWeb } from './core/platform.ts';
  import './lib/web-confirm.svelte.ts';
  import { chrome } from './lib/window-chrome.svelte.ts';

  // Lucide at 16px, 1.75 stroke, as the design system asks.
  setLucideProps({ size: 16, strokeWidth: 1.75, class: 'vn-ico' });

  // The second-screen window loads the same page with a target in its address.
  const monitor = parseMonitor(location.search);

  onMount(() => {
    if (monitor) return;
    void chrome.init();
    // Updates start once the language is loaded, for their messages.
    void app.init().then(() => updates.init());
  });

  // The notification center follows the core, also after "Try again".
  $effect(() => {
    if (!monitor && app.ready && app.core) notices.init(app.core);
  });
</script>

{#if monitor}
  <MonitorRoot initial={monitor} />
{:else}
<!-- Before the top bar exists (boot) and over the setup wizard, this strip moves the window. -->
{#if chrome.kind !== 'none' && (!app.ready || app.setupOpen)}<div class="app-dragstrip" data-tauri-drag-region></div>{/if}
<WindowControls />

{#if !app.ready}
  <div class="app-boot" role="status"><LoaderCircle class="app-spin" />{t('Connecting…')}</div>
{:else}
  <TopBar />
  {#if app.coreError}
    <div class="app-alert">
      <div class="vn-banner vn-banner--danger" role="alert">
        <TriangleAlert />
        <div><b>{t('The VNVR service is not answering.')}</b> {app.coreError}</div>
        <button class="vn-btn" onclick={() => app.retry()}>{t('Try again')}</button>
      </div>
    </div>
  {/if}
  {#if app.stats?.available && !app.stats.asked && !app.setupOpen}
    <StatsPrompt />
  {/if}
  <div class="app-body">
    <NavRail />
    <main class="app-main">
      {#if app.page === 'home'}
        <HomePage />
      {:else if app.page === 'live'}
        <LiveWall />
      {:else if app.page === 'playback' && !app.devices.length}
        <NoDevices icon={History} title={t('Nothing to play back yet')} text={t('Playback finds the recordings kept by your recorders, and by this computer if it records. Add a recorder first.')} />
      {:else if app.page === 'playback'}
        <PlaybackPage />
      {:else if app.page === 'events' && !app.devices.length}
        <NoDevices icon={Bell} title={t('No events yet')} text={t('Motion, people and vehicles detected by your cameras, or by VNVR on this computer, are listed here. Add a device first.')} />
      {:else if app.page === 'events'}
        {#if app.eventsTab === 'outages'}<OutagesPage />{:else}<EventsPage />{/if}
      {:else if app.page === 'ai'}
        <AIPage />
      {:else if app.page === 'scenarios'}
        <FlowsPage />
      {:else if app.page === 'models'}
        <ModelsPage />
      {:else if app.page === 'hub'}
        <HubPage />
      {:else if app.page === 'tools'}
        <ToolsPage />
      {:else if app.page === 'site'}
        <SitePage />
      {:else if app.page === 'settings'}
        <SettingsPage />
      {:else if app.page === 'account'}
        <AccountPage />
      {:else}
        <LaterPage />
      {/if}
    </main>
  </div>
  {#if app.setupOpen}<SetupWizard />{/if}
  <HelpDialog />
  <ReportDialog />
  <AddDeviceDialog />
  {#if app.receiveOpen}<ReceiveHandoverDialog />{/if}
  <DeviceConfigDialog />
  <EditDeviceDialog />
  {#if app.exportDeviceId}<ExportDeviceDialog id={app.exportDeviceId} />{/if}
  {#if app.countAdjust}<CountAdjustDialog {...app.countAdjust} />{/if}
  <GroupDialog />
  <ChannelsDialog />
  <DeviceEventsDialog />
  <UpdateDialog />
  {#if isWeb}<ConfirmPasswordDialog />{/if}
  <Toaster />
  <PictureZoom />
{/if}
{/if}
