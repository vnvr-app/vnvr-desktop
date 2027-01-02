import { clipCopy } from './guard.svelte.ts';
import type { EventKind } from '../core/types.ts';
// Application state shared by every screen.

import { untrack } from 'svelte';
import { createCore, useMock, type CoreClient, type Device, type HelloResult, SettingKey, type Stats } from '../core/index.ts';
import { openMonitorWindow, setFullscreen, setTrayLabels } from '../core/tauri.ts';
import { monitorQuery, type MonitorTarget } from './monitor.ts';
import { applyTheme, parseTheme, type Theme } from './theme.ts';
import { currentLanguage, isLanguage, loadLanguage, systemLanguage, t } from './i18n.svelte.ts';
import { siblingKey, addAllToSlots, addRow, removeRow, pageSize, TEMPLATES, MAX_EXTRA_ROWS, LAYOUTS, addToSlots, isBigTile, keyOf, layoutFor, parseKey, parseViews, removeFromSlots, tileCount, trimSlots, type Slots, type WallView, parseLayout, parseTourSeconds, streamFor, type ChannelKey, type Layout, inOrder } from './wall.ts';
import { LayoutKey, parseFlag, type Page } from './layout.ts';
import type { DeviceGroup, GroupChannel, DeviceSecurity, Found, HubSession, HubStatus, RecordingConfig, SecurityResult, StreamKind } from '../core/types.ts';
import { toast } from './toast.svelte.ts';
import { SetupKey, shouldOfferSetup } from './setup.ts';
import { errorText } from './errors.ts';
import { hubManageBlock } from './hub.ts';
import { findingCopy } from './security.ts';
import { groupCameras, isGroupUnit, soloNames, GROUP_PREFIX } from './device-tree.ts';

export type { Page };

/** What the camera group dialog opens on: a group to edit, or a new one with these cameras ticked. */
export interface GroupDialogTarget {
  groupId?: string;
  deviceIds?: string[];
  /** Channels of recorders ticked in a new group. */
  channels?: GroupChannel[];
  /** Called with the new group's id (the edit form selects it). */
  oncreated?: (groupId: string) => void;
}
export type LiveStatus = 'connecting' | 'playing' | 'reconnecting' | 'offline' | 'login' | 'locked' | 'sealed';
export type SettingsTab = 'general' | 'devices' | 'recording' | 'storage' | 'notifications' | 'backup' | 'mcp' | 'installer' | 'audit' | 'about';

export function settingsTabLabel(tab: SettingsTab): string {
  switch (tab) {
    case 'devices':
      return t('Devices');
    case 'recording':
      return t('Recording settings');
    case 'storage':
      return t('Disk space');
    case 'notifications':
      return t('Notifications');
    case 'backup':
      return t('Backup');
    case 'mcp':
      return 'MCP';
    case 'installer':
      return t('Customer setup');
    case 'audit':
      return t('Audit log');
    case 'about':
      return t('About');
    default:
      return t('General');
  }
}
/** Tabs of Playback's "Search with AI". */
export type PlaybackSearch = 'objects' | 'color' | 'plate';
export type HubTab = 'hub' | 'connect';
/** AI page tabs. */
export type AITab = 'overview' | 'cameras' | 'plates' | 'vehicles' | 'people';
/** Tabs of the AI page: models, the library, AI providers, what is encrypted. */
export type ModelsTab = 'models' | 'library' | 'providers' | 'vault';
export type AIPeopleTab = 'people' | 'review' | 'history' | 'cameras';
/** Sub-tabs of the AI page's Camera and Vehicle management tabs. */
export type AICamTab = 'cameras' | 'remote' | 'local';
export type AIVehicleTab = 'counting' | 'rules' | 'history';

/** The Events page's filter. */
export interface EventsView {
  deviceId: string;
  channel: number;
  kind: EventKind | '';
  date: string;
  personId: string;
}

/** A page as it was when a link led away from it. */
export interface Place {
  page: Page;
  aiTab: AITab;
  aiCamTab: AICamTab;
  aiVehicleTab: AIVehicleTab;
  aiPeopleTab: AIPeopleTab;
  aiPersonId: string;
  modelsTab: ModelsTab;
  maximized: ChannelKey | null;
  events: EventsView | null;
  eventsTab: 'events' | 'outages';
  scroll: number;
}

const placeKey = (p: Place) => (p.page === 'ai' ? `ai/${p.aiTab}/${p.aiVehicleTab}/${p.aiPeopleTab}/${p.aiCamTab}` : p.page === 'models' ? `models/${p.modelsTab}` : p.page === 'events' ? `events/${p.eventsTab}` : p.page);

class AppState {
  core: CoreClient | null = null;
  readonly mock = useMock;

  ready = $state(false);
  /** Bumped after notification settings are saved, so "not set up" notes re-read them. */
  notifyVersion = $state(0);
  /** Set when the core cannot be reached; the shell retries on the next call. */
  coreError = $state<string | null>(null);
  hello = $state<HelloResult | null>(null);
  devices = $state<Device[]>([]);
  /** This computer's camera groups (cameras shown together like a recorder). */
  groups = $state<DeviceGroup[]>([]);
  /** Edit device dialog: the device being edited. */
  editDeviceId = $state<string | null>(null);
  /** Camera group dialog: a new group (with these cameras moved in), or renaming one. */
  groupDialog = $state<GroupDialogTarget | null>(null);
  /** The "choose cameras" dialog of a recorder; `channel` starts ticked. */
  channelsDialog = $state<{ deviceId: string; channel?: number } | null>(null);
  /** The dialog that turns a device's own events on or off. */
  eventsDeviceId = $state<string | null>(null);
  /** Camera group the Add device dialog puts the new camera in ('' for none). */
  addDeviceGroupId = $state('');

