<script lang="ts">
  // Tools: scan everything on the LAN, find addresses,
  // and open a camera or recorder to configure it, added to VNVR or not. A
  // device not added is opened with a login that lives only in the core's
  // memory, in the same dialog as an added device.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { ErrorCode, openExternal, RpcError, type NetHost, type ToolsConnectResult } from '../core/index.ts';
  import { activatable, activationProblem, configurable, countKinds, filterHosts, hostTitle, toFound, webUrl, type ToolsFilter } from '../lib/tools.ts';
  import Dialog from './Dialog.svelte';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Search from '@lucide/svelte/icons/search';
  import Cctv from '@lucide/svelte/icons/cctv';
  import HardDrive from '@lucide/svelte/icons/hard-drive';
  import Router from '@lucide/svelte/icons/router';
  import Monitor from '@lucide/svelte/icons/monitor';
  import Printer from '@lucide/svelte/icons/printer';
  import Smartphone from '@lucide/svelte/icons/smartphone';
  import CircleHelp from '@lucide/svelte/icons/circle-help';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import Copy from '@lucide/svelte/icons/copy';
  import Plus from '@lucide/svelte/icons/plus';
  import Settings2 from '@lucide/svelte/icons/settings-2';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import Eye from '@lucide/svelte/icons/eye';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import type { Component } from 'svelte';
  import SpeedTest from './SpeedTest.svelte';
  import { speedRun } from '../lib/speed-run.svelte.ts';
  import Gauge from '@lucide/svelte/icons/gauge';
  import EthernetPort from '@lucide/svelte/icons/ethernet-port';
  import TextCursorInput from '@lucide/svelte/icons/text-cursor-input';
  import ClockArrowUp from '@lucide/svelte/icons/clock-arrow-up';
  import Power from '@lucide/svelte/icons/power';
  import X from '@lucide/svelte/icons/x';

  const ICONS: Record<NetHost['kind'], Component<any>> = {
    camera: Cctv,
    recorder: HardDrive,
    router: Router,
    computer: Monitor,
    printer: Printer,
    phone: Smartphone,
    other: CircleHelp,
  };

  function kindLabel(k: NetHost['kind']): string {
    switch (k) {
      case 'camera':
        return t('Camera');
      case 'recorder':
        return t('Recorder');
      case 'router':
        return t('Router');
      case 'computer':
        return t('Computer');
      case 'printer':
        return t('Printer');
      case 'phone':
        return t('Phone');
      default:
        return t('Other device');
    }
  }

  // Two areas, as on the phone: the devices on the network (with quick
  // installer actions) and the internet speed test.
  let tab = $state<'devices' | 'speed'>('devices');
  const speedRunning = $derived(speedRun.running);
  $effect(() => speedRun.bind(app.core));

  // Quick actions: pick one, then a device; its settings open on that tab.
  type QuickId = 'network' | 'password' | 'name' | 'time' | 'reboot';
  type ConfigTab = 'general' | 'network' | 'time' | 'account' | 'maintenance';
  const QUICK: { id: QuickId; icon: Component<any>; title: () => string; detail: () => string; tab: ConfigTab; tone: string }[] = [
    { id: 'network', icon: EthernetPort, title: () => t('Change IP address'), detail: () => t('Address, mask, gateway, DHCP'), tab: 'network', tone: 'teal' },
    { id: 'password', icon: KeyRound, title: () => t('Change password'), detail: () => t('The admin login'), tab: 'account', tone: 'orange' },
    { id: 'name', icon: TextCursorInput, title: () => t('Device name'), detail: () => t('As the device shows it'), tab: 'general', tone: 'violet' },
    { id: 'time', icon: ClockArrowUp, title: () => t('Time sync'), detail: () => t('Set to this computer’s time'), tab: 'time', tone: 'green' },
    { id: 'reboot', icon: Power, title: () => t('Restart'), detail: () => t('Restart the device'), tab: 'maintenance', tone: 'rose' },
  ];
  let quick = $state<QuickId | null>(null);
  const quickTool = $derived(QUICK.find((q) => q.id === quick) ?? null);
  /** The settings tab a device opens on: the quick action's, used once. */
  function takeTab(): ConfigTab | undefined {
    const tb = quickTool?.tab;
    quick = null;
    return tb;
  }

  // The list survives switching pages; the first visit scans.
  let hosts = $state<NetHost[]>([]);
  let scanning = $state(false);
  let scanned = $state(false);
  let scanError = $state('');
  let filter = $state<ToolsFilter>('all');
  let query = $state('');

  async function scan() {
    if (!app.core || scanning) return;
    scanning = true;
    scanError = '';
    try {
      hosts = await app.core.toolsScan(3000);
    } catch (e) {
      scanError = errorText(e);
    } finally {
      scanning = false;
      scanned = true;
    }
  }
  $effect(() => {
    if (app.core && !scanned && !scanning) void scan();
  });

  const shown = $derived(filterHosts(hosts, filter, query));
  /** Addresses two devices answer at: an IP conflict the installer must fix. */
  const clashes = $derived.by(() => {
    const seen = new Map<string, number>();
    for (const h of hosts) seen.set(h.ip, (seen.get(h.ip) ?? 0) + 1);
    return new Set([...seen].filter(([, n]) => n > 1).map(([ip]) => ip));
  });
  const counts = $derived(countKinds(hosts));
  const FILTERS: { id: ToolsFilter; label: () => string }[] = [
    { id: 'all', label: () => t('All ({count})', { count: hosts.length }) },
    { id: 'cameras', label: () => t('Cameras and recorders ({count})', { count: counts.cameras }) },
    { id: 'other', label: () => t('Other devices ({count})', { count: counts.other }) },
  ];

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast(t('Copied {text}', { text }));
    } catch {
      toast(t('Could not copy'));
    }
  }

  function add(h: NetHost) {
    app.addDevicePick = toFound(h);
    app.addDeviceTab = 'manual';
    app.addDeviceOpen = true;
  }

  // ---- Open a device: log in, then the device configuration dialog ----
  let login = $state<NetHost | null>(null);
  let username = $state('admin');
  let password = $state('');
  let showPw = $state(false);
  let busy = $state(false);
  let loginError = $state('');

  function access(h: NetHost) {
    if (h.deviceId) {
      app.openConfig(h.deviceId, undefined, takeTab());
      return;
    }
    login = h;
    password = '';
    loginError = '';
    showPw = false;
    queueMicrotask(() => document.getElementById('tools-password')?.focus());
  }

  async function connect(e: SubmitEvent) {
    e.preventDefault();
    if (!login || !app.core) return;
    const h = login;
    busy = true;
    loginError = '';
    try {
      const r: ToolsConnectResult = await app.core.toolsConnect({ host: h.ip, port: h.port, vendor: h.vendor, mac: h.mac, username: username.trim(), password });
      login = null;
      password = '';
      const openTab = takeTab();
      if (r.deviceId) {
        app.openConfig(r.deviceId, undefined, openTab);
      } else if (r.id) {
        const name = h.model || h.hostname || h.ip;
        app.configTarget = {
          deviceId: r.id,
          ...(openTab ? { tab: openTab } : {}),
          tool: { id: r.id, name, host: r.host ?? h.ip, port: r.port ?? h.port ?? 80, info: r.info, channels: [] },
        };
      }
    } catch (err) {
      loginError = errorText(err);
    } finally {
      busy = false;
    }
  }

  // ---- Activate a factory-new device: set its admin password ----
  let activating = $state<NetHost | null>(null);
  let newPw = $state('');
  let newPw2 = $state('');
  let showNew = $state(false);
  let actBusy = $state(false);
  let actError = $state('');
  let actTried = $state(false);
  const actProblem = $derived(activating ? activationProblem(activating, newPw) : '');
  const actMismatch = $derived(newPw2 !== '' && newPw !== newPw2);

  function startActivate(h: NetHost) {
    activating = h;
    newPw = '';
    newPw2 = '';
    showNew = false;
    actError = '';
    actTried = false;
    queueMicrotask(() => document.getElementById('tools-new-password')?.focus());
  }

  async function activate(e: SubmitEvent) {
    e.preventDefault();
    actTried = true;
    if (!activating || !app.core || actProblem || newPw !== newPw2) return;
    const h = activating;
    actBusy = true;
    actError = '';
    try {
      const r = await app.core.toolsActivate({ host: h.ip, port: h.port, vendor: h.vendor!, mac: h.mac, password: newPw });
      activating = null;
      toast(t('Activated. The device now has the account {user}. Write the password down.', { user: r.username }));
      await scan();
      // Carry straight on to its settings with the new login.
      const now = hosts.find((x) => x.mac && x.mac === h.mac) ?? { ...h, activated: true };
      access(now);
      username = r.username;
      password = newPw;
    } catch (err) {
      // The core words activation refusals itself (wrong vendor, already set
      // up, password the device rejects); show that, not the generic text.
      const re = RpcError.from(err);
      actError = (re.code === ErrorCode.Invalid || re.code === ErrorCode.Unsupported) && re.message ? t(re.message) : errorText(err);
    } finally {
      actBusy = false;
      newPw2 = '';
    }
  }

  // A device that moved (Tools changed its address) shows up at the new
  // address on the next scan; rescan when the dialog closes after a change.
  let hadTarget = false;
  $effect(() => {
    const open = !!app.configTarget;
    if (hadTarget && !open && app.page === 'tools') void scan();
    hadTarget = open;
  });

  // Address, MAC, then the maker or host name when the title does not show it.
  function subline(h: NetHost): string {
    const title = hostTitle(h, '');
    const parts = [h.ip + (h.port && h.port !== 80 && configurable(h) ? `:${h.port}` : ''), h.mac ?? ''];
    if (h.maker && !title.includes(h.maker)) parts.push(h.maker);
    if (h.hostname && !title.includes(h.hostname)) parts.push(h.hostname);
    return parts.filter(Boolean).join(' · ');
  }
