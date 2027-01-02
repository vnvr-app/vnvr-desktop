// Typed client for the local RPC contract. The transport underneath is either
// the Tauri shell (src/core/tauri.ts) or the mock core (src/core/mock).

import {
  type Flow,
  type FlowCalls,
  type FlowCfg,
  type FlowSent,
  type PythonProject,
  type PythonState,
  type PythonTried,
  type FlowCam,
  type FlowProgress,
  type FlowRun,
  type FlowsList,
  type FlowState,
  type FlowStep, type SpeechService, type SpeechSettings, type SpeechVoice,
  type HandoverCode,
  type HandoverPreview,
  type HandoverResult,
  type AIModule,
  type VisitAlerts,
  ErrorCode,
  PROTOCOL_VERSION,
  type AddDeviceParams,
  type ClipBoxes,
  type ClipBoxesState,
  type DiagDebug,
  type Stats,
  type DiagReport,
  type DiagReportParams,
  type DeviceGroup,
  type GroupChannel,
  type NetHost,
  type ToolsConnectParams,
  type ToolsConnectResult,
  type ToolsActivateParams,
  type ToolsActivateResult,
  type ToolsSpeedState,
  type ConfigCheck,
  type DiscoveryNetworkParams,
  type DiscoveryNetworkResult,
  type ConfigSection,
  type ConfigSetParams,
  type ConfigSetResult,
  type DeviceConfig,
  type FollowState,
  type AISettings,
  type AISettingsPatch,
  type AlertCheck,
  type Outage,
  type OutageConfig,
  type Outages,
  type AlertPart,
  type AlertScope,
  type StoredAlertRule,
  type AIDownload,
  type AIChannelSwitch,
  type AIDetector,
  type AIDraft,
  type AIDraftTry,
  type AIDraftTryParams,
  type AIOwnModel,
  type AIAddProgress,
  type AICloud,
  type McpKey,
  type McpState,
  type AICloudAnswer,
  type AICloudCheck,
  type AICloudServiceParams,
  type AIMarket,
  type AIPackParams,
  type AIHttpParams,
  type AITracks, type AIStatus,
  type AILiveStart,
  type AITestResult,
  type DeviceSecurity,
  type SecurityAction,
  type SecurityAlert,
  type SecurityResult,
  type LocalRecording,
  type LocalRecordingSettings,
  type LocalRecordingPatch,
  type PictureKind,
  type RecordingConfig,
  type RecordingConfigPatch,
  type RecordingFolderCheck,
  type RecordingLogin,
  type WebcamList,
  type StorageInfo,
  type StreamKind,
  type AISearchParams,
  type AISearchResult,
  type AIStatsParams,
  type AICountsAdjustParams,
  type DeviceExportQR,
  type AIRuleType,
  type AIViolation,
  type AIViolationStatus,
  type AIViolationsListParams,
  type AIViolationsListResult,
  type AIObjectsListParams,
  type AIObjectsPage,
  type SeenObject,
  type SeenRecentParams,
  type SeenScene,
  type AIPlatesRecentParams,
  type PlateLogParams,
  type PlateLogPage,
  type PictureFolder,
  type AIPlatesRecentResult,
  type AIPlatesSearchParams,
  type AIPlateClassesResult,
  type Gate,
  type GateWebhook,
  type VisitQuery,
  type ExportFile,
  type BackupConfig,
  type BackupInfo,
  type BackupDriveKind,
  type BackupDriveParams,
  type OffsiteConfig,
  type OffsiteQuery,
  type OffsiteStatus,
  type ExportFormat,
  type FleetVehicle,
  type PlateClasses,
  type AIPlatesSearchResult,
  type AIStatsResult,
  type AILabFrame,
  type AILabOpenParams,
  type AILabPreview,
  type AILabResult,
  type AILabSettings,
  type AILabStatus,
  type Appearance,
  type ScanProgress,
  type PersonActions,
  type NotifyConfig,
  type NotifyLinkState,
  type NotifyChat,
  type NotifyIdentity,
  type NotifyIdentitySet,
  type NotifySignIn,
  type WebhookConfigSet,
  type Device,
  type DeviceEventsInfo,
  type DeviceEvent,
  type EventsListParams,
  type Found,
  type HelloResult,
  type LiveOpenParams,
  type LiveTicket,
  type PlaybackOpenParams,
  type Recording,
  type SavedFile,
  type RecordingsSearchParams,
  type Method,
  type Notification,
  type ParamsOf,
  type PtzMoveParams,
  type ResultOf,
  type Snapshot,
  type StreamStateNotice,
  type NoticeItem,
  type NoticeList,
  type SystemInfo,
  type HubChan,
  type HubCloud,
  type HubClient,
  type HubConfigSet,
  type HubRole,
  type HubSession,
  type HubStatus,
  type PairingState,
  type AccessEntry,
  type AuditEntry,
  type AuditQuery,
  type AuditVerify,
  type BulkAddParams,
  type BulkJob,
  type Checklist,
  type ConnectPreview,
  type DeviceTime,
  type DeviceUpdate,
  type InstallerStatus,
} from './types.ts';

export interface Transport {
  /** Sends one request and resolves with its result; rejects with an `{code, message}` error. */
  call(method: string, params: unknown): Promise<unknown>;
  /** Subscribes to core notifications. Returns an unsubscribe function. */
  subscribe(fn: (n: Notification) => void): () => void;
}

/** A copy without the reactive wrapper the interface keeps its lists in. */
const plain = ({ deviceId, channel }: GroupChannel): GroupChannel => ({ deviceId, channel });

export class RpcError extends Error {
  readonly code: number;
  /** Values for the placeholders of `message` (an English t() key), when the core sends them. */
  readonly data?: Record<string, string | number>;
  constructor(code: number, message: string, data?: Record<string, string | number>) {
    super(message);
    this.name = 'RpcError';
    this.code = code;
    if (data) this.data = data;
  }

  /** Normalises whatever a transport threw into an RpcError. */
  static from(e: unknown): RpcError {
    if (e instanceof RpcError) return e;
    if (e && typeof e === 'object' && 'code' in e && 'message' in e) {
      const { code, message, data } = e as { code: unknown; message: unknown; data?: unknown };
      if (typeof code === 'number' && typeof message === 'string') return new RpcError(code, message, placeholders(data));
    }
    if (typeof e === 'string') return new RpcError(ErrorCode.CoreUnavailable, e);
    return new RpcError(ErrorCode.CoreUnavailable, 'Cannot reach the VNVR service.');
  }
}

export const CLIENT_NAME = 'vnvr-desktop/0.1.0';

export class CoreClient {
  readonly transport: Transport;
  constructor(transport: Transport) {
    this.transport = transport;
  }

  async call<M extends Method>(method: M, params: ParamsOf<M>): Promise<ResultOf<M>> {
    try {
      return (await this.transport.call(method, params)) as ResultOf<M>;
    } catch (e) {
      throw RpcError.from(e);
    }
  }

  /** The installer's site book (internal/app/site.go), typed by its caller (lib/site). */
  async site<T>(method: string, params: object = {}): Promise<T> {
    try {
      return (await this.transport.call(`site.${method}` as Method, params as never)) as T;
    } catch (e) {
      throw RpcError.from(e);
    }
  }

  /**
   * In the desktop app the shell has already sent `hello` with the local token
   * (the webview never reads the token file) and answers this from its cache.
   */
  hello(): Promise<HelloResult> {
    return this.call('hello', { proto: PROTOCOL_VERSION, client: CLIENT_NAME, token: '' });
  }

  async listDevices(): Promise<Device[]> {
    return (await this.listDevicesAndGroups()).devices;
  }