  private currentPage = $state<Page>('home');
  /** The page on screen. Going to Live from another page opens the default view, if one is set. */
  get page(): Page {
    return this.currentPage;
  }
  set page(next: Page) {
    if (next === 'live' && this.currentPage !== 'live') this.openDefaultView();
    this.currentPage = next;
  }
  settingsTab = $state<SettingsTab>('general');
  addDeviceOpen = $state(false);
  /** Where Add device puts the device: this computer, or the Hub it views. */
  addDeviceTo = $state<'here' | 'hub'>('here');
  /**
   * Device configuration dialog: the device and, for video, the channel.
   * From Tools, deviceId is a tool login ("tool-…") and tool describes the
   * device, which is not in app.devices.
   */
  /** tab: the settings tab to open on (Tools' quick actions). */
  configTarget = $state<{ deviceId: string; channel?: number; tool?: Device; tab?: 'general' | 'network' | 'time' | 'account' | 'maintenance' } | null>(null);
  /** A device found by a scan that the Add device dialog opens with, filled in. */
  addDevicePick = $state<Found | null>(null);

  openConfig(deviceId: string, channel?: number, tab?: 'general' | 'network' | 'time' | 'account' | 'maintenance'): void {
    this.configTarget = { deviceId, channel, ...(tab ? { tab } : {}) };
  }
  addDeviceTab = $state<'scan' | 'manual' | 'cloud' | 'webcam' | 'many'>('scan');
  /** First-run setup on screen (also reopened from Help). */
  setupOpen = $state(false);
  helpOpen = $state(false);

  theme = $state<Theme>('system');
  language = $state('en');
  layout = $state<Layout>('4');
  tourSeconds = $state(0);

  /**
   * The user's own wall: slot i is tile i across pages, a channel or empty.
   * Built by hand (click or drag a camera in, ✕ to take it out) and saved;
   * new devices do not fill it.
   */
  wallSlots = $state<Slots>([]);
  /** Rows of small tiles added below the template, in the view on screen. */
  extraRows = $state(0);
  /** Saved monitoring views; the wall shows `viewId` and saves every change into it. */
  views = $state<WallView[]>([]);
  viewId = $state('');
  /** The view Live opens with (at most one); '' when none is set. */
  defaultViewId = $state('');
  wallPage = $state(0);
  /** The wall shows only this recorder's channels (Play on a recorder); null shows every camera. */
  wallDevice = $state<string | null>(null);
  /** The user's grid while one recorder is shown, restored when every camera is shown again. */
  layoutBeforeDevice: Layout | null = null;
  /** The tile the keyboard, the right panel and PTZ act on. */
  selected = $state<ChannelKey | null>(null);
  /** Channel shown alone (single view) until Esc; the chosen layout is kept. */
  maximized = $state<ChannelKey | null>(null);
  /** The maximized camera fills the whole screen. */
  fullscreen = $state(false);
  /** The live wall shows the maximized camera's details under it, so the
   *  right panel leaves its Properties out. */
  infoBelow = $state(false);
  /** 0: pages of `layout` tiles. 2–4: every camera, this many per row, scrolling. */
  /** Columns mode (n per row, the stage scrolls). Its buttons left the toolbar
   *  when grid templates came, so the wall always opens in
   *  pages and an old saved choice is not read back. */
  wallCols = $state<number>(0);
  /** Channels shown at their own aspect ratio instead of stretched (right-click). */
  originalAspect = $state<Record<ChannelKey, boolean>>(loadMap(ASPECT_KEY));
  /** The order dragged into the view of one recorder or group, by unit id. */
  unitOrder = $state<Record<string, ChannelKey[]>>(loadOrders(UNIT_ORDER_KEY));
  /** Last measured wall stage, so a remounted wall lays out at once, not from zero. */
  stageSize = { w: 0, h: 0 };
  /** Pinned channels: first on the wall, and kept on screen while scrolling. */
  pinned = $state<ChannelKey[]>(loadList(PINNED_KEY));
  /** Main/Sub picked by hand in the right panel, per channel. */
  streamOverride = $state<Record<ChannelKey, StreamKind>>({});
  /** Playback state reported by each visible tile. */
  liveStatus = $state<Record<ChannelKey, LiveStatus>>({});
  private statusOwner = new Map<ChannelKey, object>();
  /** Channels whose core answered 1104 to a PTZ call. */
  ptzUnavailable = $state<Record<ChannelKey, boolean>>({});

  /** Playback's last source: the recorder or this computer. */
  playbackSource = $state<'nvr' | 'local'>('nvr');
  /** Where "Back" returns to: the places left by following a link, newest last. */
  trail = $state.raw<Place[]>([]);
  /** The Events page's filter, kept so that Back shows the same list. */
  eventsView: EventsView | null = null;
  /** The Events page: what cameras saw, or what was lost. */
  eventsTab = $state<'events' | 'outages'>('events');
  /** Scroll position the page returned to should take (lib/keep-scroll.ts). */
  restoreScroll = 0;

  private place(): Place {
    return {
      page: this.page,
      aiTab: this.aiTab,
      aiCamTab: this.aiCamTab,
      aiVehicleTab: this.aiVehicleTab,
      aiPeopleTab: this.aiPeopleTab,
      aiPersonId: this.aiPersonId,
      modelsTab: this.modelsTab,
      maximized: this.maximized,
      events: this.eventsView,
      eventsTab: this.eventsTab,
      scroll: typeof document === 'undefined' ? 0 : (document.querySelector('[data-keep-scroll]')?.scrollTop ?? 0),
    };
  }