</script>

<div class="app-scroll">
  <div class="app-page">
    <h1 class="vn-text-title-lg app-page__title">{t('Tools')}</h1>

    <div class="vn-tabs app-tools__tabs" role="tablist" aria-label={t('Tools')}>
      <button role="tab" aria-selected={tab === 'devices'} onclick={() => (tab = 'devices')}><ScanSearch />{t('Devices')}</button>
      <button role="tab" aria-selected={tab === 'speed'} onclick={() => (tab = 'speed')}><Gauge />{t('Internet speed')}{#if speedRunning}<span class="app-tools__live" title={t('Measuring…')}></span>{/if}</button>
    </div>

    {#if tab === 'speed'}
      <SpeedTest />
    {:else}
    <section class="vn-section">
      <div class="vn-section__head"><Settings2 class="vn-ico--lg" /><h2>{t('Tools')}</h2></div>
      <div class="app-tools__quick">
        {#each QUICK as q (q.id)}
          {@const Icon = q.icon}
          <button class="app-tools__tile app-tools__tile--{q.tone}" aria-pressed={quick === q.id} onclick={() => (quick = quick === q.id ? null : q.id)}>
            <span class="app-tools__tile-ico"><Icon /></span>
            <span class="app-tools__tile-text"><b>{q.title()}</b><span>{q.detail()}</span></span>
          </button>
        {/each}
      </div>
      {#if quickTool}
        <div class="vn-banner app-tools__pick" role="status">
          <quickTool.icon />
          <div>{t('Pick a device below: {tool}', { tool: quickTool.title() })}</div>
          <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={() => (quick = null)}><X />{t('Cancel')}</button>
        </div>
      {/if}
    </section>

    <section class="vn-section">
      <div class="vn-section__head"><ScanSearch class="vn-ico--lg" /><h2>{t('Devices on the network')}</h2></div>
      <p class="app-settings__note">{t('Everything this computer can see on its networks: cameras and recorders you can open and set up here, and the rest of the network to find addresses. Nothing is sent outside your network.')}</p>

      <div class="app-tools__bar">
        <div class="vn-seg" role="group" aria-label={t('Show')}>
          {#each FILTERS as f (f.id)}
            <button aria-pressed={filter === f.id} onclick={() => (filter = f.id)}>{f.label()}</button>
          {/each}
        </div>
        <label class="app-tools__search">
          <Search />
          <input class="vn-input" type="search" placeholder={t('Address, MAC, model…')} aria-label={t('Search devices')} bind:value={query} />
        </label>
        <span class="app-spacer"></span>
        <button class="vn-btn" onclick={scan} disabled={scanning || !app.core}>
          {#if scanning}<LoaderCircle class="app-spin" />{t('Scanning…')}{:else}<ScanSearch />{scanned ? t('Scan again') : t('Scan')}{/if}
        </button>
      </div>

      {#if scanError}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{scanError}</div></div>
      {/if}

      {#if shown.length}
        <div class="vn-card app-tools__list" aria-busy={scanning}>
          {#each shown as h, i (`${h.ip}|${h.mac ?? ''}|${i}`)}
            {@const Icon = ICONS[h.kind]}
            {@const url = webUrl(h)}
            <div class="vn-row">
              <span class="app-tools__kind" title={kindLabel(h.kind)}><Icon /></span>
              <div class="vn-row__main">
                <b>{hostTitle(h, t('Unknown device'))}</b>
                <span>{subline(h)}</span>
              </div>
              <span class="app-tools__tags">
                {#if clashes.has(h.ip)}<span class="vn-badge vn-badge--danger" title={t('Two devices answer at this address. Give one of them another address.')}><span class="vn-badge__dot"></span>{t('IP conflict')}</span>{/if}
                {#if h.self}<span class="vn-badge">{t('This computer')}</span>{/if}
                {#if h.deviceId}<span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('In VNVR')}</span>{/if}
                {#if h.activated === false}
                  <span class="vn-badge vn-badge--warn" title={t('Set a password on this device first. It is still in factory state.')}><span class="vn-badge__dot"></span>{t('Not activated')}</span>
                {/if}
                {#if !h.self && !h.deviceId && h.activated !== false}<span class="app-tools__kindlabel">{kindLabel(h.kind)}</span>{/if}
              </span>
              <span class="app-tools__actions">
                <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Copy address')} aria-label={t('Copy {ip}', { ip: h.ip })} onclick={() => void copy(h.ip)}><Copy /></button>
                {#if !url}<span class="app-tools__slot"></span>{:else}
                  <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Open web page')} aria-label={t('Open the web page of {ip}', { ip: h.ip })} onclick={() => void openExternal(url).catch(() => undefined)}><ExternalLink /></button>
                {/if}
                {#if configurable(h) && !h.deviceId && h.activated !== false && h.vendor && h.vendor !== 'rtsp'}
                  <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Add to VNVR')} aria-label={t('Add {ip} to VNVR', { ip: h.ip })} onclick={() => add(h)}><Plus /></button>
                {:else}<span class="app-tools__slot"></span>{/if}
                {#if activatable(h)}
                  <button class="vn-btn vn-btn--primary app-tools__access" onclick={() => startActivate(h)}><KeyRound />{t('Activate')}</button>
                {:else if !configurable(h)}<span class="app-tools__access"></span>{:else}
                  <button class="vn-btn {quickTool ? 'vn-btn--primary' : 'vn-btn--soft'} app-tools__access" disabled={h.activated === false} title={h.activated === false ? t('This device needs its maker’s tool to activate.') : ''} onclick={() => access(h)}>{#if quickTool}<quickTool.icon />{quickTool.title()}{:else}<Settings2 />{t('Access')}{/if}</button>
                {/if}
              </span>
            </div>
          {/each}
        </div>
      {:else if scanning}
        <div class="vn-card"><p class="app-settings__note"><LoaderCircle class="app-spin" /> {t('Looking at every address on your networks. This takes a few seconds.')}</p></div>
      {:else if scanned && hosts.length}
        <div class="vn-card"><p>{t('Nothing matches. Clear the search or show all devices.')}</p></div>
      {:else if scanned && !scanError}
        <div class="vn-card"><p>{t('No devices found. Check that this computer is connected to the network.')}</p></div>
      {/if}
    </section>
    {/if}
  </div>
</div>

<Dialog open={!!login} title={login ? t('Access {name}', { name: login.model || login.ip }) : ''} onclose={() => (login = null)}>
  {#if login}
    <form id="tools-login" class="vn-col" style:gap="var(--space-4)" onsubmit={connect} novalidate>
      <p class="app-settings__note">{t('Log in with the device’s own account. VNVR uses it only while this window is open and does not save it.')}</p>
      <dl class="app-tools__kv">
        <div class="vn-kv"><dt>{t('Address')}</dt><dd class="vn-mono">{login.ip}{login.port && login.port !== 80 ? `:${login.port}` : ''}</dd></div>
        {#if login.mac}<div class="vn-kv"><dt>MAC</dt><dd class="vn-mono">{login.mac}</dd></div>{/if}
      </dl>
      {#if loginError}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{loginError}</div></div>
      {/if}
      <div class="vn-grid">
        <div class="vn-field">
          <label for="tools-user">{t('User name')}</label>
          <input id="tools-user" class="vn-input" autocomplete="off" bind:value={username} />
        </div>
        <div class="vn-field">
          <label for="tools-password">{t('Password')}</label>
          <div class="app-tools__pw">
            <input id="tools-password" class="vn-input" type={showPw ? 'text' : 'password'} autocomplete="off" bind:value={password} />
            <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={showPw ? t('Hide password') : t('Show password')} onclick={() => (showPw = !showPw)}>{#if showPw}<EyeOff />{:else}<Eye />{/if}</button>
          </div>
        </div>
      </div>
    </form>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (login = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" type="submit" form="tools-login" disabled={busy || !password}>
      {#if busy}<LoaderCircle class="app-spin" />{t('Connecting…')}{:else}{t('Log in')}{/if}
    </button>
  {/snippet}
</Dialog>

<Dialog open={!!activating} title={activating ? t('Activate {name}', { name: activating.model || activating.ip }) : ''} onclose={() => (activating = null)}>
  {#if activating}
    <form id="tools-activate" class="vn-col" style:gap="var(--space-4)" onsubmit={activate} novalidate>
      <p class="app-settings__note">{t('This device is in factory state and has no password yet. Choose the password for its admin account. Anyone on this network could set it first, so do it now.')}</p>
      <dl class="app-tools__kv">
        <div class="vn-kv"><dt>{t('Address')}</dt><dd class="vn-mono">{activating.ip}</dd></div>
        {#if activating.mac}<div class="vn-kv"><dt>MAC</dt><dd class="vn-mono">{activating.mac}</dd></div>{/if}
        <div class="vn-kv"><dt>{t('User name')}</dt><dd class="vn-mono">admin</dd></div>
      </dl>
      {#if actError}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{actError}</div></div>
      {/if}
      <div class="vn-grid">
        <div class="vn-field" class:vn-field--error={actTried && !!actProblem}>
          <label for="tools-new-password">{t('New password')}</label>
          <div class="app-tools__pw">
            <input id="tools-new-password" class="vn-input" type={showNew ? 'text' : 'password'} autocomplete="new-password" bind:value={newPw} aria-invalid={actTried && !!actProblem} />
            <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={showNew ? t('Hide password') : t('Show password')} onclick={() => (showNew = !showNew)}>{#if showNew}<EyeOff />{:else}<Eye />{/if}</button>
          </div>
          <span class="vn-field__help">{newPw && actProblem ? t(actProblem) : activating.vendor === 'hikvision' ? t('8 to 16 characters, mixing letters, digits or symbols.') : t('8 to 32 characters, mixing letters, digits or symbols.')}</span>
        </div>
        <div class="vn-field" class:vn-field--error={actMismatch}>
          <label for="tools-new-password2">{t('Type it again')}</label>
          <input id="tools-new-password2" class="vn-input" type={showNew ? 'text' : 'password'} autocomplete="new-password" bind:value={newPw2} aria-invalid={actMismatch} />
          {#if actMismatch}<span class="vn-field__help">{t('The two passwords differ.')}</span>{/if}
        </div>
      </div>
    </form>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (activating = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" type="submit" form="tools-activate" disabled={actBusy || !newPw || newPw !== newPw2}>
      {#if actBusy}<LoaderCircle class="app-spin" />{t('Activating…')}{:else}{t('Activate')}{/if}
    </button>
  {/snippet}
</Dialog>

<style>
  .app-tools__bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .app-tools__search { position: relative; display: flex; align-items: center; }
  .app-tools__search :global(svg) { position: absolute; left: 10px; width: 16px; height: 16px; color: var(--ink-muted); pointer-events: none; }
  .app-tools__search input { padding-left: 32px; width: 240px; }
  .app-tools__list { display: flex; flex-direction: column; }
  .app-tools__list .vn-row__main span { font-family: var(--font-mono); font-size: 12px; }
  .app-tools__kind { display: inline-flex; align-items: center; justify-content: center; width: 32px; height: 32px; flex: none; border-radius: var(--radius-md); background: var(--bg-200); color: var(--ink-muted); }
  .app-tools__kind :global(svg) { width: 18px; height: 18px; }
  .app-tools__tags { display: inline-flex; align-items: center; gap: var(--space-2); }
  .app-tools__kindlabel { font-size: 12px; color: var(--ink-muted); }
  .app-tools__actions { display: inline-flex; align-items: center; gap: var(--space-1); }
  .app-tools__access { min-width: 104px; justify-content: center; white-space: nowrap; }
  .app-tools__tabs { margin-bottom: var(--space-2); }
  .app-tools__tabs button { display: inline-flex; align-items: center; gap: 8px; }
  .app-tools__tabs button :global(svg) { width: 16px; height: 16px; }
  .app-tools__live { width: 8px; height: 8px; border-radius: 50%; background: var(--brand); animation: app-tools-pulse 1s ease-in-out infinite; }
  @keyframes app-tools-pulse { 50% { opacity: .3; } }
  .app-tools__quick { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: var(--space-2); }
  .app-tools__tile { display: flex; gap: var(--space-3); align-items: center; padding: var(--space-3); border: 1px solid var(--line-200); border-radius: var(--radius-md); background: var(--bg-100, transparent); color: inherit; font: inherit; text-align: left; cursor: pointer; }
  .app-tools__tile:hover { border-color: var(--line-300, var(--brand)); }
  .app-tools__tile[aria-pressed='true'] { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand) inset; }
  .app-tools__tile-ico { display: inline-grid; place-items: center; width: 36px; height: 36px; flex-shrink: 0; border-radius: var(--radius-md); color: #fff; background: var(--tone); }
  .app-tools__tile-ico :global(svg) { width: 18px; height: 18px; }
  .app-tools__tile--teal { --tone: var(--tone-teal); }
  .app-tools__tile--orange { --tone: var(--tone-orange); }
  .app-tools__tile--violet { --tone: var(--tone-violet); }
  .app-tools__tile--green { --tone: var(--tone-green); }
  .app-tools__tile--rose { --tone: var(--tone-rose); }
  .app-tools__tile-text { display: flex; flex-direction: column; gap: 2px; font-size: 14px; }
  .app-tools__tile-text span { font-size: 12px; color: var(--ink-muted); }
  .app-tools__pick { align-items: center; }
  .app-tools__pick > div { flex: 1; }
  .app-tools__pw { display: flex; gap: var(--space-1); }
  .app-tools__pw input { flex: 1; }
  .app-tools__kv { display: flex; gap: var(--space-6); margin: 0; }
  .app-tools__slot { width: 32px; flex: none; }
</style>