  /** Devices and this computer's camera groups (none from an older core). */
  async listDevicesAndGroups(): Promise<{ devices: Device[]; groups: DeviceGroup[]; order: Record<string, string[]> }> {
    const r = await this.call('devices.list', {});
    return { devices: r.devices ?? [], groups: r.groups ?? [], order: r.order ?? {} };
  }

  /** Saves how the cameras of a recorder or group are arranged; paired devices list them the same way. */
  async setDeviceOrder(unitId: string, keys: string[]): Promise<void> {
    await this.call('devices.order.set', { unitId, keys });
  }

  async addGroup(name: string, deviceIds: string[] = [], channels: GroupChannel[] = []): Promise<DeviceGroup> {
    return (await this.call('groups.add', { name, ...(deviceIds.length ? { deviceIds } : {}), ...(channels.length ? { channels: channels.map(plain) } : {}) })).group;
  }

  async renameGroup(groupId: string, name: string): Promise<DeviceGroup> {
    return (await this.call('groups.update', { groupId, name })).group;
  }

  /** Name of a group and the channels of recorders in it (replaces them). */
  async updateGroup(groupId: string, name: string, channels: GroupChannel[]): Promise<DeviceGroup> {
    return (await this.call('groups.update', { groupId, name, channels: channels.map(plain) })).group;
  }

  async removeGroup(groupId: string): Promise<void> {
    await this.call('groups.remove', { groupId });
  }

  webcams(): Promise<WebcamList> {
    return this.call('webcams.list', {});
  }

  async addDevice(p: AddDeviceParams): Promise<Device> {
    return (await this.call('devices.add', stripEmpty(p))).device;
  }

  /** Shows the receive code and waits for a package on the local network. */
  receiveStart(p: { long?: boolean; fresh?: boolean } = {}): Promise<HandoverCode> {
    return this.call('handover.receive.start', p);
  }

  /** Stops waiting on the network; the code stays valid. */
  async receiveStop(): Promise<void> {
    await this.call('handover.receive.stop', {});
  }

  /** Opens a pasted vnvr://handover link or the content of a .vnvrh file. */
  receiveOpen(data: string): Promise<HandoverPreview> {
    return this.call('handover.receive.open', { data });
  }

  async receivePreview(): Promise<HandoverPreview | null> {
    return (await this.call('handover.receive.preview', {})).preview ?? null;
  }

  receiveApply(importId: string, plan: string, include: string[] = []): Promise<HandoverResult> {
    return this.call('handover.receive.apply', include.length ? { importId, plan, include } : { importId, plan });
  }

  async receiveDiscard(): Promise<void> {
    await this.call('handover.receive.discard', {});
  }