  /** Runs a link to another page or tab, remembering where it was followed from. */
  follow(go: () => void): void {
    const from = this.place();
    go();
    const to = this.place();
    if (placeKey(from) === placeKey(to)) return;
    this.restoreScroll = 0;
    this.trail = [...this.trail, from].slice(-20);
  }

  /** A fresh visit from the main menu: nothing to go back to. */
  goto(page: Page): void {
    this.trail = [];
    this.eventsView = null;
    this.eventsTab = 'events';
    this.restoreScroll = 0;
    this.page = page;
  }

  /** Returns to where the last link was followed from. */
  back(): void {
    const p = this.trail.at(-1);
    if (!p) return;
    this.trail = this.trail.slice(0, -1);
    this.aiTab = p.aiTab;
    this.aiCamTab = p.aiCamTab;
    this.aiVehicleTab = p.aiVehicleTab;
    this.aiPeopleTab = p.aiPeopleTab;
    this.aiPersonId = p.aiPersonId;
    this.modelsTab = p.modelsTab;
    this.maximized = p.maximized;
    this.eventsView = p.events;
    this.eventsTab = p.eventsTab;
    this.restoreScroll = p.scroll;
    this.playbackAt = null;
    this.page = p.page;
  }

  /** Set by the Events page: Playback opens at this instant (ms) once. */
  playbackAt = $state<number | null>(null);

  devicesCollapsed = $state(false);
  inspectorOpen = $state(true);
  /** Information on the Live page: name, stream, bitrate and LIVE over each picture, and
   *  the details under it. Off: the pictures alone, and a click shows a camera over the whole area. */
  tileInfo = $state(false);

  /** Recording on this computer (null: not available from this service). */
  recording = $state<RecordingConfig | null>(null);

  /** Re-reads the recording state for the top bar and settings. */
  async loadRecording(): Promise<void> {
    try {
      this.recording = (await this.core?.getRecordingConfig()) ?? null;
    } catch {
      this.recording = null;
    }
  }

  /** Hub page tab: this computer's Hub, or connecting to another Hub. */
  hubTab = $state<HubTab>('hub');

  /** AI page tab (one area each: overview, cameras, counting, …). */
  aiTab = $state<AITab>('overview');
  /** A camera whose monitoring settings the Monitoring page opens at once. */
  /** The camera whose counts are being corrected (CountAdjustDialog). */
  /** The camera report being shown (ReportDialog): of a device, or with no
   *  deviceId of the last add that failed. */
  reportTarget = $state<{ deviceId?: string } | null>(null);
  /** Receive handover (ReceiveHandoverDialog). */
  receiveOpen = $state(false);
  openReceive(): void {
    this.addDeviceOpen = false;
    this.receiveOpen = true;
  }

  /** The device whose login is being shown as a QR code (ExportDeviceDialog). */
  exportDeviceId = $state<string | null>(null);
  countAdjust = $state.raw<{ deviceId: string; channel: number; name: string } | null>(null);
  /** Goes up after a correction, so open numbers reload. */
  countsVersion = $state(0);
  aiConfigure = $state.raw<{ deviceId: string; channel: number } | null>(null);
  aiCamTab = $state<AICamTab>('cameras');
  aiVehicleTab = $state<AIVehicleTab>('counting');
  aiPeopleTab = $state<AIPeopleTab>('people');
  modelsTab = $state<ModelsTab>('models');

  /** Opens the AI page: models, their library, AI providers or the encrypted store. */
  openModels(tab: ModelsTab = 'models'): void {
    this.follow(() => {
      this.modelsTab = tab;
      this.page = 'models';
    });
  }

  /** The person whose history is shown ('': everybody). */
  aiPersonId = $state('');
  /** Opens the history of recognised people, of one person or everybody. */
  openPeople(personId = ''): void {
    this.follow(() => {
      this.aiPersonId = personId;
      this.aiPeopleTab = 'history';
      this.aiTab = 'people';
      this.page = 'ai';
    });
  }

  /** Opens the Monitoring page on a tab. */
  openAI(tab: AITab = 'overview'): void {
    this.follow(() => {
      this.aiTab = tab;
      this.page = 'ai';
    });
  }

  /** Opens the Hub page, on the tab that matches the role unless one is given. */
  /** Set to have the Account page start a VNVR Cloud sign-in. */
  cloudSignInWanted = $state(false);

  openHub(tab?: HubTab): void {
    this.hubTab = tab ?? (this.hub?.role === 'client' ? 'connect' : 'hub');
    this.page = 'hub';
  }

  /** Remote access state (null: a core without remote access). */
  hub = $state<HubStatus | null>(null);
  /** Sessions of devices viewing this Hub, for the "Viewed remotely" tiles. */
  hubSessions = $state<HubSession[]>([]);

  /** Re-reads remote access state, and the sessions while this is a Hub. */
  async loadHub(): Promise<void> {
    if (!this.core) return;
    try {
      this.setHub(await this.core.hubStatus());
      this.hubSessions = this.hub?.role === 'hub' ? await this.core.hubSessions() : [];
    } catch {
      this.hub = null;
      this.hubSessions = [];
    }
  }

  private setHub(s: HubStatus): void {
    this.hub = s;
    // The role badge follows the role without a new hello.
    if (this.hello && this.hello.role !== s.role) this.hello = { ...this.hello, role: s.role };
    if (s.role !== 'hub') this.hubSessions = [];
  }

