<script lang="ts">
  import Cloud from '@lucide/svelte/icons/cloud';
  import Lock from '@lucide/svelte/icons/lock';
  import { quotaReached } from '../lib/cloud.ts';
  import CardArt from './CardArt.svelte';
  import OwnTurnCard from './OwnTurnCard.svelte';
  // Hub page (left rail): this computer's Hub (turn on, relay, pairing, paired
  // devices, who is watching) and, on its own tab, connecting to another Hub.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app, type HubTab } from '../lib/app.svelte.ts';
  import { channelsText, HUB_ROLES, hubErrorText, hubManageBlock, pathLabel, roleHelp, roleLabel, shareable, validRelayUrl } from '../lib/hub.ts';
  import { CLOUD_RELAY_URL } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import PairDialog from './PairDialog.svelte';
  import DeviceMenu from './DeviceMenu.svelte';
  import Settings2 from '@lucide/svelte/icons/settings-2';
  import Server from '@lucide/svelte/icons/server';
  import ChannelPicker from './ChannelPicker.svelte';
  import LogIn from '@lucide/svelte/icons/log-in';
  import type { HubCloud } from '../core/types.ts';
  import type { AccessEntry, ConnectPreview, Found, HubChan, HubClient, HubRole, HubSession, RelayMode, Role } from '../core/index.ts';
  import { errorText } from '../lib/errors.ts';
  import Globe from '@lucide/svelte/icons/globe';
  import Smartphone from '@lucide/svelte/icons/smartphone';
  import Radio from '@lucide/svelte/icons/radio';
  import Link from '@lucide/svelte/icons/link';
  import Plus from '@lucide/svelte/icons/plus';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';

  const hub = $derived(app.hub);
  // The status is read once at start-up; a service that was older or not yet
  // running then leaves it empty. Ask again whenever the page opens without it.
  let checking = $state(false);
  async function recheck(): Promise<void> {
    checking = true;
    await app.loadHub();
    checking = false;
  }
  $effect(() => {
    if (!app.hub && app.core) void recheck();
  });
  let error = $state('');
  let busy = $state(false);

  // ---- role ----
  // VNVR Cloud needs a sign-in; without one the Hub serves this network only.
  let cloud = $state<HubCloud | null>(null);
  $effect(() => {
    const core = app.core;
    if (!core) return;
    let gone = false;
    void core.hubCloud().then((c) => { if (!gone) cloud = c; }, () => undefined);
    const off = core.onHubCloud((c) => (cloud = c));
    return () => { gone = true; off(); };
  });
  const signedOut = $derived(!!cloud?.account && !cloud.account.email);

  function signIn() {
    app.cloudSignInWanted = true; // the Account page starts it and shows the code
    app.goto('account');
  }
  // With the owner's own TURN key nothing depends on that allowance.
  const ownTurnWorks = $derived(!!hub?.ownTurn && (hub.ownTurn.state ?? 'ok') === 'ok');
  const usedUp = $derived(!ownTurnWorks && !signedOut && hub?.role === 'hub' && quotaReached(cloud));
  async function setRole(r: Role) {
    if (r === hub?.role) return;
    await config({ role: r });
  }
  const tabs: HubTab[] = ['hub', 'connect'];
  const tabLabel = (tab: HubTab) => (tab === 'hub' ? t("This computer's Hub") : t('Connect to another Hub'));
  function onTabKey(e: KeyboardEvent) {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
    e.preventDefault();
    app.hubTab = app.hubTab === 'hub' ? 'connect' : 'hub';
    document.getElementById(`hub-tab-${app.hubTab}`)?.focus();
  }

  async function config(p: Parameters<NonNullable<typeof app.core>['hubConfig']>[0]): Promise<boolean> {
    busy = true;
    error = '';
    try {
      app.hub = await app.core!.hubConfig(p);
      if (app.hub.role === 'hub') app.hubSessions = await app.core!.hubSessions();
      return true;
    } catch (e) {
      error = hubErrorText(e);
      return false;
    } finally {
      busy = false;
    }
  }

  // ---- Hub: name and relay ----
  let name = $state('');
  let relayUrl = $state('');
  let relayMode = $state<RelayMode>('cloud');
  $effect.pre(() => {
    if (!hub) return;
    name = hub.name;
    relayMode = hub.relay.mode;
    if (hub.relay.mode === 'self') relayUrl = hub.relay.url;
  });
  const urlBad = $derived(relayMode === 'self' && relayUrl.trim() !== '' && !validRelayUrl(relayUrl));

  async function saveName() {
    if (!hub || name.trim() === hub.name) return;
    if (!(await config({ name: name.trim() }))) name = hub.name;
  }

  async function pickRelay(m: RelayMode) {
    relayMode = m;
    if (m === 'self' && !validRelayUrl(relayUrl)) return; // saved once the address is valid
    await config({ relayMode: m, ...(m === 'self' ? { relayUrl: relayUrl.trim() } : {}) });
  }

  const relayLabel = (m: RelayMode) => (m === 'cloud' ? t('VNVR Cloud') : m === 'self' ? t('Self-hosted') : t('LAN only'));
  const relayText = $derived.by(() => {
    switch (hub?.relayState) {
      case 'online':
        return t('Reachable from anywhere');
      case 'connecting':
        return t('Connecting to the relay…');
      case 'error':
        return hub.relayError ? t(hub.relayError) : t('Cannot reach the relay');
      default:
        return t('Paired devices connect only on this network');
    }
  });
  const relayStateText = $derived(signedOut && hub?.relay.mode === 'cloud' ? t('This network only') : relayText);
  // Signed out, VNVR Cloud cannot be chosen: the Hub is on the local network.
  const shownMode = $derived(signedOut && relayMode === 'cloud' ? 'lan' : relayMode);

  // ---- Hub: paired devices ----
  let clients = $state<HubClient[]>([]);
  let pairOpen = $state(false);
  let editing = $state<HubClient | null>(null);
  let editRole = $state<HubRole>('viewer');
  let editChans = $state<HubChan[]>([]);
  let editSome = $state(false);
  let revoking = $state<HubClient | null>(null);
  let closing = $state<HubSession | null>(null);

  // Paired devices are listed even while the Hub is off; sessions only while it is on.
  $effect(() => {
    if (!app.core || !hub) return;
    let gone = false;
    void app.core.hubClients().then((c) => { if (!gone) clients = c; }, () => undefined);
    const off = app.core.onHubClients((c) => (clients = c));
    return () => { gone = true; off(); };
  });
  $effect(() => {
    if (!app.core || hub?.role !== 'hub') return;
    let gone = false;
    void app.core.hubSessions().then((s) => { if (!gone) app.hubSessions = s; }, () => undefined);
    // RTT and "last seen" move on their own.
    const id = setInterval(() => void app.core?.hubSessions().then((s) => { if (!gone) app.hubSessions = s; }, () => undefined), 5000);
    return () => { gone = true; clearInterval(id); };
  });

  function edit(c: HubClient) {
    editing = c;
    editRole = c.role;
    editChans = c.channels ?? [];
    editSome = editChans.length > 0;
  }

  async function saveEdit() {
    if (!editing) return;
    busy = true;
    error = '';
    try {
      await app.core!.updateHubClient(editing.id, editRole, editSome ? editChans : []);
      clients = await app.core!.hubClients();
      editing = null;
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function revoke() {
    if (!revoking) return;
    const c = revoking;
    busy = true;
    error = '';
    try {
      await app.core!.revokeHubClient(c.id);
      clients = clients.filter((x) => x.id !== c.id);
      app.hubSessions = app.hubSessions.filter((s) => s.clientId !== c.id);
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
      revoking = null;
    }
  }

  async function closeSession() {
    if (!closing) return;
    const s = closing;
    busy = true;
    error = '';
    try {
      await app.core!.closeHubSession(s.id);
      app.hubSessions = app.hubSessions.filter((x) => x.id !== s.id);
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
      closing = null;
    }
  }

  const ago = (iso?: string) => {
    if (!iso) return t('Never connected');
    const m = Math.round((Date.now() - Date.parse(iso)) / 60000);
    if (m < 1) return t('Seen just now');
    if (m < 60) return t('Seen {count, plural, one {# minute} other {# minutes}} ago', { count: m });
    const h = Math.round(m / 60);
    if (h < 48) return t('Seen {count, plural, one {# hour} other {# hours}} ago', { count: h });
    return t('Seen {count, plural, one {# day} other {# days}} ago', { count: Math.round(h / 24) });
  };
  const camName = (deviceId: string, channel: number) => {
    const d = app.devices.find((x) => x.id === deviceId);
    return d?.channels.find((c) => c.index === channel)?.name || `${d?.name ?? deviceId} · ${channel}`;
  };

  // ---- connect to another Hub ----
  let link = $state('');
  let preview = $state<ConnectPreview | null>(null);
  // A handover link asks whether the installer may keep maintenance access.
  let allowMaintenance = $state(false);
  let pairing = $state(false);
  let forgetting = $state(false);
  let turningOff = $state(false);
  let repair = $state(false);
  const remote = $derived(hub?.role === 'client' ? hub.remote : undefined);

  async function readLink() {
    error = '';
    busy = true;
    try {
      preview = await app.core!.connectPreview(link.trim());
      allowMaintenance = false;
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function pair() {
    error = '';
    pairing = true;
    try {
      app.hub = await app.core!.connectPair(link.trim(), !!preview?.handover?.maintenanceDays && allowMaintenance);
      repair = false;
      preview = null;
      link = '';
      await app.reloadDevices();
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      pairing = false;
    }
  }

  async function forget() {
    forgetting = false;
    busy = true;
    error = '';
    try {
      app.hub = await app.core!.connectForget();
      await app.reloadDevices();
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
    }
  }

  // ---- the devices of the Hub this computer views ----
  const manageBlock = $derived(hubManageBlock(hub));
  const hubDevices = $derived(app.devices.filter((d) => d.remote));
  let menuRef = $state<ReturnType<typeof DeviceMenu>>();

  // ---- owner of another Hub: who else has access there ----
  const dateFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { dateStyle: 'medium' }));
  const ownsRemote = $derived(remote?.role === 'owner' && remote.state === 'online');
  let access = $state<AccessEntry[] | null>(null);
  let accessError = $state('');
  let removingAccess = $state<AccessEntry | null>(null);
  async function loadAccess() {
    accessError = '';
    try {
      access = await app.core!.remoteAccessList();
    } catch (e) {
      accessError = errorText(e);
    }
  }
  $effect(() => {
    if (ownsRemote && app.hubTab === 'connect') void loadAccess();
  });
  async function revokeAccess() {
    const a = removingAccess;
    removingAccess = null;
    if (!a) return;
    try {
      await app.core!.remoteAccessRevoke(a.id);
      await loadAccess();
    } catch (e) {
      accessError = errorText(e);
    }
  }
  const accessText = (a: { access?: string; expiresAt?: string | number }) => {
    if (a.access === 'installer') return t('Installer');
    if (a.access !== 'maintenance') return '';
    if (!a.expiresAt) return t('Maintenance');
    const at = typeof a.expiresAt === 'number' ? new Date(a.expiresAt * 1000) : new Date(a.expiresAt);
    return t('Maintenance until {date}', { date: dateFmt.format(at) });
  };

  const remoteState = $derived.by(() => {
    switch (remote?.state) {
      case 'online':
        return { cls: 'vn-badge--ok', text: t('Connected') };
      case 'connecting':
        return { cls: '', text: t('Connecting…') };
      case 'revoked':
        return { cls: 'vn-badge--danger', text: t('Removed by the Hub') };
      default:
        return { cls: 'vn-badge--warn', text: t('Offline') };
    }
  });
  // Paired with a Hub but this computer is now a Hub or standalone: it can switch back.
  const pairedIdle = $derived(hub?.role !== 'client' ? hub?.remote : undefined);
  const showConnect = $derived(!remote || repair);

  // ---- Hubs on this network (docs/reference/hub-discovery.md) ----
  let lanHubs = $state<Found[]>([]);
  let lanScanning = $state(false);
  let lanScanned = $state(false);
  async function findHubs() {
    lanScanning = true;
    try {
      lanHubs = (await app.core!.scan(3000)).filter((f) => f.hub);
    } catch {
      lanHubs = [];
    } finally {
      lanScanning = false;
      lanScanned = true;
    }
  }
  // Look once when the connect form shows; the button looks again.
  $effect(() => {
    if (app.hubTab === 'connect' && showConnect && !pairedIdle && app.core && !lanScanned && !lanScanning) void findHubs();
  });
</script>

<div class="app-scroll">
  <div class="app-page">
    <div class="vn-col" style:gap="var(--space-4)">
      <h1 class="vn-text-title-lg app-page__title">{t('Hub')}</h1>
      <div class="vn-tabs" role="tablist" aria-label={t('Hub')}>
        {#each tabs as tab (tab)}
          <button id="hub-tab-{tab}" role="tab" aria-selected={app.hubTab === tab} aria-controls="hub-panel" tabindex={app.hubTab === tab ? 0 : -1}
            onclick={() => (app.hubTab = tab)} onkeydown={onTabKey}>{tabLabel(tab)}</button>
        {/each}
      </div>
    </div>

    <div id="hub-panel" role="tabpanel" aria-labelledby="hub-tab-{app.hubTab}" class="vn-col" style:gap="var(--space-6)">
{#if !hub}
  <section class="vn-section">
    <div class="vn-section__head"><Globe class="vn-ico--lg" /><h2>{t('Remote access')}</h2></div>
    <div class="vn-card vn-col" style:gap="var(--space-3)">
      {#if checking}
        <p class="app-settings__note"><LoaderCircle class="app-spin" /> {t('Checking the VNVR service…')}</p>
      {:else}
        <p class="app-settings__note">{t('The VNVR service did not answer about remote access. It may be an older version: update or restart it, then check again.')}</p>
        <div><button class="vn-btn vn-btn--ghost" onclick={recheck}><RefreshCw />{t('Check again')}</button></div>
      {/if}
    </div>
  </section>
{:else}
  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}

  {#if app.hubTab === 'hub' && signedOut && hub.relay.mode !== 'self'}
    <div class="vn-banner vn-banner--warn app-hub__notice" role="status">
      <TriangleAlert />
      <div><b>{t('Sign in to watch from anywhere.')}</b> {t('Without signing in, paired devices watch on this network only.')}</div>
      <button class="vn-btn vn-btn--primary" onclick={signIn}><LogIn />{t('Sign in')}</button>
    </div>
  {:else if app.hubTab === 'hub' && usedUp}
    <div class="vn-banner vn-banner--warn app-hub__notice" role="status">
      <TriangleAlert />
      <div><b>{t("This month's HD remote viewing is used up.")}</b></div>
      <button class="vn-btn" onclick={() => app.goto('account')}>{t('View usage')}</button>
    </div>
  {/if}

  {#if app.hubTab === 'hub' && hub.role !== 'hub'}
    <section class="vn-section">
      <div class="vn-section__head"><Radio class="vn-ico--lg" /><h2>{t("This computer's Hub")}</h2></div>
      <div class="vn-feature vn-feature--indigo app-hub__intro">
        <CardArt pattern="signal" />
        <h3>{t('Turn on Hub')}</h3>
        <p>{t('Let your phone and other computers view cameras through this one.')}</p>
        <p>{t('Cameras and the recorder stay off the internet: only this computer keeps one outgoing connection to the relay.')}</p>
        {#if hub.role === 'client'}<p><b>{t('This computer now views {name}; turning on Hub stops that.', { name: hub.remote?.name ?? '' })}</b></p>{/if}
        <span class="vn-feature__foot">
          <span>{t('{count, plural, one {# paired device} other {# paired devices}}', { count: clients.length })}</span>
          <button class="vn-btn vn-btn--lg" disabled={busy} onclick={() => void setRole('hub')}>{t('Turn on Hub')}</button>
        </span>
      </div>
    </section>
  {/if}

  {#if app.hubTab === 'hub' && hub.role === 'hub'}
    <section class="vn-section">
      <div class="vn-section__head"><Radio class="vn-ico--lg" /><h2>{t("This computer's Hub")}</h2></div>
      <div class="vn-feature vn-feature--panel vn-feature--indigo">
        <CardArt pattern="signal" />
        <div class="vn-feature__chips"><span class="vn-feature__chip">{t('Hub is on')}</span><span class="vn-feature__chip">{relayStateText}</span></div>
        <h3>{hub.name || name}</h3>
        <p>{t('Paired phones and computers view the cameras through this computer.')}</p>
        <span class="vn-feature__foot">
          <span>{t('{count, plural, one {# paired device} other {# paired devices}}', { count: clients.length })}</span>
          <button class="vn-btn" disabled={busy} onclick={() => (turningOff = true)}>{t('Turn off Hub')}</button>
        </span>
      </div>
      <div class="vn-card">
        <div class="app-setting">
          <div class="app-setting__label"><b><label for="hub-name">{t('Hub name')}</label></b><span>{t('Shown on paired devices.')}</span></div>
          <input id="hub-name" class="vn-input app-hub__name" maxlength="64" bind:value={name} onblur={saveName} onkeydown={(e) => e.key === 'Enter' && e.currentTarget.blur()} />
        </div>
        <div class="app-setting app-setting--stack">
          <div class="app-setting__label" id="relay-label">
            <b>{t('Relay')}</b>
            <span>{t('Paired devices on the same network connect straight to this Hub; from elsewhere they find it through the relay. The relay never sees the video unencrypted.')}</span>
          </div>
          <div class="vn-row" style:border="0" style:padding="0">
            <div class="vn-seg app-hub__relay" role="group" aria-labelledby="relay-label">
              {#each ['cloud', 'self', 'lan'] as RelayMode[] as m (m)}
                {@const locked = m === 'cloud' && signedOut}
                <button aria-pressed={shownMode === m} disabled={busy || locked} title={locked ? t('Sign in to use VNVR Cloud.') : undefined}
                  onclick={() => m !== shownMode && void pickRelay(m)}>{#if m === 'cloud'}<Cloud size={14} />{/if}{relayLabel(m)}{#if locked}<Lock size={12} />{/if}</button>
              {/each}
            </div>
            <span class="app-spacer"></span>
            {#if hub.role === 'hub'}
              <span class="vn-badge" class:vn-badge--ok={!signedOut && hub.relayState === 'online'} class:vn-badge--warn={hub.relayState === 'error'}>
                {#if hub.relayState === 'connecting'}<LoaderCircle class="app-spin" size={12} />{:else if !signedOut && hub.relayState !== 'off'}<span class="vn-badge__dot"></span>{/if}{relayStateText}
              </span>
            {/if}
          </div>
          {#if shownMode === 'self'}
            <div class="vn-field" class:vn-field--error={urlBad}>
              <label for="relay-url">{t('Relay address')}</label>
              <div class="vn-row" style:border="0" style:padding="0">
                <input id="relay-url" class="vn-input vn-input--mono" style:flex="1" placeholder="wss://relay.example.com" bind:value={relayUrl} aria-invalid={urlBad} aria-describedby="relay-url-help" />
                <button class="vn-btn" disabled={busy || !validRelayUrl(relayUrl) || (hub.relay.mode === 'self' && relayUrl.trim() === hub.relay.url)} onclick={() => void pickRelay('self')}>{t('Save')}</button>
              </div>
              <span class="vn-field__help" id="relay-url-help">{urlBad ? t('Use a wss:// address, or ws:// only to this computer for testing.') : t('Your own VNVR Relay. See relay/README.md for setting one up.')}</span>
            </div>
          {:else if shownMode === 'cloud'}
            <p class="app-settings__note vn-mono">{(hub.relay.mode === 'cloud' && hub.relay.url) || CLOUD_RELAY_URL}</p>
            <p class="app-settings__note">{t('To allow relayed video, this Hub registers with VNVR Cloud using random IDs. No names and no camera data are sent.')}</p>
            <div><button class="vn-btn vn-btn--soft" onclick={() => app.goto('account')}><Cloud />{t('View VNVR Cloud usage')}</button></div>
          {:else if shownMode === 'lan'}
            <p class="app-settings__note">{t('No relay is used. Paired devices connect straight to this computer, with or without internet, but only while they are on the same network.')}</p>
          {/if}
        </div>
        <div class="app-setting">
          <div class="app-setting__label">
            <b id="hub-discoverable-label">{t('Findable on this network')}</b>
            <span>{t('Other computers running VNVR on this network see this Hub and its name when they scan. Pairing still needs a link from this computer.')}</span>
          </div>
          <label class="vn-switch">
            <input type="checkbox" aria-labelledby="hub-discoverable-label" checked={hub.discoverable} disabled={busy}
              onchange={(e) => void config({ discoverable: e.currentTarget.checked })} />
            <span class="vn-switch__track"></span>
          </label>
        </div>
      </div>
    </section>

    <section class="vn-section">
      <div class="vn-section__head"><Smartphone class="vn-ico--lg" /><h2>{t('Paired devices')}</h2></div>
      <div class="vn-card">
        <div class="vn-card__title">
          <span class="app-spacer">{t('{count, plural, one {# paired device} other {# paired devices}}', { count: clients.length })}</span>
          <button class="vn-btn vn-btn--soft" disabled={hub.role !== 'hub'} onclick={() => (pairOpen = true)}><Plus />{t('Pair a device')}</button>
        </div>
        {#if clients.length}
          <div>
            {#each clients as c (c.id)}
              <div class="vn-row">
                <div class="vn-row__main">
                  <b>{c.name}</b>
                  <span>{roleLabel(c.role)} · {channelsText(c.channels, shareable(app.devices))}{c.online ? '' : ` · ${ago(c.lastSeen)}`}</span>
                </div>
                {#if accessText(c)}<span class="vn-badge vn-badge--warn">{accessText(c)}</span>{/if}
                {#if c.online}<span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('Online')}</span>{/if}
                <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={() => edit(c)}>{t('Edit')}</button>
                <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => (revoking = c)}>{t('Revoke')}</button>
              </div>
            {/each}
          </div>
        {:else}
          <p class="app-settings__note">{t('No device is paired yet. Pair your laptop or another computer to watch from anywhere.')}</p>
        {/if}
      </div>
    </section>

    <section class="vn-section">
      <div class="vn-section__head"><Link class="vn-ico--lg" /><h2>{t('Watching now')}</h2></div>
      <div class="vn-card">
        {#if app.hubSessions.length}
          <div>
            {#each app.hubSessions as s (s.id)}
              <div class="vn-row">
                <div class="vn-row__main">
                  <b>{s.name}</b>
                  <span>
                    {s.tracks.length
                      ? s.tracks.map((tr) => (tr.kind === 'playback' ? t('{name} (playback)', { name: camName(tr.deviceId, tr.channel) }) : camName(tr.deviceId, tr.channel))).join(', ')
                      : t('Connected, not watching a camera')}
                  </span>
                </div>
                <span class="vn-badge" title={t('How the video travels')}>{pathLabel(s.path)}{s.rttMs ? ` · ${s.rttMs} ms` : ''}</span>
                <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => (closing = s)}>{t('Disconnect')}</button>
              </div>
            {/each}
          </div>
        {:else}
          <p class="app-settings__note">{t('Nobody is watching through this Hub right now.')}</p>
        {/if}
      </div>
    </section>

    <OwnTurnCard />
  {/if}

  {#if app.hubTab === 'connect'}
    {#if pairedIdle && !remote}
      <section class="vn-section">
        <div class="vn-section__head"><Link class="vn-ico--lg" /><h2>{t('Paired Hub')}</h2></div>
        <div class="vn-card">
          <div class="vn-card__title"><span class="app-spacer">{pairedIdle.name}</span><span class="vn-badge">{t('Not connected')}</span></div>
          <p class="app-settings__note">{hub.role === 'hub' ? t('This computer is a Hub now, so it does not view {name}.', { name: pairedIdle.name }) : t('This computer is standalone now, so it does not view {name}.', { name: pairedIdle.name })}</p>
          <div class="vn-row" style:border="0">
            <span class="app-spacer"></span>
            <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => (forgetting = true)}>{t('Forget this Hub')}</button>
            <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void setRole('client')}>{t('View {name} again', { name: pairedIdle.name })}</button>
          </div>
        </div>
      </section>
    {:else if remote && !repair}
      <section class="vn-section">
        <div class="vn-section__head"><Link class="vn-ico--lg" /><h2>{t('Connected Hub')}</h2></div>
        <div class="vn-card">
          <div class="vn-card__title">
            <span class="app-spacer">{remote.name}</span>
            <span class="vn-badge {remoteState.cls}">{#if remote.state === 'connecting'}<LoaderCircle class="app-spin" size={12} />{:else}<span class="vn-badge__dot"></span>{/if}{remoteState.text}</span>
          </div>
          {#if remote.state === 'revoked'}
            <div class="vn-banner vn-banner--danger"><TriangleAlert /><div><b>{t('The Hub removed this computer.')}</b> {t('Ask its owner for a new pairing link to watch again.')}</div></div>
          {:else if remote.error && remote.state !== 'online'}
            <div class="vn-banner vn-banner--warn"><TriangleAlert /><div>{t(remote.error)}</div></div>
          {/if}
          <dl class="vn-grid" style:margin="0">
            <div class="vn-kv"><dt>{t('Access')}</dt><dd>{roleLabel(remote.role)}</dd></div>
            <div class="vn-kv"><dt>{t('Connection')}</dt><dd>{remote.state === 'online' ? pathLabel(remote.path) : '—'}</dd></div>
            <div class="vn-kv"><dt>{t('Cameras')}</dt><dd>{app.devices.filter((d) => d.remote).reduce((n, d) => n + d.channels.length, 0)}</dd></div>
          </dl>
          {#if remote.handover}
            <p class="app-settings__note">
              {remote.handover.maintenanceUntil
                ? t('{installer} handed this Hub over to you. They keep maintenance access until {date}; you can remove it below.', { installer: remote.handover.installer || t('The installer'), date: dateFmt.format(new Date(remote.handover.maintenanceUntil)) })
                : t('{installer} handed this Hub over to you and no longer has access.', { installer: remote.handover.installer || t('The installer') })}
            </p>
          {/if}
          <div class="vn-row" style:border="0">
            <span class="app-spacer"></span>
            {#if remote.state === 'revoked'}<button class="vn-btn" onclick={() => (repair = true)}>{t('Pair again')}</button>{/if}
            <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => (forgetting = true)}>{t('Forget this Hub')}</button>
          </div>
        </div>
      </section>
    {/if}

    {#if remote && !repair && remote.state !== 'revoked'}
      <section class="vn-section">
        <div class="vn-section__head">
          <Server class="vn-ico--lg" /><h2>{t('Devices on the Hub')}</h2>
          <span class="app-spacer"></span>
          {#if !manageBlock}<button class="vn-btn vn-btn--primary" onclick={() => app.openAddDevice('scan', '', 'hub')}><Plus />{t('Add device to the Hub')}</button>{/if}
        </div>
        <div class="vn-card">
          <p class="app-settings__note" style:margin-top="0">{manageBlock || t('You can add, change and remove the devices of {name} from here. Every change is made on the Hub, for everyone who views it.', { name: remote.name })}</p>
          {#each hubDevices as d (d.id)}
            <div class="vn-row">
              <div class="vn-row__main">
                <b>{d.name}</b>
                <span>{d.info.model && d.info.model !== d.name ? `${d.info.model} · ` : ''}{t('{count, plural, one {# camera} other {# cameras}}', { count: d.channels.length })}</span>
              </div>
              {#if !manageBlock}
                <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Manage {name}', { name: d.name })} aria-label={t('Manage {name}', { name: d.name })} aria-haspopup="menu" onclick={(e) => menuRef?.open(e, { unit: d.id })}><Settings2 /></button>
              {/if}
            </div>
          {:else}
            {#if remote.state === 'online'}<p class="app-settings__note">{t('The Hub has no devices yet.')}</p>{/if}
          {/each}
        </div>
      </section>
    {/if}

    {#if remote && !repair && ownsRemote}
      <section class="vn-section">
        <div class="vn-section__head"><Smartphone class="vn-ico--lg" /><h2>{t('Who can use {name}', { name: remote.name })}</h2></div>
        <div class="vn-card">
          <p class="app-settings__note" style:margin-top="0">{t('You own this Hub, so you can remove any device paired with it, including the installer.')}</p>
          {#if accessError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{accessError}</div></div>{/if}
          {#if access}
            {#each access as a (a.id)}
              <div class="vn-row">
                <div class="vn-row__main">
                  <b>{a.self ? t('{name} (this computer)', { name: a.name }) : a.name}</b>
                  <span>{roleLabel(a.role)}</span>
                </div>
                {#if accessText(a)}<span class="vn-badge vn-badge--warn">{accessText(a)}</span>{/if}
                {#if a.online}<span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('Online')}</span>{/if}
                {#if !a.self}<button class="vn-btn vn-btn--danger" onclick={() => (removingAccess = a)}>{t('Revoke')}</button>{/if}
              </div>
            {/each}
          {:else if !accessError}
            <p class="app-settings__note">{t('Loading…')}</p>
          {/if}
        </div>
      </section>
    {/if}

    {#if showConnect && !pairedIdle}
      <section class="vn-section">
        <div class="vn-section__head"><Link class="vn-ico--lg" /><h2>{t('Connect to a Hub')}</h2></div>
        <div class="vn-card">
          {#if !preview}
            <div class="vn-field">
              <label for="pair-link">{t('Pairing link')}</label>
              <input id="pair-link" class="vn-input vn-input--mono" placeholder="vnvr://pair?…" bind:value={link} onkeydown={(e) => e.key === 'Enter' && link.trim() && void readLink()} />
              <span class="vn-field__help">{t('On the Hub: Hub › Pair a device. Both computers must be on the same network to pair.')}</span>
            </div>
            <div class="vn-row" style:border="0">
              <span class="app-spacer"></span>
              {#if repair}<button class="vn-btn vn-btn--ghost" onclick={() => (repair = false)}>{t('Cancel')}</button>{/if}
              <button class="vn-btn vn-btn--primary" disabled={busy || !link.trim()} onclick={readLink}>{t('Continue')}</button>
            </div>
          {:else}
            <div class="app-pair__sas">
              {#if preview.handover}
                <p><b>{t('{installer} is handing {name} over to you. This computer becomes its owner.', { installer: preview.handover.installer || t('The installer'), name: preview.hubName })}</b></p>
              {/if}
              <p>{t('Pair with {name}? Check that the Hub shows this code:', { name: preview.hubName })}</p>
              <div class="app-pair__code vn-mono" aria-label={t('Code')}>{preview.sas}</div>
              {#if pairing}
                <p class="app-pair__wait"><LoaderCircle class="app-spin" />{t('Waiting for the owner to accept on the Hub…')}</p>
              {:else}
                <p>{t('The owner of the Hub accepts there once the codes match.')}</p>
              {/if}
              {#if preview.handover?.maintenanceDays}
                <label class="app-inline" style:align-items="flex-start">
                  <input type="checkbox" bind:checked={allowMaintenance} disabled={pairing} />
                  <span>{t('Let the installer keep operator access for maintenance for {count, plural, one {# day} other {# days}}. You can remove it at any time.', { count: preview.handover.maintenanceDays })}</span>
                </label>
              {/if}
            </div>
            <div class="vn-row" style:border="0">
              <span class="app-spacer"></span>
              <button class="vn-btn vn-btn--ghost" disabled={pairing} onclick={() => (preview = null)}>{t('Back')}</button>
              <button class="vn-btn vn-btn--primary" disabled={pairing} onclick={pair}>{t('Pair')}</button>
            </div>
          {/if}
        </div>
      </section>

      {#if !preview}
        <section class="vn-section">
          <div class="vn-section__head"><Radio class="vn-ico--lg" /><h2>{t('Hubs on this network')}</h2></div>
          <div class="vn-card">
            <div class="vn-card__title">
              <span class="app-spacer">{lanScanning ? t('Looking for Hubs…') : t('{count, plural, =0 {No Hub found} one {# Hub found} other {# Hubs found}}', { count: lanHubs.length })}</span>
              <button class="vn-btn vn-btn--ghost" disabled={lanScanning} onclick={findHubs}>
                {#if lanScanning}<LoaderCircle class="app-spin" />{:else}<RefreshCw />{/if}{t('Look again')}
              </button>
            </div>
            {#each lanHubs as f (f.hub!.id)}
              <div class="vn-row">
                <div class="vn-row__main">
                  <b>{f.hub!.name}</b>
                  <span>{f.host} · {f.interface}</span>
                </div>
                {#if hub.remote?.hubId === f.hub!.id}
                  <span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('Paired')}</span>
                {:else if !f.hub!.verified}
                  <span class="vn-badge" title={t('Seen through mDNS only; the pairing link and code check that it is the real Hub.')}>{t('Not verified')}</span>
                {/if}
              </div>
            {/each}
            <p class="app-settings__note">{lanHubs.length
              ? t('To connect, ask the owner of the Hub to open Hub › Pair a device on it, then paste the link above.')
              : t('Only Hubs that are turned on and findable show here. A Hub on another network can still be paired with its link.')}</p>
          </div>
        </section>
      {/if}
    {/if}
  {/if}
{/if}
    </div>
  </div>
</div>

<DeviceMenu bind:this={menuRef} />
<PairDialog open={pairOpen} onclose={() => (pairOpen = false)} />

<Dialog open={!!editing} title={t('Access of {name}', { name: editing?.name ?? '' })} onclose={() => (editing = null)}>
  <div class="vn-col" style:gap="var(--space-2)">
    <b>{t('What it may do')}</b>
    <div class="vn-seg" role="group" aria-label={t('What it may do')}>
      {#each HUB_ROLES as r (r)}
        <button aria-pressed={editRole === r} onclick={() => (editRole = r)}>{roleLabel(r)}</button>
      {/each}
    </div>
    <p>{roleHelp(editRole)}</p>
  </div>
  <div class="vn-col" style:gap="var(--space-2)">
    <b>{t('Cameras it may see')}</b>
    <ChannelPicker value={editChans} onchange={(v) => (editChans = v)} bind:some={editSome} />
  </div>
  <p>{t('Changes apply at once: cameras it may no longer see stop playing.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (editing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy || (editSome && !editChans.length)} onclick={saveEdit}>{t('Save')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!revoking} size="sm" title={t('Revoke {name}?', { name: revoking?.name ?? '' })} onclose={() => (revoking = null)}>
  <p>{t('It is disconnected at once and cannot connect again until it is paired anew.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (revoking = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={revoke}>{t('Revoke')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!removingAccess} size="sm" title={t('Revoke {name}?', { name: removingAccess?.name ?? '' })} onclose={() => (removingAccess = null)}>
  <p>{t('It is disconnected at once and cannot connect again until it is paired anew.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (removingAccess = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" onclick={revokeAccess}>{t('Revoke')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!closing} size="sm" title={t('Disconnect {name}?', { name: closing?.name ?? '' })} onclose={() => (closing = null)}>
  <p>{t('Its video stops now. The device stays paired and may connect again; revoke it to keep it out.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (closing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={closeSession}>{t('Disconnect')}</button>
  {/snippet}
</Dialog>

<Dialog open={forgetting} size="sm" title={t('Forget {name}?', { name: (remote ?? pairedIdle)?.name ?? '' })} onclose={() => (forgetting = false)}>
  <p>{t('Its cameras leave this computer. To watch again you need a new pairing link from the Hub.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (forgetting = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" onclick={forget}>{t('Forget')}</button>
  {/snippet}
</Dialog>

<Dialog open={turningOff} size="sm" title={t('Turn off Hub?')} onclose={() => (turningOff = false)}>
  <p>{t('Everyone watching is disconnected and paired devices cannot connect until you turn it on again. They stay paired.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (turningOff = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={() => { turningOff = false; void setRole('standalone'); }}>{t('Turn off Hub')}</button>
  {/snippet}
</Dialog>

<style>
  .app-hub__notice { display: flex; align-items: center; gap: var(--space-3); }
  .app-hub__notice > div { flex: 1; min-width: 0; }
  .app-hub__relay button { display: inline-flex; align-items: center; gap: 6px; }
</style>
