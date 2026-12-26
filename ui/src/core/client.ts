// Typed client for the local RPC contract. The transport underneath is either
// the Tauri shell (src/core/tauri.ts) or the mock core (src/core/mock).

import {
  type HandoverCode,
  type HandoverPreview,
  type HandoverResult,
  type AIModule,
  type VisitAlerts,
  ErrorCode,
  PROTOCOL_VERSION,
  type AddDeviceParams,
  type DiagDebug,
  type Stats,
  type DiagReport,
  type DiagReportParams,
  type DeviceGroup,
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
  type AlertPart,
  type AlertScope,
  type StoredAlertRule,
  type AIDownload,
  type AIChannelSwitch,
  type AIDetector,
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
  type RecordingConfig,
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
  type BotInfo,
  type ScanProgress,
  type PersonActions,
  type NotifyConfig,
  type NotifyLinkState,
  type NotifyConfigSet,
  type NotifyProviderId,
  type Device,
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

  async addGroup(name: string, deviceIds?: string[]): Promise<DeviceGroup> {
    return (await this.call('groups.add', deviceIds?.length ? { name, deviceIds } : { name })).group;
  }

  async renameGroup(groupId: string, name: string): Promise<DeviceGroup> {
    return (await this.call('groups.update', { groupId, name })).group;
  }

  async removeGroup(groupId: string): Promise<void> {
    await this.call('groups.remove', { groupId });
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
  clipStart(trackId: string): Promise<{ clipId: string; path: string }> {
    return this.call('clip.start', { trackId });
  }

  clipStop(clipId: string): Promise<{ path: string; bytes: number; sha256?: string }> {
    return this.call('clip.stop', { clipId });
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

  /** Checks a model pack folder on this computer and copies it into VNVR. */
  aiAddPack(path: string): Promise<AIDetector> {
    return this.call('ai.detectors.addPack', { path });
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

  setRecordingConfig(p: { enabled?: boolean; dir?: string; retentionDays?: number; minFreePercent?: number }): Promise<RecordingConfig> {
    return this.call('recording.config.set', p);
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

  /** Every notification provider (secrets come back masked) and which are ready. */
  getNotifyConfig(): Promise<NotifyConfig> {
    return this.call('notify.config.get', {});
  }

  /** Saves the providers given; the others are unchanged. */
  setNotifyConfig(c: NotifyConfigSet): Promise<NotifyConfig> {
    return this.call('notify.config.set', c);
  }

  /** Sends a test message through one provider; resolves with how many chats (or 1 webhook) got it. */
  async testNotify(provider: NotifyProviderId): Promise<number> {
    return (await this.call('notify.test', { provider })).sent;
  }

  /** Checks a bot token (the typed one, or the saved one when empty) and names its bot. Saves nothing. */
  verifyBot(provider: 'telegram' | 'zalo', token?: string): Promise<BotInfo> {
    return this.call('notify.verify', token ? { provider, token } : { provider });
  }

  /** Shows a 6-digit code and waits for it in the bot's chats; on success the core saves the token and the chat. */
  startLink(provider: 'telegram' | 'zalo', token?: string, removeWebhook = false): Promise<NotifyLinkState> {
    return this.call('notify.link.start', { provider, ...(token ? { token } : {}), ...(removeWebhook ? { removeWebhook } : {}) });
  }

  linkStatus(provider: 'telegram' | 'zalo'): Promise<NotifyLinkState> {
    return this.call('notify.link.status', { provider });
  }

  async cancelLink(provider: 'telegram' | 'zalo'): Promise<void> {
    await this.call('notify.link.cancel', { provider });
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