  /** Remote sessions watching a channel of this Hub right now. */
  remoteViewers(deviceId: string, channel: number): HubSession[] {
    return this.hubSessions.filter((s) => s.tracks.some((t) => t.deviceId === deviceId && t.channel === channel));
  }

  /** Security health check: the last result per device. */
  security = $state<Record<string, DeviceSecurity>>({});
  securityLastRun = $state<string | null>(null);
  securityNextRun = $state<string | null>(null);
  /** Device ids being checked now ('*' for every device). */
  securityChecking = $state<Record<string, boolean>>({});

  private takeSecurity(r: SecurityResult): void {
    for (const d of r.devices ?? []) this.security[d.deviceId] = d;
    if (r.lastRunAt) this.securityLastRun = r.lastRunAt;
    if (r.nextRunAt) this.securityNextRun = r.nextRunAt;
  }

  async loadSecurity(): Promise<void> {
    if (!this.core) return;
    try {
      const r = await this.core.securityReport();
      this.security = {};
      this.takeSecurity(r);
    } catch {
      // An older core without the check: the sections stay hidden.
    }
  }

  /** Runs the check now for one device, or every device. Rejects with the core's error. */
  async checkSecurity(deviceId?: string): Promise<void> {
    if (!this.core) return;
    const k = deviceId ?? '*';
    if (this.securityChecking[k]) return;
    this.securityChecking[k] = true;
    try {
      this.takeSecurity(await this.core.securityAudit(deviceId));
    } finally {
      this.securityChecking[k] = false;
    }
  }

  cameraCount = $derived(this.devices.reduce((n, d) => n + d.channels.length, 0));

  async init(): Promise<void> {
    this.core = await createCore();
    const core = this.core;
    core.onDevicesChanged(() => void this.reloadDevices());
    core.onHubChanged((s) => this.setHub(s));
    core.onHubSessions((list) => (this.hubSessions = this.hub?.role === 'hub' ? list : []));
    core.onSecurityChanged((r) => this.takeSecurity(r));
    // TODO(notification-center): send these to the Notification Center once it exists.
    core.onSecurityAlert((a) =>
      toast(t('Security check: {title} on {device}.', { title: findingCopy(a.finding).title, device: a.deviceName }), {
        kind: 'danger',
        ms: 12000,
        action: { label: t('Show'), run: () => (this.page = 'home') },
      }),
    );
    let savedLayout: Layout = '4';
    try {
      this.hello = await core.hello();
      const [lang, theme, layout, tour, collapsed, inspector, setupDone, tileInfo] = await Promise.all([
        core.getSetting(SettingKey.language),
        core.getSetting(SettingKey.theme),
        core.getSetting(SettingKey.wallLayout),
        core.getSetting(SettingKey.tourSeconds),
        core.getSetting(LayoutKey.devicesCollapsed),
        core.getSetting(LayoutKey.inspectorOpen),
        core.getSetting(SetupKey.done),
        core.getSetting(LayoutKey.tileInfo),
      ]);
      this.setupDone = parseFlag(setupDone, false);
      this.devicesCollapsed = parseFlag(collapsed, false);
      this.inspectorOpen = parseFlag(inspector, true);
      this.tileInfo = parseFlag(tileInfo, false);
      this.theme = parseTheme(theme);
      savedLayout = parseLayout(layout);
      this.tourSeconds = parseTourSeconds(tour);
      this.language = isLanguage(lang) ? lang : systemLanguage();
      this.coreError = null;
    } catch (e) {
      this.coreError = errorText(e);
      this.language = systemLanguage();
    }
    applyTheme(this.theme);
    await loadLanguage(this.language);
    this.openViews(savedLayout);
    void this.syncTray();
    await this.reloadDevices();
    void this.loadRecording();
    void this.core?.systemInfo().then((s) => (clipCopy.possible = !!s.clipBoxes), () => {});
    void this.loadHub();
    void this.loadSecurity();
    void this.loadStats();
    if (!this.coreError && shouldOfferSetup(this.setupDone, this.devices.length)) this.setupOpen = true;
    setInterval(() => void this.loadRecording(), 15000);
    this.ready = true;
  }

  /** Anonymous statistics; null with a core that has none (older, or demo devices). */
  stats = $state<Stats | null>(null);

  async loadStats(): Promise<void> {
    this.stats = (await this.core?.stats().catch(() => null)) ?? null;
  }

  async setStats(enabled: boolean): Promise<void> {
    try {
      this.stats = await this.core!.setStats(enabled);
    } catch (e) {
      toast(errorText(e), { kind: 'danger' });
    }
  }

  /** Setup was finished or skipped once; it then only opens from Help. */
  setupDone = false;

  openSetup(): void {
    this.helpOpen = false;
    this.setupOpen = true;
  }

  /** Closes setup for good (finished or skipped). */
  async finishSetup(): Promise<void> {
    this.setupOpen = false;
    this.setupDone = true;
    await this.save(SetupKey.done, 'true');
  }

  async retry(): Promise<void> {
    this.ready = false;
    await this.init();
  }

  async reloadDevices(): Promise<void> {
    if (!this.core) return;
    try {
      const r = await this.core.listDevicesAndGroups();
      this.devices = soloNames(r.devices);
      this.groups = r.groups;
      this.takeOrder(r.order);
      this.coreError = null;
    } catch (e) {
      this.coreError = errorText(e);
    }
  }

  async setTheme(theme: Theme): Promise<void> {
    this.theme = theme;
    applyTheme(theme);
    await this.save(SettingKey.theme, theme);
  }

  async setLanguage(code: string): Promise<void> {
    if (!isLanguage(code)) return;
    this.language = code;
    await loadLanguage(code);
    void this.syncTray();
    await this.save(SettingKey.language, code);
  }