  /** A package arrived, or the receive code ran out. */
  onReceiveChanged(fn: () => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'handover.receive.changed') fn();
    });
  }

  async removeDevice(deviceId: string): Promise<void> {
    await this.call('devices.remove', { deviceId });
  }

  /** Removes channels of a recorder, or brings every removed one back. */
  async setDeviceChannels(deviceId: string, p: { remove?: number[]; restore?: boolean }): Promise<Device> {
    return (await this.call('devices.channels.set', { deviceId, ...p })).device;
  }

  /** What relies on the events the device itself sends. */
  deviceEvents(deviceId: string): Promise<DeviceEventsInfo> {
    return this.call('devices.events.get', { deviceId });
  }

  /** Turns the events the device itself sends on or off, at once. */
  async setDeviceEvents(deviceId: string, on: boolean): Promise<Device> {
    return (await this.call('devices.events.set', { deviceId, on })).device;
  }

  async refreshDevice(deviceId: string): Promise<Device> {
    return (await this.call('devices.refresh', { deviceId })).device;
  }

  async scan(timeoutMs?: number): Promise<Found[]> {
    const params = timeoutMs === undefined ? {} : { timeoutMs: Math.min(Math.max(timeoutMs, 0), 10000) };
    return (await this.call('discovery.scan', params)).found ?? [];
  }

  openLive(p: LiveOpenParams): Promise<LiveTicket> {
    return this.call('live.open', p);
  }

  async closeLive(trackId: string): Promise<void> {
    await this.call('live.close', { trackId });
  }

  async searchRecordings(p: RecordingsSearchParams): Promise<Recording[]> {
    return (await this.call('recordings.search', p)).recordings ?? [];
  }

  talkOpen(deviceId: string, channel: number): Promise<{ talkId: string; sampleRate: number }> {
    return this.call('talk.open', { deviceId, channel });
  }

  async talkData(talkId: string, data: string): Promise<void> {
    await this.call('talk.data', { talkId, data });
  }

  async talkClose(talkId: string): Promise<void> {
    await this.call('talk.close', { talkId });
  }

  /** Replays recordings from p.start; close the track with closeLive. */
  openPlayback(p: PlaybackOpenParams): Promise<LiveTicket> {
    return this.call('playback.open', p);
  }

  /** Starts saving what a live or playback track carries into an MP4 file. */
  clipStart(trackId: string, boxes?: ClipBoxes): Promise<{ clipId: string; path: string }> {
    return this.call('clip.start', { trackId, ...(boxes ? { boxes } : {}) });
  }

  /** boxes: the copy with the AI's boxes is being made (onClipBoxes). */
  clipStop(clipId: string): Promise<{ path: string; bytes: number; sha256?: string; boxes?: boolean }> {
    return this.call('clip.stop', { clipId });
  }

  async clipBoxesCancel(clipId: string): Promise<void> {
    await this.call('clip.boxes.cancel', { clipId });
  }

  onClipBoxes(fn: (s: ClipBoxesState) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'clip.boxes' && n.params) fn(n.params);
    });
  }

  /** Saves a JPEG or PNG (base64, no data: prefix) in the user's pictures. */
  saveImage(deviceId: string, channel: number, data: string): Promise<SavedFile> {
    return this.call('image.save', { deviceId, channel, data });
  }

  snapshot(deviceId: string, channel: number): Promise<Snapshot> {
    return this.call('snapshot.get', { deviceId, channel });
  }

  /** A camera report to send to the VNVR team (diagnostics, nothing private). */
  async diagReport(p: DiagReportParams): Promise<DiagReport> {
    return this.call('diag.report', stripEmpty(p));
  }

  async diagDebug(): Promise<DiagDebug> {
    return this.call('diag.debug.get', {});
  }

  async setDiagDebug(on: boolean): Promise<DiagDebug> {
    return this.call('diag.debug.set', { on });
  }

  stats(): Promise<Stats> {
    return this.call('stats.get', {});
  }

  setStats(enabled: boolean): Promise<Stats> {
    return this.call('stats.set', { enabled });
  }

  /** Returns null when the key is not set. */
  async getSetting(key: string): Promise<string | null> {
    try {
      const { value } = await this.call('settings.get', { key });
      return value === undefined || value === '' ? null : value;
    } catch (e) {
      if (e instanceof RpcError && e.code === ErrorCode.NotFound) return null;
      throw e;
    }
  }

  async setSetting(key: string, value: string): Promise<void> {
    await this.call('settings.set', { key, value });
  }

  /**
   * Moves a PTZ camera at the given speeds (-1..1). Resend at least every 300 ms
   * while the user holds the control; the core stops on its own after 500 ms.
   */
  async ptzMove(p: PtzMoveParams): Promise<void> {
    const clamp = (v: number) => Math.max(-1, Math.min(1, Number.isFinite(v) ? v : 0));
    await this.call('ptz.move', { ...p, pan: clamp(p.pan), tilt: clamp(p.tilt), zoom: clamp(p.zoom) });
  }

  async ptzStop(deviceId: string, channel: number): Promise<void> {
    await this.call('ptz.stop', { deviceId, channel });
  }

  async ptzPreset(deviceId: string, channel: number, preset: number): Promise<void> {
    await this.call('ptz.preset.goto', { deviceId, channel, preset });
  }

  onDevicesChanged(fn: () => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'devices.changed') fn();
    });
  }

  /** Events that started in [from, to), newest first. */
  async listEvents(p: EventsListParams): Promise<DeviceEvent[]> {
    return (await this.call('events.list', stripEmpty(p))).events ?? [];
  }

  /** The picture stored for an event (event.snapshot is true). */
  eventSnapshot(id: number): Promise<Snapshot> {
    return this.call('events.snapshot', { id });
  }

  /** Searches recordings: answers from what was analysed, scans the rest (jobId). */
  aiSearch(p: AISearchParams): Promise<AISearchResult> {
    return this.call('ai.search', p);
  }

  /** The table of AI rule types, ready and announced. */
  async aiRuleTypes(): Promise<AIRuleType[]> {
    return (await this.call('ai.rules.types', {})).types ?? [];
  }

  /** Violations found by AI rules, newest first. */
  aiViolations(p: AIViolationsListParams = {}): Promise<AIViolationsListResult> {
    return this.call('ai.violations.list', p);
  }

  /** Confirms or dismisses a violation ('new' puts it back to review). */
  reviewViolation(id: number, status: AIViolationStatus, note?: string): Promise<AIViolation> {
    return this.call('ai.violations.review', { id, status, ...(note ? { note } : {}) });
  }

  /** The whole frame at a violation (pictures & 1). */
  violationPicture(id: number): Promise<Snapshot> {
    return this.call('ai.violations.picture', { id });
  }

  /** Finds licence plates read by VNVR AI: exact, prefix, fuzzy or pattern. */
  aiPlatesSearch(p: AIPlatesSearchParams): Promise<AIPlatesSearchResult> {
    return this.call('ai.plates.search', p);
  }

  /** The plate log: every vehicle kept, of all cameras, filtered, newest first. */
  plateLog(p: PlateLogParams): Promise<PlateLogPage> {
    return this.call('ai.plates.log', p);
  }

  /** Vehicles whose plates were read last, newest first. */
  recentPlates(p: AIPlatesRecentParams): Promise<AIPlatesRecentResult> {
    return this.call('ai.plates.recent', p);
  }
  /** Another vehicle was read. */
  onPlates(fn: () => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.plates.changed') fn();
    });
  }

  /** What plate colours mean here (a country's preset, custom classes, or none). */
  plateClasses(): Promise<AIPlateClassesResult> {
    return this.call('ai.plates.classes.get', {});
  }

  /** Sets the plate classes (this computer only; audited). */
  setPlateClasses(c: PlateClasses): Promise<AIPlateClassesResult> {
    return this.call('ai.plates.classes.set', c);
  }

  /** Counts of people and vehicles per hour or day (the overview). */
  aiStats(p: AIStatsParams): Promise<AIStatsResult> {
    return this.call('ai.stats', p);
  }

  /** A device's login as the code a phone app scans (this computer only). */
  exportDeviceQr(deviceId: string): Promise<DeviceExportQR> {
    return this.call('devices.exportQr', { deviceId });
  }

  /** Corrects today's in/out numbers of a camera (this computer only). */
  async adjustCounts(p: AICountsAdjustParams): Promise<void> {
    await this.call('ai.counts.adjust', p);
  }

  /** People and vehicles, with colours and a thumb. */
  aiObjects(p: AIObjectsListParams): Promise<AIObjectsPage> {
    return this.call('ai.objects.list', p);
  }

  /** What these cameras saw last, newest first. */
  recentSeen(p: SeenRecentParams): Promise<{ seen: SeenObject[]; more?: boolean }> {
    return this.call('ai.seen.recent', p);
  }

  /** The camera's whole view when object id was seen best; only the last few hundred have one. */
  seenScene(id: number): Promise<SeenScene> {
    return this.call('ai.seen.scene', { id });
  }
  /** Somebody or something went past a camera. */
  onSeen(fn: (n: { deviceId: string; channel: number }) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.seen.new' && n.params) fn(n.params);
    });
  }

  scanStatus(jobId: string): Promise<ScanProgress> {
    return this.call('ai.scan.status', { jobId });
  }

  async scanList(): Promise<ScanProgress[]> {
    return (await this.call('ai.scan.list', {})).jobs;
  }

  /** Ask for (or stop wanting) one Telegram/Zalo message when the scan ends. */
  async scanNotify(jobId: string, notify: boolean): Promise<boolean> {
    return (await this.call('ai.scan.notify', { jobId, notify })).sent;
  }

  async cancelScan(jobId: string): Promise<void> {
    await this.call('ai.scan.cancel', { jobId });
  }

  /**
   * Live search: the core detects people and vehicles on these cameras from
   * now on, even where AI is off, until liveStop or the connection closes.
   */
  liveStart(channels: { deviceId: string; channel: number }[], kinds?: ('person' | 'vehicle')[], notify = false): Promise<AILiveStart> {
    return this.call('ai.live.start', { channels, ...(kinds?.length ? { kinds } : {}), ...(notify ? { notify } : {}) });
  }

  async liveStop(watchId: string): Promise<void> {
    await this.call('ai.live.stop', { watchId });
  }

  /** The live searches still running for this app (one ends when the core restarts). */
  async liveList(): Promise<string[]> {
    return (await this.call('ai.live.list', {})).watchIds;
  }

  /** The picture of a search result (appearance.picture is true). */
  appearancePicture(id: number): Promise<Snapshot> {
    return this.call('ai.appearance.picture', { id });
  }

  onAIResult(fn: (r: { jobId: string; appearance: Appearance }) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.result' && n.params) fn(n.params);
    });
  }

  onScanProgress(fn: (p: ScanProgress) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.scan.progress' && n.params) fn(n.params);
    });
  }

  // ---- AI video lab ----

  /** Copies a video file or records a stream into a lab job; it is "ready" when the video is here. */
  labOpen(p: AILabOpenParams): Promise<AILabStatus> {
    return this.call('ai.lab.open', p);
  }

  /** The first frame of an open video and a URL that plays it. */
  labPreview(id: string): Promise<AILabPreview> {
    return this.call('ai.lab.preview', { id });
  }

  /** Analyses an open video with a camera's settings (again, with other settings, drops the last result). */
  labStart(id: string, s: AILabSettings): Promise<AILabStatus> {
    return this.call('ai.lab.start', { id, ...s });
  }

  /** Stops the analysis running; the video stays. */
  async labStop(id: string): Promise<void> {
    await this.call('ai.lab.stop', { id });
  }

  labStatus(id: string): Promise<AILabStatus> {
    return this.call('ai.lab.status', { id });
  }

  async labList(): Promise<AILabStatus[]> {
    return (await this.call('ai.lab.list', {})).jobs;
  }

  /** Stops the job and deletes its video and results. */
  async labCancel(id: string): Promise<void> {
    await this.call('ai.lab.cancel', { id });
  }

  /** Deletes the job, its video and results. */
  async labClose(id: string): Promise<void> {
    await this.call('ai.lab.close', { id });
  }

  labResult(id: string): Promise<AILabResult> {
    return this.call('ai.lab.result', { id });
  }

  async labFrames(id: string, from?: number, to?: number): Promise<AILabFrame[]> {
    return (await this.call('ai.lab.frames', stripEmpty({ id, from, to }))).frames;
  }

  /** Crop n of an object (0 first sighting, then best, then last). */
  labPicture(id: string, object: number, n: number): Promise<Snapshot> {
    return this.call('ai.lab.picture', { id, object, n });
  }

  /** Saves an export (.csv or .json) in VNVR's media folder, "AI lab"; returns where. */
  async labSave(name: string, text: string): Promise<string> {
    return (await this.call('ai.lab.save', { name, text })).path;
  }

  onLabProgress(fn: (s: AILabStatus) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.lab.progress' && n.params) fn(n.params);
    });
  }

  /** VNVR's own detection settings for a channel. */
  getAISettings(deviceId: string, channel: number): Promise<AISettings> {
    return this.call('ai.settings.get', { deviceId, channel });
  }

  /** Turns VNVR's own detection on or off for a channel. */
  setAISettings(deviceId: string, channel: number, enabled: boolean): Promise<AISettings> {
    return this.call('ai.settings.set', { deviceId, channel, enabled });
  }

  /** Changes a channel's detection filter (kinds, sensitivity, zones, cooldown); missing fields keep their value. */
  patchAISettings(p: AISettingsPatch): Promise<AISettings> {
    return this.call('ai.settings.set', p);
  }

  // ---- alert rules ----

  async alertRules(): Promise<StoredAlertRule[]> {
    return (await this.call('alerts.rules.list', {})).rules ?? [];
  }

  /**
   * Replaces one scope of a rule (channel 0: the device default); null removes
   * that scope only. Returns the device's rules.
   */
  async setAlertRule(deviceId: string, channel: number, scope: AlertScope, part: AlertPart | null): Promise<StoredAlertRule[]> {
    return (await this.call('alerts.rules.set', { deviceId, channel, scope, part })).rules ?? [];
  }

  /** The latest alert checks, newest first. */
  async alertsRecent(limit?: number): Promise<AlertCheck[]> {
    return (await this.call('alerts.recent', limit ? { limit } : {})).items ?? [];
  }

  /** What is lost now, and how it is watched. */
  outages(): Promise<Outages> {
    return this.call('outages.get', {});
  }

  /** A page of past outages, newest first. */
  outageHistory(before?: number, limit = 50): Promise<{ items: Outage[]; more: boolean }> {
    return this.call('outages.history', { limit, ...(before ? { before } : {}) });
  }

  setOutageConfig(c: OutageConfig): Promise<Outages> {
    return this.call('outages.config.set', c);
  }

  onOutages(fn: () => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'outages.changed') fn();
    });
  }

  /** Starts (or retries) the one-time download of the AI files. */
  downloadAI(): Promise<AIDownload> {
    return this.call('ai.download', {});
  }

  // ---- AI page (docs/reference/ai-detectors.md) ----

  /** Where VNVR's own detection runs, with which detector, on which channels. */
  /** Ask for (or stop wanting) what is in view on a camera; repeat while looking. */
  async aiWatch(deviceId: string, channel: number, on: boolean): Promise<void> {
    await this.call('ai.watch', { deviceId, channel, on });
  }

  onAITracks(fn: (t: AITracks) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.tracks' && n.params) fn(n.params);
    });
  }

  aiStatus(): Promise<AIStatus> {
    return this.call('ai.status', {});
  }

  /** Turns detection on or off for many channels at once (at most 256). */
  async aiSetMany(items: AIChannelSwitch[]): Promise<AIStatus> {
    const r = await this.call('ai.settings.setMany', { items });
    // The status is the answer; a core that answers {} is read again.
    return r && 'state' in r ? r : this.aiStatus();
  }

  aiDetectors(): Promise<{ active: string; detectors: AIDetector[] }> {
    return this.call('ai.detectors.list', {});
  }

  /** Checks a model pack (folder, .zip or address) and copies it into VNVR. */
  aiAddPack(p: AIPackParams): Promise<AIDetector> {
    return this.call('ai.detectors.addPack', stripEmpty({ ...p }));
  }

  /** Opens an .onnx file (path or https address) to be described, tried and added. */
  aiDraftOpen(p: { path?: string; url?: string }): Promise<AIDraft> {
    return this.call('ai.detectors.draft', stripEmpty({ ...p }));
  }

  async aiDraftDrop(id: string): Promise<void> {
    await this.call('ai.detectors.draftDrop', { id });
  }

  aiDraftTry(p: AIDraftTryParams): Promise<AIDraftTry> {
    return this.call('ai.detectors.draftTry', p);
  }

  aiDraftAdd(model: AIOwnModel, accept: boolean): Promise<AIDetector> {
    return this.call('ai.detectors.draftAdd', { model, accept });
  }

  /** Saves a model as a pack (.zip) in a folder; returns its path. */
  async aiModelExport(id: string, folder: string): Promise<string> {
    return (await this.call('ai.detectors.export', { id, folder })).path;
  }

  /** Stops the model being added; its own call then fails. */
  async aiAddCancel(): Promise<void> {
    await this.call('ai.detectors.addCancel', {});
  }

  /** Hears how far the model being added is downloaded. */
  onAIAddProgress(fn: (p: AIAddProgress) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.detectors.addProgress' && n.params) fn(n.params);
    });
  }

  /** The models people share. */
  aiMarket(refresh = false): Promise<AIMarket> {
    return this.call('ai.market.list', refresh ? { refresh } : {});
  }

  /** Installs a model of the market, or its newer version. */
  aiMarketInstall(m: { id: string; version: string }, accept: boolean): Promise<AIDetector> {
    return this.call('ai.market.install', { id: m.id, version: m.version, accept });
  }

  /** The cloud AI services and what each camera asks them. */
  aiCloud(): Promise<AICloud> {
    return this.call('ai.cloud.list', {});
  }

  /** Adds or changes a service after it answered about a drawn test picture. */
  aiCloudService(p: AICloudServiceParams): Promise<AICloud> {
    return this.call('ai.cloud.service.set', stripEmpty({ ...p }));
  }

  aiCloudServiceRemove(id: string): Promise<AICloud> {
    return this.call('ai.cloud.service.remove', { id });
  }

  /** Replaces a camera's questions. */
  aiCloudChecks(deviceId: string, channel: number, checks: AICloudCheck[], accept: boolean): Promise<AICloud> {
    return this.call('ai.cloud.checks.set', { deviceId, channel, checks, accept });
  }

  /** Sends one picture of the camera now. */
  aiCloudTry(deviceId: string, channel: number, check: AICloudCheck, accept: boolean): Promise<AICloudAnswer> {
    return this.call('ai.cloud.checks.test', { deviceId, channel, check, accept });
  }

  /** Checks an HTTP detection plugin (one test picture) and saves it. */
  aiAddHttp(p: AIHttpParams): Promise<AIDetector> {
    const classes = p.classes && Object.keys(p.classes).length ? p.classes : undefined;
    return this.call('ai.detectors.addHttp', stripEmpty({ ...p, classes }));
  }

  aiTestDetector(id: string): Promise<AITestResult> {
    return this.call('ai.detectors.test', { id });
  }

  /** Uses another detector; the detector restarts. */
  async aiSelectDetector(id: string): Promise<AIStatus> {
    const r = await this.call('ai.detectors.select', { id });
    return r && 'state' in r ? r : this.aiStatus();
  }

  async aiRemoveDetector(id: string): Promise<void> {
    await this.call('ai.detectors.remove', { id });
  }

  /** Deletes the downloaded built-in AI files; only while every channel is off. */
  async aiRemoveFiles(): Promise<AIStatus> {
    const r = await this.call('ai.files.remove', {});
    return r && 'state' in r ? r : this.aiStatus();
  }

  /** Pauses or resumes AI on every camera; the settings stay. */
  aiPause(paused: boolean): Promise<AIStatus> {
    return this.call('ai.pause', { paused });
  }

  /** Switches one kind of monitoring on or off for every camera. */
  aiSetModule(module: AIModule, on: boolean): Promise<AIStatus> {
    return this.call('ai.modules.set', { module, on });
  }

  aiSetBackground(on: boolean): Promise<AIStatus> {
    return this.call('ai.background.set', { on });
  }

  visitAlerts(): Promise<VisitAlerts> {
    return this.call('ai.visits.alerts.get', {});
  }

  setVisitAlerts(a: VisitAlerts): Promise<VisitAlerts> {
    return this.call('ai.visits.alerts.set', a);
  }

  // ---- Vehicle log ----
  gates() {
    return this.call('ai.gates.list', { utcOffsetMin: -new Date().getTimezoneOffset() });
  }
  setGate(gate: Gate, turnOnPlates = false) {
    return this.call('ai.gates.set', { gate, ...(turnOnPlates ? { turnOnPlates } : {}) });
  }
  /** Posts a test event to a webhook (saved or not; no secret: the stored one). */
  testWebhook(webhook: GateWebhook, gateId?: string) {
    return this.call('ai.gates.webhook.test', { webhook, ...(gateId ? { gateId } : {}) });
  }
  deleteGate(id: string) {
    return this.call('ai.gates.delete', { id });
  }
  rollCall(gateId: string, from: string, to: string) {
    return this.call('ai.gates.rollcall', { gateId, from, to });
  }
  visits(q: VisitQuery & { pictures?: boolean }) {
    return this.call('ai.visits.list', q);
  }
  updateVisit(p: { id: number; plate?: string; close?: boolean; note?: string }) {
    return this.call('ai.visits.update', p);
  }
  exportVisits(q: VisitQuery, format: ExportFormat = 'csv', labels?: string[], words?: Record<string, string>) {
    return this.call('ai.visits.export', { ...q, utcOffsetMin: -new Date().getTimezoneOffset(), format, labels, words });
  }
  /** The vehicle list (or, with template, a file to fill in) as Excel or CSV. */
  exportFleet(format: ExportFormat, labels?: string[], template = false) {
    return this.call('ai.vehicles.export', { format, labels, template });
  }
  /** Reads a picked CSV or Excel file (base64); nothing is saved. */
  parseFleetFile(name: string, data: string) {
    return this.call('ai.vehicles.parse', { name, data });
  }
  /** Saves an exported file in the media folder; returns its path. */
  async saveExport(f: ExportFile): Promise<string> {
    const p = f.xlsx ? { name: f.filename, data: f.xlsx, folder: 'gates' as const } : { name: f.filename, text: f.csv ?? '', folder: 'gates' as const };
    return (await this.call('ai.lab.save', p)).path;
  }
  /** Saves a scenario to share in the media folder; returns its path. */
  async saveScenario(name: string, text: string): Promise<string> {
    return (await this.call('ai.lab.save', { name, text, folder: 'scenarios' })).path;
  }
  /** Saves the sample device list in the media folder; returns its path. */
  async saveDeviceList(name: string, text: string): Promise<string> {
    return (await this.call('ai.lab.save', { name, text, folder: 'devices' })).path;
  }
  fleet(query = '') {
    return this.call('ai.vehicles.list', query ? { query } : {});
  }
  setFleet(vehicles: Omit<FleetVehicle, 'id' | 'created'>[]) {
    return this.call('ai.vehicles.set', { vehicles });
  }
  deleteFleetVehicle(id: number) {
    return this.call('ai.vehicles.delete', { id });
  }
  backup() {
    return this.call('backup.get', {});
  }
  setBackup(config: BackupConfig, passphrase?: string) {
    return this.call('backup.set', passphrase === undefined ? { config } : { config, passphrase });
  }
  runBackup() {
    return this.call('backup.run', {});
  }
  inspectBackup(path: string, passphrase: string) {
    return this.call('backup.inspect', { path, passphrase });
  }
  /** Stages a restore; the service restarts to apply it. */
  restoreBackup(path: string, passphrase: string) {
    return this.call('backup.restore', { path, passphrase });
  }
  connectBackupDrive(kind: BackupDriveKind, params: BackupDriveParams) {
    return this.call('backup.connect', { kind, ...params });
  }
  disconnectBackupDrive(kind: BackupDriveKind) {
    return this.call('backup.disconnect', { kind });
  }
  backupDriveFiles(kind: BackupDriveKind) {
    return this.call('backup.remoteFiles', { kind });
  }
  fetchBackup(kind: BackupDriveKind, id: string) {
    return this.call('backup.fetch', { kind, id });
  }
  offsite() {
    return this.call('offsite.get', {});
  }
  setOffsite(config: OffsiteConfig, password?: string) {
    return this.call('offsite.set', password === undefined ? { config } : { config, password });
  }
  estimateOffsite(config: OffsiteConfig) {
    return this.call('offsite.estimate', { config });
  }
  retryOffsite() {
    return this.call('offsite.retry', {});
  }
  async offsiteFiles(q: OffsiteQuery) {
    return (await this.call('offsite.files', q)).files;
  }
  scanOffsite() {
    return this.call('offsite.scan', {});
  }
  unlockOffsite(password: string) {
    return this.call('offsite.unlock', { password });
  }
  openOffsite(id: number) {
    return this.call('offsite.open', { id });
  }
  saveOffsite(id: number) {
    return this.call('offsite.save', { id });
  }
  deleteOffsite(ids: number[]) {
    return this.call('offsite.delete', { ids });
  }
  onOffsite(fn: (s: OffsiteStatus) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'offsite.status' && n.params) fn(n.params as OffsiteStatus);
    });
  }
  onBackupSignInFail(fn: (p: { kind: BackupDriveKind; error: string }) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'backup.signInFailed' && n.params) fn(n.params as { kind: BackupDriveKind; error: string });
    });
  }
  onBackup(fn: (i: BackupInfo) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'backup.status' && n.params) fn(n.params as BackupInfo);
    });
  }
  // ---- Known people ----
  people() {
    return this.call('ai.people.list', {});
  }
  /** agreed: the user confirmed that the person, or a child's parent, agreed. */
  addPerson(name: string, agreed: boolean) {
    return this.call('ai.people.add', { name, agreed });
  }
  renamePerson(id: string, name: string) {
    return this.call('ai.people.rename', { id, name });
  }
  removePerson(id: string) {
    return this.call('ai.people.remove', { id });
  }
  /** data: a JPEG or PNG, base64. */
  addFace(personId: string, data: string) {
    return this.call('ai.people.face.add', { personId, data });
  }
  removeFace(id: number) {
    return this.call('ai.people.face.remove', { id });
  }
  peopleSeen(q: { review?: boolean; personId?: string; before?: number; limit?: number }) {
    return this.call('ai.people.seen', q);
  }
  /** learn also adds the sighting's picture to the person's memory. */
  reviewPerson(id: number, right: boolean, learn = false) {
    return this.call('ai.people.review', { id, right, learn });
  }
  setPersonActions(id: string, actions: PersonActions) {
    return this.call('ai.people.actions.set', { id, actions });
  }
  /** Sends the message once, now; returns where it went. */
  testPersonActions(id: string, actions: PersonActions) {
    return this.call('ai.people.actions.test', { id, actions });
  }
  /** People who walked past a moment ago and were not recognised. */
  peopleRecent() {
    return this.call('ai.people.recent', {});
  }
  /** Says who one of them was; the face is remembered. */
  learnPerson(id: number, personId: string) {
    return this.call('ai.people.learn', { id, personId });
  }
  setKnownPeople(deviceId: string, channel: number, people: boolean) {
    return this.call('ai.settings.set', { deviceId, channel, people, ...(people ? { enabled: true } : {}) });
  }
  onPeople(fn: () => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.people.changed') fn();
    });
  }
  // ---- Scenarios ----
  flows(): Promise<FlowsList> {
    return this.call('flows.list', {});
  }
  /** accept: the user agreed to what an active scenario sends out. */
  saveFlow(flow: Flow, accept = false): Promise<FlowState> {
    return this.call('flows.save', { flow, accept });
  }
  turnFlow(id: string, on: boolean, accept = false): Promise<FlowState> {
    return this.call('flows.turn', { id, on, accept });
  }
  async removeFlow(id: string): Promise<void> {
    await this.call('flows.remove', { id });
  }
  /** The last runs, newest first. */
  async flowRuns(id: string): Promise<FlowRun[]> {
    return (await this.call('flows.runs', { id })).runs ?? [];
  }
  /** The way a run would take; nothing is sent or played. */
  async tryFlow(flow: Flow, event: string, answers: Record<string, string>): Promise<FlowStep[]> {
    return (await this.call('flows.try', { flow, event, answers })).steps ?? [];
  }
  /** Reads a sentence aloud on the computer VNVR runs on; says why when the computer's own voice stood in. */
  async speakTest(text: string, volume: number, voice?: string, rate?: number): Promise<string> {
    return (await this.call('flows.speak', { text, volume, voice, rate })).instead ?? '';
  }
  speech(): Promise<SpeechSettings> {
    return this.call('speech.get', {});
  }
  setSpeech(voice: string, rate: number): Promise<SpeechSettings> {
    return this.call('speech.set', { voice, rate });
  }
  /** Keeps the key of a voice service after trying it; an empty key removes it. */
  setSpeechKey(service: SpeechService, key: string, region?: string, accept = false): Promise<SpeechSettings> {
    return this.call('speech.key.set', { service, key, region, accept });
  }
  async speechVoices(service: SpeechService): Promise<SpeechVoice[]> {
    return (await this.call('speech.voices', { service })).voices ?? [];
  }
  /** Runs it once now, for real, on or off; accept: the user agreed to what it sends out; assume: a detection counts as seen without looking. The id of the run. */
  async runFlow(flow: Flow, event: string, cam: FlowCam | undefined, plate: string, accept: boolean, assume = false, data = ''): Promise<number> {
    return (await this.call('flows.run', { flow, event, cam, plate, data, accept, assume })).run;
  }
  python(cfg: FlowCfg): Promise<PythonState> {
    return this.call('python.get', { cfg });
  }
  /** The user has read this code and answers for it. */
  agreePython(cfg: FlowCfg): Promise<PythonState> {
    return this.call('python.agree', { cfg, accept: true });
  }
  /** Downloads Python and the packages of the block. */
  installPython(cfg: FlowCfg): Promise<PythonState> {
    return this.call('python.install', { cfg, accept: true });
  }
  /** Downloads a project from GitHub to look at; nothing of it runs. */
  fetchPython(key: string, url: string): Promise<PythonProject> {
    return this.call('python.repo', { key, url });
  }
  pythonFiles(cfg: FlowCfg): Promise<PythonProject> {
    return this.call('python.files', { cfg });
  }
  tryPython(cfg: FlowCfg, values: Record<string, string>, cam?: FlowCam): Promise<PythonTried> {
    return this.call('python.try', { cfg, values, cam, accept: true });
  }
  /** Agents and smart homes that may connect. */
  mcp(): Promise<McpState> {
    return this.call('mcp.get', {});
  }
  setMcp(p: { on: boolean; port: number; lan: boolean; accept?: boolean }): Promise<McpState> {
    return this.call('mcp.set', p);
  }
  /** The key is told this once. */
  addMcpKey(p: Pick<McpKey, 'name' | 'cams' | 'pictures' | 'plates' | 'control'> & { accept: boolean }): Promise<{ key: string; state: McpState }> {
    return this.call('mcp.key.add', p);
  }
  removeMcpKey(id: string): Promise<McpState> {
    return this.call('mcp.key.remove', { id });
  }
  /** Where other systems call this computer; tries again when the port was taken. */
  flowCalls(key = ''): Promise<FlowCalls> {
    return this.call('flows.calls', { key });
  }
  setFlowCallPort(port: number): Promise<FlowCalls> {
    return this.call('flows.calls.set', { port });
  }
  /** Sends the request of an API block once, for real, with these values in it. */
  sendFlowRequest(cfg: FlowCfg, values: Record<string, string>, cam?: FlowCam): Promise<FlowSent> {
    return this.call('flows.send', { cfg, values, cam, accept: true });
  }
  async stopFlow(run: number): Promise<void> {
    await this.call('flows.stop', { run });
  }
  /** The picture a block went on with, as base64; '' when it is no longer kept. */
  async flowPicture(run: number, node: string): Promise<string> {
    return (await this.call('flows.picture', { run, node })).jpeg ?? '';
  }
  onFlowProgress(fn: (p: FlowProgress) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'flows.progress') fn(n.params);
    });
  }
  /** A scenario ran or changed; its id. */
  onFlows(fn: (id: string) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'flows.changed') fn(n.params.id);
    });
  }

  /** The vehicle log changed (a pass, an edit). */
  onGates(fn: () => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.gates.changed') fn();
    });
  }

  onAIStatus(fn: (s: AIStatus) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.status' && n.params) fn(n.params);
    });
  }

  /** Recording on this computer: folder, policy and disk. */
  getRecordingConfig(): Promise<RecordingConfig> {
    return this.call('recording.config.get', {});
  }

  setRecordingConfig(p: RecordingConfigPatch): Promise<RecordingConfig> {
    return this.call('recording.config.set', p);
  }

  /** Tries a folder for recordings (writes and deletes a test file); chooses nothing. */
  checkRecordingFolder(dir: string, login?: RecordingLogin): Promise<RecordingFolderCheck> {
    return this.call('recording.folder.check', login ? { dir, login } : { dir });
  }

  /** Where the pictures VNVR takes by itself go. */
  pictureFolder(): Promise<PictureFolder> {
    return this.call('storage.folder.get', {});
  }

  /** Chooses it; '' is the default folder. Pictures there already stay and are still shown. */
  setPictureFolder(dir: string, login?: RecordingLogin): Promise<PictureFolder> {
    return this.call('storage.folder.set', login ? { dir, login } : { dir });
  }

  /** Tries a folder for pictures; chooses nothing. */
  checkPictureFolder(dir: string, login?: RecordingLogin): Promise<RecordingFolderCheck> {
    return this.call('storage.folder.check', login ? { dir, login } : { dir });
  }

  /** What pictures and recordings take; ask again while `measuring` or `clearing`. */
  storage(refresh = false): Promise<StorageInfo> {
    return this.call('storage.get', refresh ? { refresh } : {});
  }

  /** Deletes the pictures of these kinds made before a time. Their records stay. */
  clearPictures(kinds: PictureKind[], before: string): Promise<StorageInfo> {
    return this.call('storage.pictures.clear', { kinds, before });
  }

  getLocalRecording(deviceId: string, channel: number): Promise<LocalRecordingSettings> {
    return this.call('recording.settings.get', { deviceId, channel });
  }

  /** Turns a channel's recording on or off; a stream or patch changes only what it names. */
  setLocalRecording(deviceId: string, channel: number, enabled: boolean, change?: StreamKind | LocalRecordingPatch): Promise<LocalRecordingSettings> {
    const patch = typeof change === 'string' ? { stream: change } : (change ?? {});
    return this.call('recording.settings.set', { deviceId, channel, enabled, ...patch });
  }

  /** Files recorded on this computer that overlap [from, to), oldest first. */
  async listLocalRecordings(deviceId: string, channel: number, from: string, to: string): Promise<LocalRecording[]> {
    return (await this.call('recording.list', { deviceId, channel, from, to })).files ?? [];
  }

  /** A URL a video element can play (valid for an hour). */
  openLocalRecording(id: number): Promise<{ url: string; mime: string }> {
    return this.call('recording.open', { id });
  }

  /** Every account messages are sent from, the webhook (secrets come back masked), and which are ready. */
  getNotifyConfig(): Promise<NotifyConfig> {
    return this.call('notify.config.get', {});
  }

  setWebhook(webhook: WebhookConfigSet): Promise<NotifyConfig> {
    return this.call('notify.config.set', { webhook });
  }

  /** Adds a bot (its token is checked first) or changes an account. */
  setIdentity(i: NotifyIdentitySet): Promise<NotifyIdentity> {
    return this.call('notify.identity.set', i);
  }

  /** accept: also when scenarios use it. */
  async removeIdentity(id: string, accept = false): Promise<void> {
    await this.call('notify.identity.remove', { id, ...(accept ? { accept } : {}) });
  }

  /** Sends a test message through one account, or 'webhook'; resolves with how many chats got it. */
  async testNotify(id: string): Promise<number> {
    return (await this.call('notify.test', { id })).sent;
  }

  /** Shows a 6-digit code and waits for it in the bot's chats; on success the core saves the chat. */
  startLink(id: string, removeWebhook = false): Promise<NotifyLinkState> {
    return this.call('notify.link.start', { id, ...(removeWebhook ? { removeWebhook } : {}) });
  }

  linkStatus(id: string): Promise<NotifyLinkState> {
    return this.call('notify.link.status', { id });
  }

  async cancelLink(id: string): Promise<void> {
    await this.call('notify.link.cancel', { id });
  }

  /** Signs in to Zalo Chat, after the user agreed to the risk: a new account, or the one of id again. */
  startSignIn(enabled: boolean, id?: string): Promise<NotifySignIn> {
    return this.call('notify.signin.start', { ...(id ? { id } : {}), enabled, accept: true });
  }

  signInStatus(): Promise<NotifySignIn> {
    return this.call('notify.signin.status', {});
  }

  async cancelSignIn(): Promise<void> {
    await this.call('notify.signin.cancel', {});
  }

  /** The friends and groups of a Zalo Chat account. */
  async notifyThreads(id: string): Promise<NotifyChat[]> {
    return (await this.call('notify.threads', { id })).items;
  }

  /** The last security check of one or every device (does not run it). */
  securityReport(deviceId?: string): Promise<SecurityResult> {
    return this.call('security.report', deviceId ? { deviceId } : {});
  }

  /** Runs the security check now (read-only on the devices). */
  securityAudit(deviceId?: string): Promise<SecurityResult> {
    return this.call('security.audit', deviceId ? { deviceId } : {});
  }

  /** Applies one fix on the device. Call only after the user confirmed it. */
  async securityFix(deviceId: string, action: SecurityAction): Promise<DeviceSecurity> {
    return (await this.call('security.fix', { deviceId, action })).device;
  }

  /** "Keep as is" (ack true) or take it back. */
  async securityAck(deviceId: string, findingId: string, ack: boolean): Promise<DeviceSecurity> {
    return (await this.call('security.ack', { deviceId, findingId, ack })).device;
  }

  onSecurityChanged(fn: (r: SecurityResult) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'security.changed' && n.params) fn(n.params);
    });
  }

  /** A new warn or critical finding from the daily check. */
  onSecurityAlert(fn: (a: SecurityAlert) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'security.alert' && n.params) fn(n.params);
    });
  }

  /** Hears a device moving to a new address, or coming back after a restart. */
  onDeviceFollow(fn: (f: FollowState) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'devices.follow' && n.params) fn(n.params);
    });
  }

  /** Hears the AI download's progress. */
  onAIDownload(fn: (p: AIDownload) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'ai.download' && n.params) fn(n.params);
    });
  }

  /** Hears each event as it starts and again when it ends (same id). */
  onEvent(fn: (e: DeviceEvent) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'events.new' && n.params?.event) fn(n.params.event);
    });
  }

  // ---- Remote access (docs/reference/hub-protocol.md) ----

  hubStatus(): Promise<HubStatus> {
    return this.call('hub.status', {});
  }

  /** Changes the role of this computer, the relay or the Hub's name. */
  hubConfig(p: HubConfigSet): Promise<HubStatus> {
    return this.call('hub.config.set', p);
  }

  /** Tries and saves the owner's own Cloudflare TURN key; both '' remove it. */
  setOwnTurn(keyId: string, token: string): Promise<HubStatus> {
    return this.call('hub.turn.set', { keyId, token });
  }

  /** Opens pairing for one device; empty channels means every channel. */
  pairStart(role: HubRole, channels?: HubChan[]): Promise<PairingState> {
    return this.call('hub.pair.start', { role, ...(channels?.length ? { channels } : {}) });
  }

  async pairConfirm(accept: boolean): Promise<void> {
    await this.call('hub.pair.confirm', { accept });
  }

  async pairCancel(): Promise<void> {
    await this.call('hub.pair.cancel', {});
  }

  async hubClients(): Promise<HubClient[]> {
    return (await this.call('hub.clients.list', {})).clients ?? [];
  }

  async updateHubClient(id: string, role: HubRole, channels: HubChan[]): Promise<void> {
    await this.call('hub.clients.update', { id, role, channels });
  }

  async revokeHubClient(id: string): Promise<void> {
    await this.call('hub.clients.revoke', { id });
  }

  async hubSessions(): Promise<HubSession[]> {
    return (await this.call('hub.sessions.list', {})).sessions ?? [];
  }

  async closeHubSession(id: string): Promise<void> {
    await this.call('hub.sessions.close', { id });
  }

  /** Reads a pairing link: the Hub's name, the code to compare and, for a handover, what the installer asks. */
  connectPreview(link: string): Promise<ConnectPreview> {
    return this.call('hub.connect.preview', { link });
  }

  /** Pairs with the Hub of link; resolves once its owner accepted. allowMaintenance answers a handover's request. */
  connectPair(link: string, allowMaintenance = false): Promise<HubStatus> {
    return this.call('hub.connect.pair', allowMaintenance ? { link, allowMaintenance } : { link });
  }

  /** Opens a handover pairing on this Hub: the device that pairs becomes the owner. */
  handoverStart(maintenanceDays: number, installer?: string): Promise<PairingState> {
    return this.call('hub.handover.start', installer ? { maintenanceDays, installer } : { maintenanceDays });
  }

  /** Devices paired with the Hub this computer views (owner only). */
  async remoteAccessList(): Promise<AccessEntry[]> {
    return (await this.call('hub.remote.access.list', {})).clients ?? [];
  }

  async remoteAccessRevoke(id: string): Promise<void> {
    await this.call('hub.remote.access.revoke', { id });
  }

  /** Like scan, on the networks of the Hub this computer views. */
  async remoteScan(timeoutMs?: number): Promise<Found[]> {
    return (await this.call('hub.remote.devices.scan', timeoutMs === undefined ? {} : { timeoutMs })).found ?? [];
  }

  /** Adds a device to that Hub, not to this computer: the Hub signs in and keeps the login. */
  async remoteAddDevice(p: AddDeviceParams): Promise<Device> {
    return (await this.call('hub.remote.devices.add', stripEmpty(p))).device;
  }

  // ---- Installer mode ----

  async updateDevice(p: DeviceUpdate): Promise<Device> {
    return (await this.call('devices.update', p)).device;
  }

  deviceTime(deviceId: string): Promise<DeviceTime> {
    return this.call('devices.time.get', { deviceId });
  }

  /** Sets the device clock to this computer's (only when the user asks). */
  syncDeviceTime(deviceId: string): Promise<DeviceTime> {
    return this.call('devices.time.sync', { deviceId });
  }

  // ---- Device configuration ----

  deviceConfig(deviceId: string, channel?: number, sections?: ConfigSection[]): Promise<DeviceConfig> {
    return this.call('devices.config.get', { deviceId, channel, sections });
  }

  checkDeviceConfig(p: ConfigSetParams): Promise<ConfigCheck> {
    return this.call('devices.config.check', p);
  }

  /** Writes one section. Not applied when the check fails, or warns without `force`. */
  setDeviceConfig(p: ConfigSetParams): Promise<ConfigSetResult> {
    return this.call('devices.config.set', p);
  }

  /** Changes the device's password, then the stored one (once the device accepts it). */
  async changeDevicePassword(deviceId: string, password: string): Promise<Device> {
    return (await this.call('devices.password.change', { deviceId, password })).device;
  }

  rebootDevice(deviceId: string): Promise<FollowState> {
    return this.call('devices.reboot', { deviceId });
  }

  /** Give a device found by a scan, not added yet, its network settings. */
  setFoundNetwork(p: DiscoveryNetworkParams): Promise<DiscoveryNetworkResult> {
    return this.call('discovery.network.set', p);
  }

  // ---- Tools ----

  /** Everything on the LAN: cameras, recorders, routers, computers and the rest. */
  async toolsScan(timeoutMs = 3000): Promise<NetHost[]> {
    return (await this.call('tools.scan', { timeoutMs })).hosts;
  }

  /** Logs in to a device by address. The returned id works with the device-config methods. */
  toolsConnect(p: ToolsConnectParams): Promise<ToolsConnectResult> {
    return this.call('tools.connect', p);
  }

  async toolsClose(id: string): Promise<void> {
    await this.call('tools.close', { id });
  }

  /** Gives a factory-new device its admin password; afterwards log in as the returned user. */
  toolsActivate(p: ToolsActivateParams): Promise<ToolsActivateResult> {
    return this.call('tools.activate', p);
  }
  /** Starts the internet speed test (or joins the one running); progress comes with onSpeed. */
  speedStart(): Promise<ToolsSpeedState> {
    return this.call('tools.speed.start', {});
  }
  async speedCancel(): Promise<void> {
    await this.call('tools.speed.cancel', {});
  }
  onSpeed(fn: (s: ToolsSpeedState) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'tools.speed' && n.params) fn(n.params as ToolsSpeedState);
    });
  }

  installerStatus(): Promise<InstallerStatus> {
    return this.call('installer.status', {});
  }

  setInstaller(enabled: boolean, name?: string): Promise<InstallerStatus> {
    return this.call('installer.set', name === undefined ? { enabled } : { enabled, name });
  }

  /** The shared login, kept only in the service's memory; an empty password clears it. */
  setInstallerCredentials(username: string, password: string): Promise<InstallerStatus> {
    return this.call('installer.credentials.set', { username, password });
  }

  bulkAdd(p: BulkAddParams): Promise<BulkJob> {
    return this.call('installer.bulkAdd', p);
  }

  checklist(): Promise<Checklist> {
    return this.call('installer.checklist', {});
  }

  onInstaller(fn: (s: InstallerStatus) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'installer.changed' && n.params) fn(n.params);
    });
  }

  onBulk(fn: (j: BulkJob) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'installer.bulk' && n.params) fn(n.params);
    });
  }

  // ---- Audit log ----

  auditList(q: AuditQuery): Promise<{ entries: AuditEntry[]; next?: number }> {
    return this.call('audit.list', stripEmpty(q));
  }

  auditVerify(): Promise<AuditVerify> {
    return this.call('audit.verify', {});
  }

  /** Writes a CSV in Documents/VNVR and returns its path. */
  auditExport(q: AuditQuery): Promise<{ path: string; count: number }> {
    return this.call('audit.export', stripEmpty(q));
  }

  onAudit(fn: (e: AuditEntry) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'audit.new' && n.params) fn(n.params);
    });
  }

  connectForget(): Promise<HubStatus> {
    return this.call('hub.connect.forget', {});
  }

  /** VNVR Cloud plan and TURN usage; refresh asks the relay for fresh numbers (they come by onHubCloud). */
  hubCloud(refresh = false): Promise<HubCloud> {
    return this.call('hub.cloud', refresh ? { refresh } : {});
  }

  /** Saves a VNVR Cloud licence key; '' removes it. */
  setCloudLicence(licence: string): Promise<HubCloud> {
    return this.call('hub.cloud.licence', { licence });
  }

  /** Starts a VNVR Cloud sign-in; account.login has the page to open. */
  cloudLogin(): Promise<HubCloud> {
    return this.call('hub.cloud.login', {});
  }

  cloudLoginCancel(): Promise<HubCloud> {
    return this.call('hub.cloud.login.cancel', {});
  }

  /** Takes this Hub off its account; del deletes the account too. */
  cloudSignOut(del = false): Promise<HubCloud> {
    return this.call('hub.cloud.signout', del ? { delete: true } : {});
  }

  onHubCloud(fn: (c: HubCloud) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'hub.cloud.changed' && n.params) fn(n.params);
    });
  }

  onHubChanged(fn: (s: HubStatus) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'hub.changed' && n.params) fn(n.params);
    });
  }

  onHubClients(fn: (c: HubClient[]) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'hub.clients.changed' && n.params) fn(n.params.clients ?? []);
    });
  }

  onHubSessions(fn: (s: HubSession[]) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'hub.sessions.changed' && n.params) fn(n.params.sessions ?? []);
    });
  }

  /** The notification center, newest first, with the unread count. */
  listNotices(limit?: number): Promise<NoticeList> {
    return this.call('notifications.list', limit ? { limit } : {});
  }

  /** Marks the given notifications read, or all of them. */
  markNoticesRead(ids?: number[]): Promise<{ unread: number }> {
    return this.call('notifications.markRead', ids?.length ? { ids } : {});
  }

  clearNotices(): Promise<{ unread: number }> {
    return this.call('notifications.clear', {});
  }

  /** A notification was added (by the core, or the shell for updates). */
  onNotice(fn: (n: { item: NoticeItem; unread: number }) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'notification' && n.params) fn(n.params);
    });
  }

  /** Notifications were read or cleared in some window. */
  onNoticesChanged(fn: (unread: number) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'notifications.changed' && n.params) fn(n.params.unread ?? 0);
    });
  }

  /** Versions of the core and of go2rtc. */
  systemInfo(): Promise<SystemInfo> {
    return this.call('system.info', {});
  }

  onStreamState(fn: (s: StreamStateNotice) => void): () => void {
    return this.transport.subscribe((n) => {
      if (n.method === 'stream.state' && n.params) fn(n.params);
    });
  }
}

/** Keeps the string and number values of an error's data object. */
function placeholders(data: unknown): Record<string, string | number> | undefined {
  if (!data || typeof data !== 'object' || Array.isArray(data)) return undefined;
  const out = Object.fromEntries(Object.entries(data).filter(([, v]) => typeof v === 'string' || typeof v === 'number')) as Record<string, string | number>;
  return Object.keys(out).length ? out : undefined;
}

/** Drops optional fields left empty by a form, so the core applies its defaults. */
function stripEmpty<T extends object>(p: T): T {
  return Object.fromEntries(Object.entries(p).filter(([, v]) => v !== undefined && v !== '' && !(typeof v === 'number' && Number.isNaN(v)))) as T;
}
