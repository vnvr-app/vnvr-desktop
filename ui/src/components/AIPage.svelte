<script lang="ts">
  // AI page: where VNVR's own detection runs and how
  // well, which cameras it watches, which detector it uses, and what it found.
  // The right panel keeps its quick switch for one camera; both use the same RPCs.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { keyOf } from '../lib/wall.ts';
  import { loadThumb } from '../lib/thumbs.ts';
  import { aiErrorText, aiStateLabel, aiStateTone, providerLabel } from '../lib/ai-text.ts';
  import {
    channelIndex, channelKey, deviceSwitches, enabledCount, formatBytes, overRecommended,
  } from '../lib/ai.ts';
  import { RpcError, type AIFeature, type AIChannelState, type AIChannelSwitch, type AIStatus, type Channel, type Device } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import AIDashboard from './AIDashboard.svelte';
  import MonitoringMode from './MonitoringMode.svelte';
  import ModuleSwitches from './ModuleSwitches.svelte';
  import { keepScroll } from '../lib/keep-scroll.ts';
  import AIDetectors from './AIDetectors.svelte';
  import AICounting from './AICounting.svelte';
  import AIViolations from './AIViolations.svelte';
  import AILab from './AILab.svelte';
  import { isWeb } from '../core/platform.ts';
  import AIGates from './AIGates.svelte';
  import AIPeople from './AIPeople.svelte';
  import TabMenu, { type MenuTab } from './TabMenu.svelte';
  import UserCheck from '@lucide/svelte/icons/user-check';
  import Users from '@lucide/svelte/icons/users';
  import History from '@lucide/svelte/icons/history';
  import LayoutDashboard from '@lucide/svelte/icons/layout-dashboard';
  import ChartColumn from '@lucide/svelte/icons/chart-column';
  import ShieldAlert from '@lucide/svelte/icons/shield-alert';
  import FileVideo from '@lucide/svelte/icons/file-video';
  import Cpu from '@lucide/svelte/icons/cpu';
  import RectangleHorizontal from '@lucide/svelte/icons/rectangle-horizontal';
  import type { AICamTab, AIPeopleTab, AITab, AIVehicleTab } from '../lib/app.svelte.ts';
  import CarFront from '@lucide/svelte/icons/car-front';
  import Link from '@lucide/svelte/icons/link';
  import Warehouse from '@lucide/svelte/icons/warehouse';
  import CirclePause from '@lucide/svelte/icons/circle-pause';
  import CirclePlay from '@lucide/svelte/icons/circle-play';
  import ScanEye from '@lucide/svelte/icons/scan-eye';
  import Server from '@lucide/svelte/icons/server';
  import VideoOff from '@lucide/svelte/icons/video-off';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Trash from '@lucide/svelte/icons/trash';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import BellRing from '@lucide/svelte/icons/bell-ring';
  import AIChannelDialog from './AIChannelDialog.svelte';
  import NotifyMissing from './NotifyMissing.svelte';
  import { alerts } from '../lib/alert-rules.ts';
  import type { StoredAlertRule } from '../core/index.ts';

  // One area a tab: overview, cameras, counting,
  // violations, the vehicle log, video analysis and detectors.
  let gateSummary = $state<{ gates: number; inside: number; problems: number } | null>(null);
  $effect(() => {
    const core = app.core;
    if (!core) return;
    const load = () =>
      core.gates().then(
        (r) => (gateSummary = { gates: r.gates.length, inside: r.gates.reduce((n, g) => n + g.status.inside, 0), problems: r.gates.reduce((n, g) => n + g.problems.length, 0) }),
        () => (gateSummary = null),
      );
    untrack(load);
    return core.onGates(load);
  });

  const TABS: { id: AITab; label: () => string; icon: typeof ScanEye; badge?: () => string }[] = [
    { id: 'overview', label: () => t('Overview'), icon: LayoutDashboard },
    { id: 'cameras', label: () => t('Cameras'), icon: Server },
    { id: 'vehicles', label: () => t('Vehicle management'), icon: CarFront },
    { id: 'people', label: () => t('People'), icon: Users, badge: () => (peopleReview ? `${peopleReview}` : '') },
    { id: 'models', label: () => t('AI models'), icon: Cpu },
  ];
  /** Sightings waiting for the user's answer. */
  let peopleReview = $state(0);
  $effect(() => {
    const core = app.core;
    if (!core) return;
    const load = () => core.peopleSeen({ review: true, limit: 1 }).then((r) => (peopleReview = r.review), () => (peopleReview = 0));
    untrack(load);
    return core.onPeople(load);
  });
  const PEOPLE_TABS: { id: AIPeopleTab; label: () => string; icon: typeof ScanEye; badge?: () => string }[] = [
    { id: 'people', label: () => t('Enrolment'), icon: Users },
    { id: 'review', label: () => t('To confirm'), icon: UserCheck, badge: () => (peopleReview ? `${peopleReview}` : '') },
    { id: 'history', label: () => t('History'), icon: History },
    { id: 'cameras', label: () => t('Choose cameras'), icon: Server },
  ];
  const ALL_CAM_TABS: { id: AICamTab; label: () => string; icon: typeof ScanEye }[] = [
    { id: 'cameras', label: () => t('Cameras'), icon: Server },
    { id: 'remote', label: () => t('Remote'), icon: Link },
    { id: 'local', label: () => t('Local video'), icon: FileVideo },
  ];
  // A browser cannot hand the server a video file of this computer.
  const CAM_TABS = ALL_CAM_TABS.filter((x) => !isWeb || x.id !== 'local');
  const VEHICLE_TABS: { id: AIVehicleTab; label: () => string; icon: typeof ScanEye; badge?: () => string }[] = [
    { id: 'counting', label: () => t('Vehicle counting'), icon: ChartColumn },
    { id: 'rules', label: () => t('Violations'), icon: ShieldAlert },
    { id: 'history', label: () => t('Vehicle history'), icon: Warehouse, badge: () => (gateSummary?.gates ? `${gateSummary.inside}` : '') },
  ];
  const MENU: MenuTab[] = TABS.map((x) => ({ ...x, subs: x.id === 'cameras' ? CAM_TABS : x.id === 'vehicles' ? VEHICLE_TABS : x.id === 'people' ? PEOPLE_TABS : undefined }));
  const subTab = $derived(app.aiTab === 'cameras' ? app.aiCamTab : app.aiTab === 'vehicles' ? app.aiVehicleTab : app.aiPeopleTab);
  function setSub(id: string) {
    if (app.aiTab === 'cameras') app.aiCamTab = id as AICamTab;
    else if (app.aiTab === 'vehicles') app.aiVehicleTab = id as AIVehicleTab;
    else app.aiPeopleTab = id as AIPeopleTab;
  }

  // Pause every camera at once; the settings stay.
  let pauseAsk = $state(false);
  let pausing = $state(false);
  async function setPaused(paused: boolean) {
    if (!app.core) return;
    pausing = true;
    actionError = '';
    try {
      status = await app.core.aiPause(paused);
      pauseAsk = false;
    } catch (e) {
      actionError = aiErrorText(e);
    } finally {
      pausing = false;
    }
  }
  type FeatureId = AIFeature['id'];
  const goCams = () => ((app.aiTab = 'cameras'), (app.aiCamTab = 'cameras'));
  const goVehicles = (v: AIVehicleTab) => () => ((app.aiTab = 'vehicles'), (app.aiVehicleTab = v));
  const FEATURES: { id: FeatureId; go: () => void; icon: typeof ScanEye; hint: () => string }[] = [
    { id: 'detect', go: goCams, icon: ScanEye, hint: () => t('People and vehicles on the cameras with AI on.') },
    { id: 'count', go: goVehicles('counting'), icon: ChartColumn, hint: () => t('Cameras with a counting line.') },
    { id: 'rules', go: goVehicles('rules'), icon: ShieldAlert, hint: () => t('Cameras with rules: crossing, loitering, parked, crowd.') },
    { id: 'plates', go: goCams, icon: RectangleHorizontal, hint: () => t('Cameras that read licence plates.') },
    { id: 'gates', go: goVehicles('history'), icon: Warehouse, hint: () => t('Gates and car parks logging vehicles in and out.') },
    { id: 'people', go: () => ((app.aiTab = 'people'), (app.aiPeopleTab = 'cameras')), icon: UserCheck, hint: () => t('Cameras that recognise the people you added.') },
  ];
  function featureLabel(id: FeatureId): string {
    switch (id) {
      case 'detect':
        return t('Detection');
      case 'count':
        return t('Vehicle counting');
      case 'rules':
        return t('Rules');
      case 'plates':
        return t('Plates');
      case 'people':
        return t('Known people');
      default:
        return t('Vehicle log');
    }
  }
  /** The whole kind of monitoring behind a feature card is switched off. */
  function switchedOff(id: FeatureId): boolean {
    const off = status?.off ?? [];
    if (id === 'detect') return off.includes('person') && off.includes('vehicle');
    if (id === 'plates') return false;
    return off.includes(id === 'gates' ? 'visits' : id);
  }
  type Tone = 'ok' | 'warn' | 'off';
  function featureTone(f: AIFeature): Tone {
    if (!f.cameras || status?.paused || switchedOff(f.id)) return 'off';
    return f.problems || f.running < f.cameras ? 'warn' : 'ok';
  }
  function featureState(f: AIFeature, tone: Tone): string {
    if (switchedOff(f.id)) return t('Off');
    if (!f.cameras) return t('Not in use');
    if (status?.paused) return t('Paused');
    if (tone === 'ok') return t('Running');
    const n = f.cameras - f.running;
    return f.id === 'gates' ? t('{n} need attention', { n }) : t('{n} not running', { n });
  }

  // P2: per-camera AI settings (kinds, sensitivity, zones) and alert rules.
  let rules = $state<StoredAlertRule[]>([]);
  let configuring = $state<{ deviceId: string; channel: number } | null>(null);
  $effect(() => {
    const c = app.aiConfigure;
    if (!c) return;
    app.aiConfigure = null;
    configuring = c;
  });
  function loadRules() {
    app.core?.alertRules().then((r) => (rules = r), () => {});
  }
  $effect(() => {
    if (app.core) untrack(loadRules);
  });

  let status = $state<AIStatus | null>(null);
  let unsupported = $state(false);
  let loadError = $state('');
  let actionError = $state('');

  async function loadStatus() {
    const core = app.core;
    if (!core) return;
    try {
      status = await core.aiStatus();
      loadError = '';
    } catch (e) {
      if (RpcError.from(e).code === -32601) unsupported = true;
      else loadError = aiErrorText(e);
    }
  }

  $effect(() => {
    const core = app.core;
    if (!core) return;
    untrack(() => void loadStatus());
    const offStatus = core.onAIStatus((s) => (status = s));
    const offDl = core.onAIDownload((p) => {
      if (status) status = { ...status, download: p };
      if (p.state === 'done') void loadStatus();
    });
    // fps and detect times change all the time; the core only pushes state changes.
    const id = setInterval(() => {
      if (enabledCount(status) > 0 && !document.hidden) void loadStatus();
    }, 5000);
    return () => {
      offStatus();
      offDl();
      clearInterval(id);
    };
  });

  const on = $derived(enabledCount(status));
  const idx = $derived(channelIndex(status));
  const over = $derived(overRecommended(status));
  const filesPresent = $derived(!!status && status.state !== 'missing' && status.state !== 'downloading');

  /** The status card goes first only while something needs the user. */
  const attention = $derived(!!status && (over || status.state === 'failed' || status.state === 'missing' || status.state === 'downloading'));

  // ---- Cameras ----

  const devices = $derived(app.devices.filter((d) => !d.remote));
  const total = $derived(devices.reduce((n, d) => n + d.channels.length, 0));
  let deviceFilter = $state('');
  const shown = $derived(deviceFilter ? devices.filter((d) => d.id === deviceFilter) : devices);
  $effect(() => {
    if (deviceFilter && !devices.some((d) => d.id === deviceFilter)) untrack(() => (deviceFilter = ''));
  });

  let busy = $state<Record<string, boolean>>({});
  let confirm = $state<{ device: Device; on: boolean; items: AIChannelSwitch[] } | null>(null);
  let applying = $state(false);

  async function apply(items: AIChannelSwitch[]): Promise<boolean> {
    if (!app.core || !items.length) return false;
    for (const i of items) busy[channelKey(i.deviceId, i.channel)] = true;
    actionError = '';
    try {
      status = await app.core.aiSetMany(items);
      return true;
    } catch (e) {
      actionError = aiErrorText(e);
      return false;
    } finally {
      for (const i of items) busy[channelKey(i.deviceId, i.channel)] = false;
    }
  }

  function askAll(d: Device, turnOn: boolean) {
    const items = deviceSwitches(d, turnOn, status);
    if (items.length) confirm = { device: d, on: turnOn, items };
  }

  async function confirmAll() {
    if (!confirm) return;
    applying = true;
    const ok = await apply(confirm.items);
    applying = false;
    if (ok) confirm = null;
  }

  /** Cameras with AI on, for the Counting overview. */
  const aiCameras = $derived(
    devices.flatMap((d) => d.channels.filter((c) => idx.get(channelKey(d.id, c.index))?.enabled).map((c) => ({ deviceId: d.id, channel: c.index, name: c.name }))),
  );

  const thumbs = $derived(Object.fromEntries(devices.flatMap((d) => d.channels.map((c) => [keyOf(d.id, c.index), loadThumb(keyOf(d.id, c.index))]))));

  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit' }));
  const dayTimeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }));
  function when(iso: string): string {
    const at = new Date(iso);
    return at.toDateString() === new Date().toDateString() ? timeFmt.format(at) : dayTimeFmt.format(at);
  }

  /** The status line of one camera row, and its tone. */
  function camState(c: Channel, s: AIChannelState | undefined): { text: string; tone: '' | 'ok' | 'warn' | 'danger' } {
    if (!s?.enabled) return { text: t('Off'), tone: '' };
    if (s.error) return { text: t(s.error), tone: 'danger' };
    if (!c.online) return { text: t('Signal lost'), tone: 'warn' };
    if (s.running) {
      const parts = [];
      if (s.fps !== undefined) parts.push(t('{fps} fps', { fps: s.fps.toFixed(1) }));
      if (s.detectMs !== undefined) parts.push(t('{ms} ms per frame', { ms: Math.round(s.detectMs) }));
      return { text: parts.join(' · ') || t('Running'), tone: 'ok' };
    }
    switch (status?.state) {
      case 'downloading':
      case 'missing':
        return { text: t('Waiting for the AI files'), tone: '' };
      case 'starting':
        return { text: t('Starting…'), tone: '' };
      case 'failed':
        return { text: t('Stopped'), tone: 'danger' };
      default:
        return { text: t('Waiting…'), tone: '' };
    }
  }

  // ---- Status card ----

  let removeFilesOpen = $state(false);
  let removingFiles = $state(false);

  async function retry() {
    if (!app.core || !status) return;
    actionError = '';
    try {
      if (status.download?.state === 'failed') await app.core.downloadAI();
      else status = await app.core.aiSelectDetector(status.detector.id); // restarts the detector
    } catch (e) {
      actionError = aiErrorText(e);
    }
  }

  async function removeFiles() {
    if (!app.core) return;
    removingFiles = true;
    actionError = '';
    try {
      status = await app.core.aiRemoveFiles();
      removeFilesOpen = false;
    } catch (e) {
      actionError = aiErrorText(e);
      removeFilesOpen = false;
    } finally {
      removingFiles = false;
    }
  }

  const hostOf = (url: string) => {
    try {
      return new URL(url).host;
    } catch {
      return url;
    }
  };

  const mb = (n: number) => (n / 1e6).toFixed(n >= 1e7 ? 0 : 1);

  function play(e: { deviceId: string; channel: number; start: string }) {
    // A few seconds early, so the start of the detection is on screen.
    app.openPlayback(keyOf(e.deviceId, e.channel), Date.parse(e.start) - 5000);
  }