  async setLayout(layout: Layout): Promise<void> {
    this.layout = layout;
    if (this.wallDevice === null) this.saveView({ layout });
    // Chosen while one recorder is shown: it stays when every camera is shown again.
    this.layoutBeforeDevice = null;
    // The core keeps only the square grids (docs/reference/local-rpc.md): it is the
    // fallback for a first start. A template lives in the view, saved above.
    if ((LAYOUTS as readonly string[]).includes(layout)) await this.save(SettingKey.wallLayout, layout);
  }

  async setTourSeconds(seconds: number): Promise<void> {
    this.tourSeconds = seconds;
    await this.save(SettingKey.tourSeconds, String(seconds));
  }

  setDevicesCollapsed(v: boolean): void {
    this.devicesCollapsed = v;
    void this.save(LayoutKey.devicesCollapsed, String(v));
  }

  setInspectorOpen(v: boolean): void {
    this.inspectorOpen = v;
    void this.save(LayoutKey.inspectorOpen, String(v));
  }

  setTileInfo(v: boolean): void {
    this.tileInfo = v;
    void this.save(LayoutKey.tileInfo, String(v));
  }

  // ---- Live wall ----

  /** Layout on screen: 1 while a channel is maximized. */
  get wallLayout(): Layout {
    return this.maximized ? '1' : this.layout;
  }

  /**
   * The stream a tile plays. Maximizing does not change it, so the tile grows
   * without opening a new stream; HD is one click away in the right panel.
   */
  streamOf(key: ChannelKey): StreamKind {
    const own = this.streamOverride[key];
    if (own) return own;
    if (this.wallCols) return 'sub';
    // A big tile of a template (1+5, centre…) plays the main stream.
    if (this.wallDevice === null) {
      const i = this.wallSlots.indexOf(key);
      if (i >= 0 && isBigTile(this.layout, i % this.perPage)) return 'main';
    }
    return streamFor(this.layout);
  }

  /** Channels of the recorder or camera group shown on its own (Play on it), in order. */
  get deviceKeys(): ChannelKey[] {
    return this.wallUnit(this.wallDevice)?.keys ?? [];
  }

  /**
   * A recorder (device id) or a camera group ('g:' + group id) as one unit of
   * the wall: its name and its cameras. Undefined when it no longer exists.
   */
  wallUnit(id: string | null): { id: string; name: string; keys: ChannelKey[] } | undefined {
    if (id === null) return undefined;
    if (isGroupUnit(id)) {
      const gid = id.slice(GROUP_PREFIX.length);
      const g = this.groups.find((x) => x.id === gid);
      if (!g) return undefined;
      return { id, name: g.name, keys: inOrder(groupCameras(this.devices, g).map((c) => keyOf(c.device.id, c.channel.index)), this.unitOrder[id]) };
    }
    const d = this.device(id);
    return d ? { id, name: d.name, keys: inOrder(d.channels.map((c) => keyOf(d.id, c.index)), this.unitOrder[id]) } : undefined;
  }

  setUnitOrder(id: string, keys: ChannelKey[]): void {
    this.unitOrder = { ...this.unitOrder, [id]: keys };
    store(UNIT_ORDER_KEY, JSON.stringify(this.unitOrder));
    this.sendOrder(id, keys);
  }

  /** The core keeps the order too, so devices paired with this Hub show it.
   *  An older core does not know the method: the order stays in this window. */
  private sendOrder(id: string, keys: ChannelKey[]): void {
    void this.core?.setDeviceOrder(id, keys).catch(() => {});
  }

  private orderSent = false;
  /** The core's order wins. Orders made before the core kept them are sent to it once. */
  private takeOrder(order: Record<string, ChannelKey[]>): void {
    if (!this.orderSent) {
      this.orderSent = true;
      for (const [id, keys] of Object.entries(this.unitOrder)) {
        const have = this.wallUnit(id)?.keys;
        if (order[id] || !have || this.device(id)?.remote) continue;
        const known = keys.filter((k) => have.includes(k));
        if (known.length) this.sendOrder(id, known);
      }
    }
    this.unitOrder = { ...this.unitOrder, ...order };
    store(UNIT_ORDER_KEY, JSON.stringify(this.unitOrder));
  }

  /** Cameras on one page of the wall: the template, plus the rows added below it
   *  (not while one recorder is shown). */
  get perPage(): number {
    return this.wallDevice !== null ? tileCount(this.layout) : pageSize(this.layout, this.extraRows);
  }

  /** Page of the wall (or of the one-recorder view) that holds `key`; -1 when it is not there. */
  wallPageOf(key: ChannelKey, layout: Layout = this.layout): number {
    const i = this.wallDevice !== null ? this.deviceKeys.indexOf(key) : this.wallSlots.indexOf(key);
    const per = this.wallDevice !== null ? tileCount(layout) : pageSize(layout, this.extraRows);
    return i < 0 ? -1 : Math.floor(i / per);
  }

  /** "Add row": one more row of small tiles below the template, on every page. */
  addWallRow(): void {
    if (this.wallDevice !== null || this.extraRows >= MAX_EXTRA_ROWS) return;
    const slots = addRow(this.wallSlots, this.perPage, TEMPLATES[this.layout].cols);
    this.extraRows++;
    this.wallSlots = slots;
    this.saveView({ slots, extraRows: this.extraRows });
  }

  /** Drops added row `row` (0 is the first below the template) when it is empty on every page. */
  removeWallRow(row: number): boolean {
    if (this.wallDevice !== null || row < 0 || row >= this.extraRows) return false;
    const cols = TEMPLATES[this.layout].cols;
    const slots = removeRow(this.wallSlots, this.perPage, cols, tileCount(this.layout) + row * cols);
    if (!slots) return false;
    this.extraRows--;
    this.wallSlots = slots;
    this.saveView({ slots, extraRows: this.extraRows });
    return true;
  }

  /** Puts a channel on the wall (first empty tile of the page on screen, else further on) and shows its page. */
  addToWall(key: ChannelKey): void {
    const { slots, index } = addToSlots(this.wallSlots, key, this.perPage, this.wallCols ? 0 : this.wallPage);
    this.setWallSlots(slots);
    if (!this.wallCols) this.wallPage = Math.floor(index / this.perPage);
  }

  /** Takes a channel off the wall; its tile stays empty. */
  removeFromWall(key: ChannelKey): void {
    if (this.maximized === key) this.toggleMaximize(key);
    if (this.selected === key) this.selected = null;
    this.setWallSlots(removeFromSlots(this.wallSlots, key));
  }

  /** Every camera of a recorder onto the wall, each in the next free tile; shows the first. */
  addDeviceToWall(deviceId: string): void {
    const keys = this.wallUnit(deviceId)?.keys;
    if (!keys?.length) return;
    if (this.wallDevice !== null) this.showAllDevices();
    const { slots, first } = addAllToSlots(this.wallSlots, keys, this.perPage, this.wallCols ? 0 : this.wallPage);
    this.setWallSlots(slots);
    if (!this.wallCols && first >= 0) this.wallPage = Math.floor(first / this.perPage);
  }

  /** Takes every camera of a recorder off the wall. */
  removeDeviceFromWall(deviceId: string): void {
    const gone = new Set(this.wallUnit(deviceId)?.keys ?? []);
    if (this.maximized && gone.has(this.maximized)) this.toggleMaximize(this.maximized);
    if (this.selected && gone.has(this.selected)) this.selected = null;
    this.setWallSlots(trimSlots(this.wallSlots.map((k) => (k && gone.has(k) ? null : k))));
  }

  toggleOriginalAspect(key: ChannelKey): void {
    const next = { ...this.originalAspect };
    if (next[key]) delete next[key];
    else next[key] = true;
    this.originalAspect = next;
    store(ASPECT_KEY, JSON.stringify(next));
  }

  setWallCols(n: number): void {
    this.wallCols = n;
    this.maximized = null;
  }

  /** Pins fill one row at most; pinning one more drops the oldest pin. */
  togglePin(key: ChannelKey): void {
    const max = Math.max(2, this.wallCols || 4);
    const next = this.pinned.includes(key) ? this.pinned.filter((k) => k !== key) : [...this.pinned, key].slice(-max);
    this.pinned = next;
    store(PINNED_KEY, JSON.stringify(next));
  }

  setStream(key: ChannelKey, stream: StreamKind): void {
    this.streamOverride = { ...this.streamOverride, [key]: stream };
  }

  /** Opens a camera in Playback at `at` (default: one minute ago, to see what just happened). */
  openPlayback(key: ChannelKey, at = Date.now() - 60e3): void {
    this.follow(() => {
      this.pick(key);
      this.playbackAt = at;
      this.page = 'playback';
    });
  }

  /** The search Playback opens with, once. */
  playbackSearch = $state<PlaybackSearch | null>(null);
  /** Opens Playback with its AI search: what it found, colours or plates. */
  openPlaybackSearch(tab: PlaybackSearch): void {
    this.follow(() => {
      this.playbackSearch = tab;
      this.page = 'playback';
    });
  }

  /** Changes the grid, keeping the selected (or given) camera on screen. */
  changeLayout(l: Layout, anchor: ChannelKey | null = this.selected): void {
    this.maximized = null;
    if (this.wallCols) this.setWallCols(0);
    void this.setLayout(l);
    this.wallPage = Math.max(0, anchor ? this.wallPageOf(anchor, l) : 0);
  }

  /** Full screen for the maximized (or selected) camera; leaving it keeps the camera maximized. */
  toggleFullscreen(key: ChannelKey | null = this.maximized ?? this.selected): void {
    if (this.fullscreen) {
      this.fullscreen = false;
      void setFullscreen(false);
      return;
    }
    if (!key) return;
    if (this.maximized !== key) this.toggleMaximize(key);
    this.fullscreen = true;
    void setFullscreen(true);
  }

  /** Shows a grid or a camera in its own window, for a second screen. */
  async openMonitor(target: MonitorTarget): Promise<void> {
    try {
      await openMonitorWindow(monitorQuery(target), t('VNVR: second screen'));
    } catch (e) {
      toast(errorText(e), { kind: 'danger' });
    }
  }

  /** The views as saved now: the second-screen window follows edits made in the main one. */
  storedViews(): WallView[] {
    return parseViews(readJson(VIEWS_KEY));
  }

  /** The camera detail's ‹ ›: the next or previous camera of the same recorder, still maximized. */
  stepMaximized(delta: number): void {
    const key = this.maximized;
    if (!key) return;
    const d = this.lookup(key).device;
    const next = d ? siblingKey(d.channels, key, delta) : null;
    if (!next || next === key) return;
    this.selected = next;
    const page = this.wallPageOf(next);
    if (!this.wallCols && page >= 0) this.wallPage = page;
    this.maximized = next;
  }

  toggleMaximize(key: ChannelKey | null = this.selected): void {
    if (!key) return;
    if (this.maximized) {
      if (this.fullscreen) this.toggleFullscreen();
      this.maximized = null;
    } else {
      this.selected = key;
      const page = this.wallPageOf(key);
      if (!this.wallCols && page >= 0) this.wallPage = page;
      this.maximized = key;
    }
  }