</script>

{#snippet summary()}
  {#if status}
          <section class="vn-card app-ai-sum">
            <dl class="app-ai-sum__facts">
              <div><dt>{t('Cameras with AI on')}</dt><dd><b class="app-ai-sum__num">{on}</b> / {total}</dd>
                <dd class="app-ai-small">{t('This computer handles about {max} at once', { max: status.recommendedMax })}</dd></div>
              <div><dt>{t('AI model')}</dt><dd>{status.detector.name}{status.detector.version ? ` ${status.detector.version}` : ''}</dd></div>
              <div><dt>{t('Runs on')}</dt><dd>{status.detector.url ? hostOf(status.detector.url) : status.provider ? providerLabel(status.provider) : '—'}</dd></div>
            </dl>
            <p class="app-ai-small app-ai-private"><ShieldCheck />{status.detector.kind === 'http' ? t('Frames go only to the plugin on your local network. Pictures stay on this computer.') : t('Video and pictures are processed on this computer and never sent elsewhere.')}</p>
            {#if status.download?.state === 'downloading'}
              {@const d = status.download}
              <div class="app-ai-dl" role="status">
                <div class="app-ai-dl__row">
                  <span>{t('Downloading AI files…')}</span>
                  <span class="app-ai-dl__num">{d.total ? t('{done} of {total} MB', { done: mb(d.received), total: mb(d.total) }) : ''}</span>
                </div>
                <div class="app-ai-dl__bar"><div style:width={`${d.total ? Math.min(100, (d.received / d.total) * 100) : 4}%`}></div></div>
              </div>
            {:else if status.state === 'missing'}
              <p class="app-ai-small">{t('The first time, about 60 MB of AI files are downloaded.')}</p>
            {/if}

            {#if over}
              <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert />
                <div>{t('{on} cameras are on; this computer is expected to handle about {max}. Detection may slow down or skip frames.', { on, max: status.recommendedMax })}</div></div>
            {/if}

            {#if status.state === 'failed'}
              <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert />
                <div><b>{status.download?.state === 'failed' ? t('The AI files could not be downloaded. Check the internet connection.') : t('AI detection stopped.')}</b>
                  {#if status.error && status.download?.state !== 'failed'} {t(status.error)}{/if}</div>
                <button class="vn-btn vn-btn--soft" onclick={() => void retry()}>{t('Try again')}</button>
              </div>
            {/if}

          </section>
  {/if}
{/snippet}

<div class="app-scroll" use:keepScroll>
  <div class="app-page app-ai">
    <div class="app-ai-top">
      <h1 class="vn-text-title-lg">{t('Monitoring')}</h1>
      {#if status}
        <span class="vn-badge {aiStateTone[status.state] ? `vn-badge--${aiStateTone[status.state]}` : ''}">
          {#if status.state === 'starting' || status.state === 'downloading'}<LoaderCircle class="app-spin app-badge__spin" />{:else}<span class="vn-badge__dot"></span>{/if}
          {aiStateLabel(status.state)}
        </span>
      {/if}
      <span class="app-spacer"></span>
      {#if status?.paused}
        <button class="vn-btn vn-btn--primary" disabled={pausing} onclick={() => void setPaused(false)}><CirclePlay />{t('Resume monitoring')}</button>
      {:else if status && on > 0}
        <button class="vn-btn vn-btn--soft" disabled={pausing} title={t('Stops all monitoring on every camera; the settings stay')} onclick={() => (pauseAsk = true)}><CirclePause />{t('Pause monitoring')}</button>
      {/if}
    </div>

    {#if unsupported}
      <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{t('This VNVR service is too old for the Monitoring page. Update VNVR on this computer.')}</div></div>
    {:else}
      <TabMenu label={t('Monitoring')} tabs={MENU} value={app.aiTab} sub={subTab} prefix="ai-tab" panel="ai-panel" onselect={(id) => (app.aiTab = id as AITab)} onsub={setSub} />
      {#if status?.paused}
        <div class="vn-banner vn-banner--warn" role="status"><CirclePause />
          <div><b>{t('Monitoring is paused on every camera.')}</b> {t('Nothing is detected, counted or logged until you resume. The settings are kept, also after a restart.')}</div></div>
      {/if}
      {#if actionError}<div class="vn-banner vn-banner--danger" role="alert"><div>{actionError}</div></div>{/if}

      <div id="ai-panel" role="tabpanel" aria-labelledby="ai-tab-{app.aiTab}" class="app-ai-panel-body">
      {#if app.aiTab === 'overview'}
        {#if loadError}
          <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div><b>{t('Could not read the AI status.')}</b> {loadError}</div>
            <button class="vn-btn vn-btn--soft" onclick={() => void loadStatus()}>{t('Try again')}</button></div>
        {:else if !status}
          <div class="app-ai-loading" role="status"><LoaderCircle class="app-spin" />{t('Loading…')}</div>
        {:else}
          {#if attention}{@render summary()}{/if}
          {#if status}<MonitoringMode {status} onstatus={(s) => (status = s)} />{/if}
          <section class="vn-section">
            <div class="vn-section__head"><ScanEye class="vn-ico--lg" /><h2>{t('Features')}</h2></div>
            <ul class="app-ai-feats">
              {#each FEATURES as fd (fd.id)}
                {@const f = status.features?.find((x) => x.id === fd.id) ?? { id: fd.id, cameras: 0, running: 0 }}
                {@const tone = featureTone(f)}
                <li>
                  <button class="vn-card app-ai-feat" title={fd.hint()} onclick={fd.go}>
                    <span class="app-ai-feat__head"><fd.icon class="app-ai-feat__ico" /><b>{featureLabel(fd.id)}</b></span>
                    <span class="app-ai-feat__num">{f.running}<span class="app-ai-feat__of"> / {f.cameras}</span></span>
                    <span class="app-ai-feat__state app-ai-feat__state--{tone}"><span class="app-ai-feat__dot"></span>{featureState(f, tone)}</span>
                    <span class="app-ai-small">{fd.hint()}</span>
                  </button>
                </li>
              {/each}
            </ul>
          </section>
          {#if status}<AIDashboard cameras={aiCameras} off={status.off ?? []} />{/if}

          {#if !attention}{@render summary()}{/if}
        {/if}
      {:else if app.aiTab === 'cameras'}
        {#if app.aiCamTab === 'remote' || app.aiCamTab === 'local'}
          <AILab source={app.aiCamTab} onswitch={(to) => (app.aiCamTab = to)} />
        {:else}
      <!-- Cameras -->
      <section class="vn-section">
        {#if devices.length > 1}
        <div class="vn-section__head">
          <span class="app-spacer"></span>
            <select class="vn-input app-ai-select" aria-label={t('Recorder')} bind:value={deviceFilter}>
              <option value="">{t('All recorders')}</option>
              {#each devices as d (d.id)}<option value={d.id}>{d.name}</option>{/each}
            </select>
        </div>
        {/if}
        {#if !devices.length}
          <div class="vn-card"><p class="app-ai-small">{t('Add a recorder or camera first.')}</p></div>
        {/if}
        {#if devices.some((d) => d.channels.some((c) => alerts(rules, d.id, c.index, 'ai')))}<NotifyMissing />{/if}
        {#each shown as d (d.id)}
          {@const dOn = d.channels.filter((c) => idx.get(channelKey(d.id, c.index))?.enabled).length}
          <div class="vn-card app-ai-card">
            <div class="app-ai-dev">
              <b>{d.name}</b>
              <span class="app-ai-muted">{t('{on} of {total} on', { on: dOn, total: d.channels.length })}</span>
              <span class="app-spacer"></span>
              {#if d.channels.length > 1 && status}
                <button class="vn-btn vn-btn--soft" disabled={!deviceSwitches(d, true, status).length} onclick={() => askAll(d, true)}>{t('Turn on for the whole recorder')}</button>
                <button class="vn-btn vn-btn--ghost" disabled={!dOn} onclick={() => askAll(d, false)}>{t('Turn all off')}</button>
              {/if}
            </div>
            <ul class="app-ai-cams">
              {#each d.channels as c (c.index)}
                {@const k = channelKey(d.id, c.index)}
                {@const s = idx.get(k)}
                {@const st = camState(c, s)}
                {@const th = thumbs[keyOf(d.id, c.index)]}
                <li class="app-ai-cam">
                  <span class="app-ai-cam__thumb">
                    {#if !c.online}<VideoOff />{:else if th}<img src={th.url} alt="" />{:else}<ImageOff />{/if}
                  </span>
                  <span class="app-ai-cam__name"><b title={c.name}>{c.name}</b><span class="vn-mono">CH{String(c.index).padStart(2, '0')}</span></span>
                  <span class="app-ai-cam__state app-ai-cam__state--{st.tone || 'none'}">
                    <span>{st.text}</span>
                    {#if s?.enabled && s.lastAt}<span class="app-ai-muted">{t('Last detection {time}', { time: when(s.lastAt) })}</span>{/if}
                  </span>
                  <span class="app-ai-cam__tools">
                    {#if alerts(rules, d.id, c.index, 'ai')}<span class="app-ai-cam__bell" title={t('Sends AI alerts')}><BellRing /><span class="app-visually-hidden">{t('Sends AI alerts')}</span></span>{/if}
                    <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('AI settings for {name}', { name: c.name })} title={t('Kinds, sensitivity, zones and alerts')}
                      onclick={() => (configuring = { deviceId: d.id, channel: c.index })}><SlidersHorizontal /></button>
                  </span>
                  <label class="vn-switch" title={s?.enabled ? t('Turn AI off for {name}', { name: c.name }) : t('Turn AI on for {name}', { name: c.name })}>
                    <input type="checkbox" aria-label={t('AI detection for {name}', { name: c.name })} checked={!!s?.enabled} disabled={!status || busy[k]}
                      onchange={(e) => void apply([{ deviceId: d.id, channel: c.index, enabled: e.currentTarget.checked }])} />
                    <span class="vn-switch__track"></span>
                  </label>
                </li>
              {/each}
            </ul>
          </div>
        {/each}
      </section>
        {/if}
      {:else if app.aiTab === 'people'}
        {#if status}<ModuleSwitches modules={['people', 'person']} {status} onstatus={(s) => (status = s)} />{/if}
        <AIPeople {status} />
      {:else if app.aiTab === 'vehicles'}
        {#if status}<ModuleSwitches modules={['visits', 'count', 'rules', 'vehicle']} {status} onstatus={(s) => (status = s)} />{/if}
        {#if app.aiVehicleTab === 'counting'}
          <AICounting cameras={aiCameras} onconfigure={(deviceId, channel) => (configuring = { deviceId, channel })} />
        {:else if app.aiVehicleTab === 'rules'}
          <AIViolations onplay={(v) => play({ deviceId: v.deviceId, channel: v.channel, start: v.at })} />
        {:else}
          <AIGates {status} onconfigure={(deviceId, channel) => (configuring = { deviceId, channel })} />
        {/if}
      {:else}
        <AIDetectors active={status?.detector.id} onstatus={(s) => (status = s)} />
        {#if status && filesPresent && status.detector.kind === 'builtin'}
          <section class="vn-card app-ai-files">
            <div><b>{t('AI files on this computer')}</b>
              <p class="app-ai-small">{on > 0 ? t('Turn AI off on every camera to remove the AI files.') : t('They are downloaded again the next time AI is turned on.')}</p></div>
            <button class="vn-btn vn-btn--ghost" disabled={on > 0} onclick={() => (removeFilesOpen = true)}><Trash />{t('Remove AI files')}</button>
          </section>
        {/if}
      {/if}
      </div>
    {/if}
  </div>
</div>

<Dialog open={!!confirm} size="sm" title={confirm?.on ? t('Turn on AI for {name}?', { name: confirm?.device.name ?? '' }) : t('Turn off AI for {name}?', { name: confirm?.device.name ?? '' })} onclose={() => (confirm = null)}>
  {#if confirm?.on}
    <p>{t('{count, plural, one {# more camera is} other {# more cameras are}} analysed on this computer.', { count: confirm.items.length })}</p>
    {#if status && on + confirm.items.length > status.recommendedMax}
      <div class="vn-banner vn-banner--warn"><TriangleAlert /><div>{t('That makes {count} cameras; about {max} are recommended here. Detection may slow down or skip frames.', { count: on + confirm.items.length, max: status.recommendedMax })}</div></div>
    {/if}
    {#if status?.state === 'missing'}<p>{t('The first time, about 60 MB of AI files are downloaded.')}</p>{/if}
  {:else if confirm}
    <p>{t('Detection stops on {count, plural, one {# camera} other {# cameras}}. Past detections and their pictures are kept.', { count: confirm.items.length })}</p>
  {/if}
  {#if actionError && confirm}<div class="vn-banner vn-banner--danger" role="alert"><div>{actionError}</div></div>{/if}
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (confirm = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={applying} onclick={() => void confirmAll()}>
      {#if applying}<LoaderCircle class="app-spin" />{/if}{confirm?.on ? t('Turn on') : t('Turn off')}
    </button>
  {/snippet}
</Dialog>

{#if configuring}
  <AIChannelDialog open deviceId={configuring.deviceId} channel={configuring.channel} onclose={() => { configuring = null; loadRules(); }} onsaved={() => void loadStatus()} />
{/if}

<Dialog open={removeFilesOpen} size="sm" title={t('Remove the AI files?')} onclose={() => (removeFilesOpen = false)}>
  <p>{status?.detector.bytes ? t('This frees about {size}. They are downloaded again the next time AI is turned on.', { size: formatBytes(status.detector.bytes) }) : t('They are downloaded again the next time AI is turned on.')}</p>
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (removeFilesOpen = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger" disabled={removingFiles} onclick={() => void removeFiles()}>{t('Remove')}</button>
  {/snippet}
</Dialog>

<Dialog open={pauseAsk} size="sm" title={t('Pause monitoring on every camera?')} onclose={() => (pauseAsk = false)}>
  <div class="app-ai-dlg">
    <p>{t('{n} cameras stop analysing until you resume:', { n: on })}</p>
    <ul>
      {#each (status?.features ?? []).filter((f) => f.cameras > 0) as f (f.id)}<li><b>{featureLabel(f.id)}</b>: {f.id === 'gates' ? t('{n} gates stop logging vehicles', { n: f.cameras }) : t('{n} cameras', { n: f.cameras })}</li>{/each}
    </ul>
    <p class="app-ai-small">{t('No alert, count, plate or visit is recorded while paused; vehicles passing then are not in the log. The settings of every camera are kept, also after a restart. Recording is not affected. The change is written to the audit log.')}</p>
  </div>
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (pauseAsk = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={pausing} onclick={() => void setPaused(true)}><CirclePause />{t('Pause monitoring')}</button>
  {/snippet}
</Dialog>

<style>
  .app-ai-top { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .app-ai-top h1 { margin: 0; }
  .app-ai-panel-body { display: flex; flex-direction: column; gap: var(--space-6); }
  .app-ai-sum { display: flex; flex-direction: column; gap: var(--space-4); }
  .app-ai-sum__facts { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: var(--space-4); margin: 0; }
  .app-ai-sum__facts dt { font-size: 12px; color: var(--ink-muted); margin-bottom: 4px; }
  .app-ai-sum__facts dd { margin: 0; font-size: 15px; overflow-wrap: anywhere; }
  .app-ai-sum__facts dd.app-ai-small { font-size: 12px; margin-top: 2px; }
  .app-ai-sum__num { font-size: 24px; }
  .app-ai-feats { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fit, minmax(128px, 1fr)); gap: var(--space-2); }
  .app-ai-feat { width: 100%; height: 100%; padding: var(--space-3); display: flex; flex-direction: column; gap: 4px; text-align: left; font: inherit; color: inherit; cursor: pointer; border: 0; }
  .app-ai-feat:hover { box-shadow: inset 0 0 0 1px var(--brand); }
  .app-ai-feat__head { display: flex; align-items: flex-start; gap: var(--space-2); line-height: 20px; }
  .app-ai-feat__head :global(.app-ai-feat__ico) { width: 18px; height: 18px; margin-top: 1px; flex: none; color: var(--ink-muted); }
  .app-ai-feat__num { font-size: 18px; font-weight: 700; font-variant-numeric: tabular-nums; }
  .app-ai-feat__of { font-size: 13px; font-weight: 500; color: var(--ink-muted); }
  .app-ai-feat__state { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; font-weight: 500; }
  .app-ai-feat__dot { width: 8px; height: 8px; border-radius: 50%; background: var(--ink-subtle); flex: none; }
  .app-ai-feat__state--ok { color: var(--ok); }
  .app-ai-feat__state--ok .app-ai-feat__dot { background: var(--ok); }
  .app-ai-feat__state--warn { color: var(--warn); }
  .app-ai-feat__state--warn .app-ai-feat__dot { background: var(--warn); }
  .app-ai-feat__state--off { color: var(--ink-muted); }
  /* On a narrow or low window the explanation makes way; it stays as a tooltip. */
  @media (max-width: 1280px), (max-height: 820px) { .app-ai-feat .app-ai-small { display: none; } }
  .app-ai-files { display: flex; flex-direction: row; text-align: left; align-items: center; gap: var(--space-4); justify-content: space-between; flex-wrap: wrap; }
  .app-ai-files p { margin: 4px 0 0; }
  .app-ai-dlg { display: flex; flex-direction: column; gap: var(--space-3); }
  .app-ai-dlg p, .app-ai-dlg ul { margin: 0; }
  .app-ai-dlg ul { padding-left: 18px; }
  .app-ai-warn { color: var(--warn); font-weight: 600; }
  .app-ai-loading { display: flex; align-items: center; gap: var(--space-2); color: var(--ink-muted); font-size: 13px; }
  .app-ai-foot { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .app-ai-private { display: inline-flex; align-items: center; gap: var(--space-2); }
  .app-ai-private :global(svg) { color: var(--ok); }
  .app-ai-select { height: var(--control-md); width: auto; font-size: 13px; }

  .app-ai-dev { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .app-ai-dev b { font-size: 15px; font-weight: 600; }
  .app-ai-cams { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
  .app-ai-cam { display: grid; grid-template-columns: 64px minmax(0, 1fr) minmax(0, 1.3fr) auto auto; align-items: center; gap: var(--space-3); padding: var(--space-2) 0; border-top: 1px solid var(--line-100); }
  .app-ai-cam__thumb { width: 64px; height: 36px; border-radius: var(--radius-sm); overflow: hidden; background: var(--video-bg); color: var(--on-video); display: flex; align-items: center; justify-content: center; }
  .app-ai-cam__thumb img { width: 100%; height: 100%; object-fit: cover; display: block; }
  .app-ai-cam__thumb :global(svg) { width: 14px; height: 14px; opacity: .6; }
  .app-ai-cam__name { display: flex; align-items: baseline; gap: var(--space-2); min-width: 0; font-size: 13px; }
  .app-ai-cam__name b { font-weight: 500; overflow-wrap: anywhere; }
  .app-ai-cam__name span { font-size: 11px; color: var(--ink-subtle); }
  .app-ai-cam__state { display: flex; flex-direction: column; min-width: 0; font-size: 13px; line-height: 18px; color: var(--ink-muted); font-variant-numeric: tabular-nums; }
  .app-ai-cam__state > span { overflow-wrap: anywhere; }
  .app-ai-cam__state > span.app-ai-muted { font-size: 12px; }
  .app-ai-cam__state--ok > span:first-child { color: var(--ok); }
  .app-ai-cam__state--warn > span:first-child { color: var(--warn); }
  .app-ai-cam__state--danger > span:first-child { color: var(--danger); }
  .app-ai-cam__tools { display: inline-flex; align-items: center; gap: var(--space-1); }
  .app-ai-cam__bell { display: inline-flex; color: var(--brand); }
  .app-ai-cam__bell :global(svg) { width: 16px; height: 16px; }


  @media (max-width: 760px) {
        .app-ai-cam { grid-template-columns: 64px minmax(0, 1fr) auto auto; }
    .app-ai-cam__state { grid-column: 2; grid-row: 2; }
  }
</style>