  /**
   * Plays one recorder on its own: the wall shows only its channels, on the
   * smallest grid that holds them (16 at most, more pages after that). The
   * grid chosen for it is not saved; showing every camera again restores the
   * user's own grid.
   */
  playDevice(deviceId: string): void {
    const unit = this.wallUnit(deviceId);
    if (!unit || unit.keys.length === 0) return;
    if (this.fullscreen) this.toggleFullscreen();
    this.maximized = null;
    if (this.wallCols) this.setWallCols(0);
    if (this.wallDevice === null) this.layoutBeforeDevice = this.layout;
    this.wallDevice = deviceId;
    this.layout = layoutFor(unit.keys.length);
    this.wallPage = 0;
    this.selected = unit.keys.find((k) => this.lookup(k).channel?.online) ?? unit.keys[0];
  }

  /** Leaves the one-recorder view: every camera again, on the user's own grid. */
  showAllDevices(): void {
    if (this.wallDevice === null) return;
    const anchor = this.selected;
    this.wallDevice = null;
    if (this.layoutBeforeDevice) this.layout = this.layoutBeforeDevice;
    this.layoutBeforeDevice = null;
    this.maximized = null;
    this.wallPage = Math.max(0, anchor && !this.wallCols ? this.wallPageOf(anchor) : 0);
  }

  /**
   * Shows a channel on the Live wall and selects it.
   * - `add` (the + beside a camera in the device list): puts it on the user's
   *   wall if it is not there.
   * - Otherwise (a click in the device list, Home, events, AI): a camera on
   *   the wall is brought into view; one that is not is shown alone (single
   *   view) without changing the wall.
   * While one camera is maximized, the picked one takes its place.
   */
  pick(key: ChannelKey, add = false): void {
    if (this.wallDevice !== null && !this.deviceKeys.includes(key)) this.showAllDevices();
    if (add && this.wallDevice === null) this.addToWall(key);
    this.selected = key;
    const page = this.wallPageOf(key);
    if (page >= 0) {
      if (!this.wallCols) this.wallPage = page;
      if (this.maximized) this.maximized = key;
    } else {
      this.maximized = key;
    }
  }

  /**
   * Reports a tile's playback state. `owner` identifies the tile, so a tile that
   * unmounts after its replacement mounted (same channel) cannot clear the new state.
   */
  setLiveStatus(key: ChannelKey, status: LiveStatus | null, owner: object): void {
    untrack(() => {
      if (status === null) {
        if (this.statusOwner.get(key) !== owner) return;
        this.statusOwner.delete(key);
      } else {
        this.statusOwner.set(key, owner);
      }
      // Per-key writes on the state proxy: copying the whole map here could
      // start from a stale snapshot when several tiles report in one flush.
      if ((this.liveStatus[key] ?? null) === status) return;
      if (status) this.liveStatus[key] = status;
      else delete this.liveStatus[key];
    });
  }


  markPtzUnavailable(key: ChannelKey): void {
    this.ptzUnavailable[key] = true;
  }

  /** Device and channel behind a key, if they still exist. */
  lookup(key: ChannelKey | null) {
    if (!key) return { device: undefined, channel: undefined };
    const { deviceId, channel } = parseKey(key);
    const device = this.device(deviceId);
    return { device, channel: device?.channels.find((c) => c.index === channel) };
  }

  /** Opens Add device; with a group, a camera added goes straight into it. */
  openAddDevice(tab: 'scan' | 'manual' | 'cloud' | 'webcam' | 'many' = 'scan', groupId = '', to: 'here' | 'hub' = 'here'): void {
    this.addDeviceTab = tab;
    this.addDeviceTo = to;
    this.addDeviceGroupId = groupId;
    this.addDeviceOpen = true;
  }

  openSettings(tab: SettingsTab = 'general'): void {
    this.settingsTab = tab;
    this.page = 'settings';
  }

  setWallSlots(slots: Slots): void {
    this.wallSlots = slots;
    this.saveView({ slots });
  }

  // ---- Saved views ----

  /**
   * Loads the saved views at start. The first run, and a wall saved before
   * views existed, become "View 1" with the grid from settings.
   */
  openViews(layout: Layout): void {
    let views = parseViews(readJson(VIEWS_KEY));
    if (views.length === 0) {
      const old = parseViews([{ id: newId(), name: t('View {number}', { number: 1 }), layout, slots: readJson(SLOTS_KEY) }]);
      views = old;
    }
    this.views = views;
    const def = globalThis.localStorage?.getItem(DEFAULT_VIEW_KEY) ?? '';
    this.defaultViewId = views.some((v) => v.id === def) ? def : '';
    const id = this.defaultViewId || (globalThis.localStorage?.getItem(VIEW_KEY) ?? '');
    this.showView(views.find((v) => v.id === id) ?? views[0]);
    this.storeViews();
  }

  private showView(v: WallView): void {
    this.viewId = v.id;
    this.layout = v.layout;
    this.extraRows = v.extraRows;
    this.wallSlots = v.slots;
    this.wallPage = 0;
    this.maximized = null;
    this.selected = null;
    store(VIEW_KEY, v.id);
  }

  /** Writes the wall into the view on screen. */
  private saveView(change: Partial<Pick<WallView, 'layout' | 'slots' | 'extraRows'>>): void {
    const i = this.views.findIndex((v) => v.id === this.viewId);
    if (i < 0) return;
    this.views[i] = { ...this.views[i], ...change };
    this.storeViews();
  }

  private storeViews(): void {
    store(VIEWS_KEY, JSON.stringify(this.views));
  }

  get currentView(): WallView | undefined {
    return this.views.find((v) => v.id === this.viewId);
  }

  switchView(id: string): void {
    const v = this.views.find((x) => x.id === id);
    if (!v || v.id === this.viewId) return;
    if (this.fullscreen) this.toggleFullscreen();
    this.wallDevice = null;
    this.layoutBeforeDevice = null;
    if (this.wallCols) this.setWallCols(0);
    this.showView(v);
  }

  /** Sets (or, for the default one, clears) the view Live opens with. */
  toggleDefaultView(id: string): void {
    this.defaultViewId = this.defaultViewId === id ? '' : id;
    store(DEFAULT_VIEW_KEY, this.defaultViewId);
  }

  /** Coming to Live: the default view, unless it is already on screen. */
  private openDefaultView(): void {
    if (this.defaultViewId && this.defaultViewId !== this.viewId) this.switchView(this.defaultViewId);
  }

  /** A new, empty view on the current grid, shown at once. */
  createView(): void {
    let n = this.views.length + 1;
    const names = new Set(this.views.map((v) => v.name));
    while (names.has(t('View {number}', { number: n }))) n++;
    const v: WallView = { id: newId(), name: t('View {number}', { number: n }), layout: this.layoutBeforeDevice ?? this.layout, slots: [], extraRows: 0 };
    this.views = [...this.views, v];
    this.storeViews();
    this.switchView(v.id);
  }

  renameView(id: string, name: string): void {
    const clean = name.trim().slice(0, 60);
    const i = this.views.findIndex((v) => v.id === id);
    if (!clean || i < 0) return;
    this.views[i] = { ...this.views[i], name: clean };
    this.storeViews();
  }

  /** Deletes a view; the last one cannot be deleted. */
  deleteView(id: string): void {
    if (this.views.length < 2) return;
    const i = this.views.findIndex((v) => v.id === id);
    if (i < 0) return;
    const next = this.views.filter((v) => v.id !== id);
    this.views = next;
    if (this.defaultViewId === id) this.toggleDefaultView(id);
    this.storeViews();
    if (id === this.viewId) {
      this.viewId = '';
      this.switchView(next[Math.max(0, i - 1)].id);
    }
  }

  /** Opens the edit form of a device (Live list, tile, Settings). */
  openEditDevice(deviceId: string): void {
    const d = this.device(deviceId);
    if (d && this.canEditDevice(d)) this.editDeviceId = deviceId;
  }

  /** A device of a Hub is edited there, by who may manage it. */
  canEditDevice(d: Device): boolean {
    return !d.remote || !hubManageBlock(this.hub);
  }

  /** Opens the camera group dialog: rename a group, or make one (moving these cameras in). */
  openGroupDialog(target: GroupDialogTarget = {}): void {
    this.groupDialog = target;
  }

  group(id: string | undefined): DeviceGroup | undefined {
    return id ? this.groups.find((g) => g.id === id) : undefined;
  }

  device(id: string): Device | undefined {
    return this.devices.find((d) => d.id === id);
  }

  private async save(key: string, value: string): Promise<void> {
    try {
      await this.core?.setSetting(key, value);
    } catch (e) {
      this.coreError = errorText(e);
    }
  }

  private async syncTray(): Promise<void> {
    void currentLanguage();
    try {
      await setTrayLabels(t('Show VNVR'), t('Quit'));
    } catch {
      // The tray is a convenience; never block the interface on it.
    }
  }
}

// The wall used to be every camera in order ('vnvr.wall.order'); the user's
// own wall starts empty. 'vnvr.wall.slots' held one wall before views existed
// and is read once, into the first view.
const SLOTS_KEY = 'vnvr.wall.slots';
const VIEWS_KEY = 'vnvr.wall.views';
const VIEW_KEY = 'vnvr.wall.view';
const DEFAULT_VIEW_KEY = 'vnvr.wall.defaultView';
const PINNED_KEY = 'vnvr.wall.pinned';
const ASPECT_KEY = 'vnvr.wall.original';
const UNIT_ORDER_KEY = 'vnvr.wall.unitOrder';

function loadOrders(key: string): Record<string, string[]> {
  try {
    const v = JSON.parse(globalThis.localStorage?.getItem(key) ?? '{}');
    if (!v || typeof v !== 'object' || Array.isArray(v)) return {};
    return Object.fromEntries(Object.entries(v).filter(([, x]) => Array.isArray(x) && x.every((k) => typeof k === 'string'))) as Record<string, string[]>;
  } catch {
    return {};
  }
}

function loadMap(key: string): Record<string, boolean> {
  try {
    const v = JSON.parse(globalThis.localStorage?.getItem(key) ?? '{}');
    return v && typeof v === 'object' && !Array.isArray(v) ? Object.fromEntries(Object.entries(v).filter(([, x]) => x === true)) as Record<string, boolean> : {};
  } catch {
    return {};
  }
}

function store(key: string, value: string): void {
  try {
    globalThis.localStorage?.setItem(key, value);
  } catch {
    // ignore
  }
}

function loadList(key: string): string[] {
  try {
    const v = JSON.parse(globalThis.localStorage?.getItem(key) ?? '[]');
    return Array.isArray(v) ? v.filter((x) => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

function readJson(key: string): unknown {
  try {
    return JSON.parse(globalThis.localStorage?.getItem(key) ?? 'null');
  } catch {
    return null;
  }
}

function newId(): string {
  return globalThis.crypto?.randomUUID?.() ?? `v${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`;
}

export const app = new AppState();
