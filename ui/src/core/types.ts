// Types of the local RPC contract (docs/reference/local-rpc.md, core/internal/rpc/api.go,
// core/internal/model/model.go). Keep these three in sync; never change one alone.

export const PROTOCOL_VERSION = 1;

/** 'webcam': a camera of the computer the core runs on; info.serial is its id.
 *  'phone': a paired phone's own camera. */
export type Vendor = 'hikvision' | 'dahua' | 'onvif' | 'rtsp' | 'webcam' | 'phone';
export type StreamKind = 'main' | 'sub';
export type Codec = 'h264' | 'h265' | '';
export type Role = 'standalone' | 'hub' | 'client';

export interface StreamInfo {
  codec?: 'h264' | 'h265';
  width?: number;
  height?: number;
}

export interface Channel {
  /** 1-based, as printed on the recorder. */
  index: number;
  name: string;
  online: boolean;
  main: StreamInfo;
  sub: StreamInfo;
  hasPtz: boolean;
  hasAudio: boolean;
}

export interface DeviceInfo {
  vendor: Vendor;
  model?: string;
  serial?: string;
  firmware?: string;
  channelCount: number;
  /** The device's HTTP API did not answer: only its video port did, so channels may be missing. */
  noApi?: boolean;
  /** Channels the user removed; the channel list leaves them out. */
  removed?: number[];
  /** Whether the device encrypts its video: its password fits ('open'), is not
   *  known, is wrong, or the kind of encryption cannot be opened ('foreign'). */
  videoLock?: '' | 'open' | 'needed' | 'wrong' | 'foreign';
}

export interface Device {
  id: string;
  name: string;
  host: string;
  port: number;
  info: DeviceInfo;
  channels: Channel[];
  rtspUrl?: string;
  /** How the core reaches the device; missing means directly by host and port. */
  link?: DeviceLink;
  /** Serial number the vendor cloud knows the device by (link set). */
  cloudSerial?: string;
  /** What the driver can do beyond live view: 'playback', 'ptz'. Missing on older cores. */
  capabilities?: string[];
  /** Set on a device of another Hub seen through it (role "client"); its id starts with "r-". */
  remote?: { hubId: string; hubName: string };
  /** Camera group the device sits in (only a device with one channel joins one). */
  groupId?: string;
  /** The user turned the events the device itself sends off; missing means on. */
  eventsOff?: boolean;
}

/** What relies on a device's own events (devices.events.get). */
export interface DeviceEventsInfo {
  on: boolean;
  /** Channels recorded around events; `ai`: VNVR's AI still starts a recording there. */
  recording: { channel: number; ai: boolean }[];
  /** Channels whose camera alert rule is on; 0 is the recorder itself. */
  alerts: number[];
  flows: { id: string; name: string }[];
  /** Channels whose event clips go to the user's storage. */
  clips: number[];
}

/** One channel of a recorder in a group. */
export interface GroupChannel {
  deviceId: string;
  channel: number;
}

/** A user-made group of cameras, shown like a recorder. A separate camera names its one group (Device.groupId). */
export interface DeviceGroup {
  id: string;
  name: string;
  /** Channels of recorders in it. They stay in their recorder too, and may be in several groups. */
  channels?: GroupChannel[];
}

export interface Found {
  /** How it was found; 'port' means a vendor port answered (no multicast reply), 'vnvr' a VNVR Hub. */
  via: 'onvif' | 'sadp' | 'dhip' | 'port' | 'vnvr';
  vendor?: Vendor;
  host: string;
  port?: number;
  mac?: string;
  model?: string;
  serial?: string;
  interface: string;
  /** false for a factory-new device that still needs a password. */
  activated?: boolean;
  /** Brand hinted by a brand-specific port ('xmeye', 'tapo', 'tuya'); see LAN_BRANDS. */
  brand?: string;
  /** Set when this is a VNVR Hub, not a camera or recorder (docs/reference/hub-discovery.md). */
  hub?: FoundHub;
}

/** A VNVR Hub found on the local network. */
export interface FoundHub {
  id: string;
  name: string;
  /** It answered the signed query, so id is proven; false when seen only through mDNS. */
  verified: boolean;
  pk?: string;
  hs?: boolean;
}

/** What a Tools scan row is. */
export type HostKind = 'camera' | 'recorder' | 'router' | 'computer' | 'printer' | 'phone' | 'other';

/** Anything the Tools scan saw on the LAN. */
export interface NetHost {
  ip: string;
  mac?: string;
  /** Maker registered for the MAC prefix. */
  maker?: string;
  hostname?: string;
  kind: HostKind;
  vendor?: Vendor;
  brand?: string;
  model?: string;
  serial?: string;
  /** Web (CGI/ISAPI/ONVIF) port of a camera or recorder. */
  port?: number;
  /** Open TCP ports among the common ones tried. */
  ports?: number[];
  activated?: boolean;
  /** SSDP SERVER header. */
  server?: string;
  via: string[];
  interface?: string;
  /** This computer. */
  self?: boolean;
  /** Set when the address belongs to a device added to VNVR. */
  deviceId?: string;
}

export interface ToolsConnectParams {
  host: string;
  port?: number;
  vendor?: Vendor;
  mac?: string;
  username: string;
  password: string;
}

/** A tool login (id, "tool-…") for a device not added, or the added device's id. */
/** tools.activate: give a factory-new Hikvision or Dahua device its admin password. */
export interface ToolsActivateParams {
  host: string;
  port?: number;
  vendor: Vendor;
  /** Required for Dahua: the setup goes by MAC. */
  mac?: string;
  password: string;
}

export interface ToolsActivateResult {
  /** The account the device now has (admin). */
  username: string;
}

// ---- Internet speed test (tools.speed.*) ----

export type SpeedPhase = 'ping' | 'download' | 'upload';
/** Where the test ran, and the site's public address. */
export interface SpeedServer {
  colo?: string;
  city?: string;
  country?: string;
  publicIp?: string;
}
export interface SpeedProgress {
  phase: SpeedPhase;
  /** Live Mbps, or the last round trip in ms while pinging. */
  value: number;
  fraction: number;
  pingMs?: number;
  jitterMs?: number;
  downMbps?: number;
  upMbps?: number;
  server?: SpeedServer;
}
export interface SpeedResult {
  at: string;
  pingMs: number;
  jitterMs: number;
  downMbps: number;
  upMbps: number;
  bytes: number;
  localIp?: string;
  server?: SpeedServer;
}
export type SpeedErrorCode = 'offline' | 'timeout' | 'server' | 'cancelled';
/** tools.speed: a test running (progress) or ended (result or error). */
export interface ToolsSpeedState {
  id: string;
  running: boolean;
  progress?: SpeedProgress;
  result?: SpeedResult;
  error?: SpeedErrorCode;
}

export interface ToolsConnectResult {
  id?: string;
  deviceId?: string;
  vendor?: Vendor;
  info: DeviceInfo;
  host?: string;
  port?: number;
  caps: ConfigCaps;
}

export interface HelloParams {
  proto: number;
  client: string;
  token: string;
}
export interface HelloResult {
  proto: number;
  coreVersion: string;
  role: Role;
}

/** 'dahua-p2p': through Dahua's P2P service by serial number. */
export type DeviceLink = 'dahua-p2p';

export interface AddDeviceParams {
  /** Empty for a cloud link. */
  host: string;
  port?: number;
  vendor?: Vendor;
  username: string;
  password: string;
  name?: string;
  rtspUrl?: string;
  link?: DeviceLink;
  /** With link: the device's serial number. Vendor 'webcam': its id. */
  serial?: string;
  /** Puts the new camera straight into this camera group. */
  groupId?: string;
  /** How the form was filled, for the camera report. */
  source?: 'scan' | 'manual' | 'qr' | 'bulk';
  /** Password of the device's stream encryption. */
  videoKey?: string;
  /** Fail with VideoKey when the video is encrypted and videoKey is missing;
   *  otherwise the device is added and its video stays shut. */
  askVideoKey?: boolean;
}

/** webcams.list: the cameras of this computer. */
export interface WebcamList {
  /** false where VNVR cannot use them (Linux). */
  supported: boolean;
  webcams: Webcam[];
}

export interface Webcam {
  id: string;
  name: string;
  /** The device it was added as, if it was. */
  deviceId?: string;
}

/** diag.report: of a device, of a report made earlier (to add notes), or of the last failed add. */
export interface DiagReportParams {
  deviceId?: string;
  reportId?: string;
  /** As printed on the device. */
  labelModel?: string;
  symptom?: string;
  appVersion?: string;
}

/** The report as it is to be copied: English plain text without anything private. */
export interface DiagReport {
  reportId: string;
  text: string;
}

/** Debug mode: on until `until` (RFC 3339), then it turns itself off. */
export interface DiagDebug {
  on: boolean;
  until?: string;
}

/** Anonymous install statistics. Builds from source are not `available` and send nothing. */
export interface Stats {
  available: boolean;
  asked: boolean;
  enabled: boolean;
}

export interface LiveOpenParams {
  deviceId: string;
  channel: number;
  stream: StreamKind;
  /** Log in to the device first, so a refused login fails as DeviceAuth or
   *  DeviceLocked instead of a stream that never starts. Set on a reopen. */
  check?: boolean;
  /** Why this video is opened a second time, for the core's log. */
  again?: string;
  /** Convert H.265 to H.264: this webview cannot decode it. */
  transcode?: boolean;
  /** H.264 the webview failed to decode: 1 has its packing put right, 2 its
   *  pictures (decoded and encoded afresh by the core). */
  repair?: number;
  /** Send JPEG pictures instead of video (compatibility mode). */
  compat?: boolean;
}
export interface LiveTicket {
  /** The video comes as H.264 converted from H.265. */
  converted?: boolean;
  /** JPEG pictures come instead of video. */
  compat?: boolean;
  trackId: string;
  /** POST an SDP offer here with `Authorization: Bearer <token>` (WebRTC, H.264). */
  webrtcUrl: string;
  /** WebSocket with `?token=` carrying fMP4 (MSE, H.265). */
  mseUrl: string;
  /** Single use, valid for 60 s. */
  token: string;
  expiresAt: string;
  codec: Codec;
  /** 'standard': a remote Hub sent its sub stream in place of the main one,
   *  because the video goes through VNVR's relay and the Hub has used its
   *  plan's HD remote viewing (docs/reference/relay-licence.md). */
  quality?: 'standard';
}

export interface Snapshot {
  mime: string;
  /** base64 */
  data: string;
}

export type StreamState = 'playing' | 'reconnecting' | 'offline' | 'closed';
export interface StreamStateNotice {
  trackId: string;
  state: StreamState;
  reason?: string;
}

/** PTZ speeds in -1..1 (0 = no motion on that axis). Mirrors PR #6 (contract/ptz). */
export interface PtzMoveParams {
  deviceId: string;
  channel: number;
  pan: number;
  tilt: number;
  zoom: number;
}
export interface PtzChannelParams {
  deviceId: string;
  channel: number;
}
export interface PtzPresetParams extends PtzChannelParams {
  /** 1-based */
  preset: number;
}

/** One recorded stretch; times are RFC 3339 instants. */
export interface Recording {
  start: string;
  end: string;
  /** Recorded for an alarm or motion rather than on schedule. */
  event: boolean;
}
export interface RecordingsSearchParams {
  deviceId: string;
  channel: number;
  from: string;
  to: string;
  /** 'computer': recorded by VNVR on the computer the device is on, not by the recorder. */
  source?: 'recorder' | 'computer';
}
export interface PlaybackOpenParams extends LiveOpenParams {
  /** As in RecordingsSearchParams. */
  source?: 'recorder' | 'computer';
  /** RFC 3339 instant to start from. */
  start: string;
  /** 1 (default), 2, 4 or 8; only for devices with the 'speed' capability. */
  speed?: number;
}

/** 'violation': an AI rule's finding (raw = the rule type). */
export type EventKind = 'motion' | 'line' | 'intrusion' | 'videoloss' | 'tamper' | 'person' | 'vehicle' | 'other' | 'violation';
export const EVENT_KINDS: readonly EventKind[] = ['motion', 'line', 'intrusion', 'person', 'vehicle', 'videoloss', 'tamper', 'other', 'violation'];

/** An alarm or detection reported by a device (named so it does not shadow the DOM Event). */
export interface DeviceEvent {
  id: number;
  deviceId: string;
  /** 1-based; 0 when the event is for the device itself. */
  channel: number;
  kind: EventKind;
  /** RFC 3339 instants; end is absent while the event is still going on. */
  start: string;
  end?: string;
  /** The vendor's own event code, e.g. "VideoMotion". */
  raw?: string;
  /** 'ai' when VNVR's own detection raised it; absent for the device's events. */
  source?: 'ai';
  /** A picture of the event is stored: fetch it with events.snapshot. */
  snapshot?: boolean;
  /** Enrolled people recognised in an AI person event (this computer only). */
  people?: { id: string; name: string }[];
}
/** VNVR's own person/vehicle detection for one channel (ai.settings.*). */
export interface AISettings {
  /** Off by default. */
  enabled: boolean;
  /** False when this computer has no detector (vnvr-ai, models or ONNX Runtime missing). */
  available: boolean;
  /** The detector process is up; it only runs while at least one channel is on. */
  running: boolean;
  provider?: 'coreml' | 'directml' | 'cpu';
  /** Last detector failure, English. */
  error?: string;
  /** Set while the AI files (models, ONNX Runtime) are not on this computer yet. */
  download?: AIDownload;
  /** The channel's detection filter. */
  config: AIChannelConfig;
  /** The detector in use and, for the built-in one, the model that runs now. */
  detector?: AIDetector;
  model?: string;
  /** The detectors this camera uses. Older cores leave it out. */
  detectors?: AIDetector[];
  /** Classes the active detector reports, for the kind choices. */
  classes: string[];
}

/** A point of a zone, normalised 0–1 from the top-left of the picture. */
export interface ZonePoint {
  x: number;
  y: number;
}
/**
 * A detection zone (3–12 points; a track counts when its bottom-centre is inside)
 * or a counting line (type 'line', exactly 2 points A and B). Crossing a line
 * towards the right-hand side of A→B on the screen is "in", the other way "out";
 * swap A and B to reverse it. A line filters nothing.
 */
export interface Zone {
  /** [a-z0-9]{1,16}, unique in the channel; alert rules refer to polygons. */
  id: string;
  /** Absent or 'area': a polygon. 'line': a counting line. */
  type?: 'area' | 'line';
  name?: string;
  points: ZonePoint[];
}
export type AISensitivity = 'low' | 'medium' | 'high';
/** What VNVR's AI reports on one channel. */
export interface AIChannelConfig {
  /** person, car, motorbike, truck, bus, bicycle or a custom class; empty = every class. */
  kinds: string[];
  sensitivity: AISensitivity;
  /** At most 4 polygons (empty = the whole picture) and 4 counting lines. */
  zones: Zone[];
  /** Least time between two AI events of one kind on the channel; 0 = none. */
  cooldownSec: number;
  /** Rules that find violations; at most 16. */
  rules?: AIRule[];
  /** Read licence plates (main stream, far more CPU). Older cores leave it out. */
  plates?: boolean;
  /** Recognise enrolled people (main stream). */
  people?: boolean;
  /** The camera's own models, run side by side; empty: the default one. */
  models?: AIModelUse[];
  /** Analyse the main stream, for small things. */
  detail?: boolean;
}
/** A detector of a camera and the zones it works in (none: the whole picture). */
export interface AIModelUse {
  id: string;
  zones: string[];
}
/** How one detector of a camera does. */
export interface AIModelState {
  id: string;
  name: string;
  provider?: string;
  model?: string;
  ms?: number;
  loading?: boolean;
  /** English. */
  error?: string;
}
/** ai.settings.set: every field but the channel is optional; missing keeps the value. */
export interface AISettingsPatch extends Partial<AIChannelConfig> {
  deviceId: string;
  channel: number;
  enabled?: boolean;
}

/** Which section an alert belongs to: the camera's own events, or VNVR's AI. */
export type AlertScope = 'camera' | 'ai';
/** One scope of a per-camera alert rule. */
export interface AlertPart {
  enabled: boolean;
  kinds: EventKind[];
  /** Ids of the channel's AI zones (ai scope, channel rules only); empty = anywhere. */
  zones?: string[];
  /** '' = always, else 168 cells of 'a' (alert) or '-' (not), Monday 00:00 first. */
  schedule?: string;
  cooldownSec: number;
  /** Violation alerts per hour per rule type (ai scope; 0/absent = 10); the rest go out as one summary. */
  maxPerHour?: number;
}
/** The alert rule of a recorder (channel 0) or a camera: one part per scope, each optional. */
export interface AlertRule {
  camera?: AlertPart;
  ai?: AlertPart;
}
/** A rule and where it applies: channel 0 is the device's default. */
export interface StoredAlertRule {
  deviceId: string;
  channel: number;
  rule: AlertRule;
}
export type AlertResult =
  | 'no-rule' | 'rule-off' | 'kind' | 'zone' | 'schedule' | 'stale' | 'cooldown' | 'budget' | 'no-provider' | 'quiet' | 'sent';
/** One event's check (alerts.recent). */
export interface AlertCheck {
  eventId: number;
  at: string;
  deviceId: string;
  channel: number;
  kind: EventKind;
  source?: 'ai' | 'device';
  result: AlertResult;
}

/** What was lost (docs/reference/local-rpc.md, outages.*). */
export type OutageKind = 'device' | 'camera' | 'recording' | 'diskFull' | 'diskAway' | 'vnvr';
/** ok; failing: lost, not for long enough yet; lost; unknown; off: not watched; skipped: cannot be watched, or not now. */
export type OutageState = 'ok' | 'failing' | 'lost' | 'unknown' | 'off' | 'skipped';
export interface OutageCamera {
  channel: number;
  name: string;
  state: OutageState;
  since?: string;
  unstable?: boolean;
}
export interface OutageDevice {
  id: string;
  name: string;
  state: OutageState;
  since?: string;
  unstable?: boolean;
  /** It answers, but this login may not read its cameras. */
  refused?: boolean;
  /** Empty for a single camera. */
  cameras: OutageCamera[];
}
/** One line of the history; no end: still lost. */
export interface Outage {
  id: number;
  kind: OutageKind;
  deviceId?: string;
  channel?: number;
  /** Names as they were then. */
  device?: string;
  camera?: string;
  cameras?: number;
  start: string;
  end?: string;
  /** Why it ended without coming back (removed, off), or why VNVR did not run (stopped, sleep). */
  reason?: 'removed' | 'off' | 'stopped' | 'sleep';
}
/** A chat linked to an account of Settings, Notifications, or the webhook (account "webhook", no chat). */
export interface OutageTarget {
  account: string;
  chat?: string;
}
export interface OutageConfig {
  enabled: boolean;
  /** 60 to 3600. */
  waitSec: number;
  send: boolean;
  /** Who gets the messages; at least one while send is on. */
  to: OutageTarget[];
  quietStart?: string;
  quietEnd?: string;
  offDevices: string[];
  offCameras: { deviceId: string; channel: number }[];
}
export interface Outages {
  config: OutageConfig;
  status: { checked?: string; devices: OutageDevice[]; other: Outage[] };
}

/** State of VNVR's own detection on this computer (docs/reference/ai-detectors.md). */
export type AIState = 'off' | 'missing' | 'downloading' | 'starting' | 'running' | 'failed' | 'paused';
/** ai.status, and the ai.status notification whenever it changes. */
export interface AIStatus {
  /** off: no channel is on; missing: the AI files are not on this computer yet. */
  state: AIState;
  /** 'coreml' | 'cpu' | 'directml' | 'http' */
  provider?: string;
  /** The detector in use. */
  detector: AIDetector;
  /** The built-in model file that runs now, e.g. 'yolox_s_416'. */
  model?: string;
  download?: AIDownload;
  channels: AIChannelState[];
  /** Channels this computer should handle at once (CPU 4, accelerators 8, http 16); more only warns. */
  recommendedMax: number;
  /** What recommendedMax bounds: a camera with two models counts twice. */
  load?: number;
  /** English. */
  error?: string;
  /** AI is paused on this computer (ai.pause): nothing runs, the settings stay. */
  paused?: boolean;
  /** What is turned on and running. */
  features?: AIFeature[];
  /** The kinds of monitoring switched off (ai.modules.set). */
  off?: AIModule[];
  /** Cameras with AI on that nothing switched on needs. */
  idle?: number;
  /** Monitoring goes on after the app is quit. */
  background?: boolean;
}
/** One AI feature; cameras is gates for 'gates'. */
export interface AIFeature {
  id: 'detect' | 'count' | 'rules' | 'plates' | 'gates' | 'people';
  cameras: number;
  running: number;
  problems?: number;
}
/** One channel as the detector sees it. */
export interface AIChannelState {
  deviceId: string;
  channel: number;
  enabled: boolean;
  running: boolean;
  /** Frames analysed per second. */
  fps?: number;
  /** Time to analyse one frame, ms. */
  detectMs?: number;
  /** Counting lines and rules in the channel's settings, and whether it reads plates. */
  lines?: number;
  rules?: number;
  readPlates?: boolean;
  /** Enrolled people are looked for here; peopleState while it runs. */
  knownPeople?: boolean;
  peopleState?: 'on' | 'empty' | 'unavailable';
  /** How well this camera sees faces; absent until enough people walked past. */
  faceView?: 'good' | 'fair' | 'poor';
  /** 'on' while plates are read; 'unavailable' when the plate models are missing. */
  plates?: 'on' | 'unavailable';
  /** Time of one plate look (detector + OCR), ms. */
  plateMs?: number;
  /** The models the camera uses. Older cores leave it out. */
  models?: AIModelState[];
  /** RFC 3339: the last detection on this channel. */
  lastAt?: string;
  /** English. */
  error?: string;
}
/** A detector: the built-in model, a model pack (ONNX + vnvr-model.json) or an HTTP plugin. */
export interface AIDetector {
  id: string;
  kind: 'builtin' | 'pack' | 'http';
  name: string;
  version?: string;
  license?: string;
  source?: string;
  /** http plugins only. */
  url?: string;
  /** VNVR classes it produces: person, bicycle, car, motorcycle, bus, truck or a custom class. */
  classes: string[];
  bytes?: number;
  /** English: why it cannot be used now. */
  error?: string;
  /** It came from the model market. */
  market?: boolean;
}
/** ai.detectors.addPack: a folder or .zip on this computer (path), or the https address of a .zip (url). */
export interface AIPackParams {
  path?: string;
  url?: string;
  /** Takes the place of the pack with the same id. */
  replace?: boolean;
  accept: boolean;
}
export type AIModelFormat = 'yolox' | 'yolov5' | 'yolov8';
/** An .onnx file being added and what it says about itself (ai.detectors.draft). */
export interface AIDraft {
  id: string;
  file: string;
  bytes: number;
  name?: string;
  /** What its output can be, the likeliest first. */
  formats: AIModelFormat[];
  /** Classes it would have in each format; 0: not known. */
  counts: Partial<Record<AIModelFormat, number>>;
  width?: number;
  height?: number;
  /** It takes no other picture size. */
  fixed?: boolean;
  labels?: string[];
}
/** What the user says about a draft; what is left out is usual for the format. */
export interface AIOwnModel {
  draft: string;
  name: string;
  format: AIModelFormat;
  width: number;
  height: number;
  labels: string[];
  /** Labels to report; none: all. */
  detect?: string[];
  color?: 'rgb' | 'bgr';
  letterbox?: 'center' | 'topleft';
  scale?: number;
  threshold?: number;
}
/** Runs a draft on a picture (base64 JPEG or PNG), else on one of the camera now. */
export interface AIDraftTryParams {
  model: AIOwnModel;
  deviceId?: string;
  channel?: number;
  picture?: string;
}
export interface AIDraftTry {
  /** base64 JPEG */
  picture: string;
  /** box: x1, y1, x2, y2 as shares of the picture; score: the model's own, from 0.05. */
  seen: { class: string; score: number; box: [number, number, number, number] }[];
  ms: number;
}
/** How far the model being added is downloaded; total 0: not known. id: a model of the market. */
export interface AIAddProgress {
  id?: string;
  done: number;
  total: number;
}
/** A model of the market (github.com/vnvr-app/vnvr-market). */
export interface AIMarketModel {
  id: string;
  name: string;
  version: string;
  license: string;
  author: string;
  homepage: string;
  /** By language. */
  description: Record<string, string>;
  classes: string[];
  bytes: number;
  /** other: the user added a model with this id themselves. */
  state?: 'installed' | 'update' | 'other';
  installed?: string;
  tooNew?: boolean;
}
export interface AIMarket {
  models: AIMarketModel[];
  /** RFC 3339: when the list was read. */
  at: string;
  offline?: boolean;
}
export type AICloudKind = 'claude' | 'openai' | 'gemini' | 'gdecision' | 'openrouter' | 'custom' | 'gvision';
/** An account at a cloud AI. Its key never comes back from the core. */
export interface AICloudService {
  id: string;
  kind: AICloudKind;
  name: string;
  /** custom only. */
  url?: string;
  model?: string;
  dailyMax: number;
  hasKey: boolean;
  /** Pictures it got today. */
  today: number;
}
export interface AICloudServiceParams {
  id?: string;
  kind: AICloudKind;
  name: string;
  url?: string;
  model?: string;
  dailyMax: number;
  /** Empty keeps the one there is. */
  key?: string;
  accept: boolean;
}
/** A question a service is asked about a camera from time to time; yes makes an event called name. */
export interface AICloudCheck {
  id: string;
  service: string;
  name: string;
  question: string;
  /** Seconds between two pictures. */
  every: number;
  /** Only this area of the picture is sent. */
  zone?: string;
  schedule?: string;
  enabled: boolean;
}
export type AICloudVerdict = 'yes' | 'no' | 'unsure';
export interface AICloudCheckState extends AICloudCheck {
  deviceId: string;
  channel: number;
  /** RFC 3339. */
  lastAt?: string;
  answer?: AICloudVerdict;
  reason?: string;
  /** English t() key, data for its placeholders. */
  error?: string;
  data?: Record<string, string>;
}
export interface AICloud {
  services: AICloudService[];
  checks: AICloudCheckState[];
}
export interface AICloudAnswer {
  answer: AICloudVerdict;
  reason: string;
  ms: number;
}
/** ai.detectors.addHttp; classes maps the plugin's labels to VNVR classes. */
export interface AIHttpParams {
  name: string;
  url: string;
  classes?: Record<string, string>;
  minConfidence?: number;
  timeoutMs?: number;
  /** The user takes responsibility for the model; refused without it. */
  accept: boolean;
}
export interface AITestResult {
  ok: boolean;
  ms?: number;
  /** English. */
  error?: string;
}
export interface AIChannelSwitch {
  deviceId: string;
  channel: number;
  enabled: boolean;
}

/** Recording on this computer: folder, disk policy and the disk itself. */
export interface RecordingConfig {
  /** Master switch: nothing records on this computer until it is on (off by default). */
  enabled: boolean;
  dir: string;
  /** Delete files older than this; 0 keeps them until space is needed. */
  retentionDays: number;
  /** Below this much free space the oldest files are deleted. */
  minFreePercent: number;
  free: number;
  total: number;
  /** Bytes of VNVR recordings. */
  used: number;
  /** Recording stopped: the disk is almost full (under 10% or 10 GB). */
  paused?: boolean;
  /** Used until a folder is chosen, and while that one is not connected. Older cores leave it out. */
  defaultDir?: string;
  /** The chosen folder (a NAS) is not connected; `fallback` is used until it is. */
  offline?: boolean;
  fallback?: string;
  /** The folder in use is on another machine. */
  network?: boolean;
  /** Channels set to record. */
  channels: number;
  /** The computer is being kept from sleeping (a channel records). */
  keepAwake: boolean;
  /** How the service keeps running: Windows service, starts at login (macOS), or while the app is open. */
  background: 'service' | 'login' | 'app';
}
/** The user of a network folder (Windows, \\server\share). */
export interface RecordingLogin {
  username: string;
  password: string;
}
export interface RecordingConfigPatch {
  enabled?: boolean;
  dir?: string;
  retentionDays?: number;
  minFreePercent?: number;
  login?: RecordingLogin;
}
/** What a folder is like, before it is chosen. */
export interface RecordingFolderCheck {
  dir: string;
  network: boolean;
  free: number;
  total: number;
  /** Bytes per second, writing a test file. */
  speed: number;
}
/** Pictures VNVR keeps by itself (core package pictures). */
export const PICTURE_KINDS = ['events', 'objects', 'plates', 'violations', 'scan', 'people'] as const;
export type PictureKind = (typeof PICTURE_KINDS)[number];
/** Ages (days) the core adds pictures up by; 0 is every picture. */
export const PICTURE_AGES = [0, 1, 3, 7, 14] as const;
export interface StorageTotal {
  count: number;
  bytes: number;
}
export interface PictureUsage extends StorageTotal {
  kind: PictureKind;
  /** What clearing leaves alone: confirmed violations, faces waiting for an answer. */
  kept: StorageTotal;
  /** What clearing deletes, by age, counted back from measuredAt. */
  ages: ({ days: number } & StorageTotal)[];
}
export interface StorageClear extends StorageTotal {
  kinds: PictureKind[];
  before: string;
  /** Files that could not be deleted; clearing again tries them again. */
  failed: number;
  endedAt?: string;
  error?: string;
}
/** What pictures and recordings take on this computer: the last measurement. */
/** Where the pictures VNVR takes by itself go. */
export interface PictureFolder {
  /** Chosen; empty: defaultDir. */
  dir: string;
  defaultDir: string;
  /** Where new ones go now: defaultDir while `dir` is offline. */
  inUse: string;
  offline?: boolean;
  network?: boolean;
  free: number;
  total: number;
  /** Folders used before that do not answer: their pictures cannot be shown. */
  away?: string[];
}

export interface StorageInfo {
  /** Measuring runs on its own: ask again until it is done. */
  measuring: boolean;
  measuredAt?: string;
  error?: string;
  pictures: PictureUsage[];
  recordings: ({ trigger: 'continuous' | 'event' } & StorageTotal)[];
  /** Clips and pictures the user saved. */
  saved: StorageTotal;
  disk: { free: number; total: number };
  /** Only when recordings go to another disk. */
  recordingDisk?: { free: number; total: number };
  clearing?: StorageClear;
  cleared?: StorageClear;
}
export type LocalRecordingMode = 'continuous' | 'schedule' | 'events';
/** Changes to a channel's recording; omitted fields are kept. */
export interface LocalRecordingPatch {
  stream?: StreamKind;
  mode?: LocalRecordingMode;
  schedule?: string;
  eventKinds?: EventKind[];
  preSeconds?: number;
  postSeconds?: number;
}
/** One channel's recording on this computer, in parallel with the recorder. */
export interface LocalRecordingSettings {
  enabled: boolean;
  stream: StreamKind;
  /** Continuous (default), a weekly schedule, or only around events. */
  mode: LocalRecordingMode;
  /**
   * 168 characters, one per hour from Monday 00:00 to Sunday 24:00 in the
   * computer's local time: '-' off, 'c' continuous, 'e' events only.
   */
  schedule: string;
  /** Kinds that start event recording (device and AI events). */
  eventKinds: EventKind[];
  /** Kept from before an event (0–30 s). */
  preSeconds: number;
  /** Kept after the last event ends (0–120 s). */
  postSeconds: number;
  /** waiting: events only, no event now; idle: off this hour by the schedule. */
  state: 'off' | 'starting' | 'recording' | 'retrying' | 'paused' | 'waiting' | 'idle';
  /** English. */
  error?: string;
  /** Bits per second. */
  bitrate?: number;
}
/** A file recorded on this computer (about ten minutes). */
export interface LocalRecording {
  id: number;
  start: string;
  end: string;
  size: number;
  stream: StreamKind;
  /** Recorded continuously, or around events. */
  trigger: 'continuous' | 'event';
}

/** The one-time download of the AI files; turning AI on starts it. */
export interface AIDownload {
  state: 'idle' | 'downloading' | 'done' | 'failed';
  received: number;
  total: number;
  error?: string;
}

/** Where alerts can be sent (Settings → Notifications). */
export type NotifyProviderId = IdentityProvider | 'webhook';
/** What messages are sent as: a Telegram bot, a Zalo bot or a personal Zalo account. */
export type IdentityProvider = 'telegram' | 'zalo' | 'zalochat';
/** A chat an identity may send to: Telegram numeric ids or "@channelname", Zalo Chat "user:<id>" or "group:<id>". */
export interface NotifyChat {
  id: string;
  name?: string;
}
/** An account messages are sent from. There may be any number per provider; its token or sign-in never comes back. */
export interface NotifyIdentity {
  id: string;
  provider: IdentityProvider;
  name: string;
  /** Alerts go to its chats. Scenarios may use it either way. */
  enabled: boolean;
  chats: NotifyChat[];
  /** "HH:MM" local time; both empty means no quiet hours. */
  quietStart?: string;
  quietEnd?: string;
  /** The bot's or the Zalo account's own name. */
  account?: string;
  /** Bot id and the last characters only, e.g. "123456:••••abcd". */
  tokenMasked?: string;
  /** 'chats': no chat yet; 'token': none saved; 'lost': the provider no longer takes the token or the sign-in. */
  state: 'ok' | 'chats' | 'token' | 'lost';
  /** Names of the scenarios that send through it. */
  usedBy: string[];
}
/** notify.identity.set: without id a new bot (provider and token needed); token omitted keeps the saved one. */
export interface NotifyIdentitySet extends Pick<NotifyIdentity, 'name' | 'enabled' | 'chats' | 'quietStart' | 'quietEnd'> {
  id?: string;
  provider?: IdentityProvider;
  token?: string;
}
/** Signing in to Zalo Chat with a QR code. 'other': another account than the identity's. */
export interface NotifySignIn {
  state: '' | 'starting' | 'qr' | 'scanned' | 'done' | 'expired' | 'declined' | 'other' | 'failed' | 'stopped';
  /** PNG in base64. */
  qr?: string;
  name?: string;
  /** The identity, when done. */
  id?: string;
  error?: { code: number; message: string };
}
/** A webhook: VNVR POSTs each alert as JSON to the address. */
export interface WebhookConfig {
  enabled: boolean;
  hasUrl: boolean;
  /** "https://host/…": the path may hold a secret, so it never comes back. */
  urlMasked?: string;
  hasSecret: boolean;
  quietStart?: string;
  quietEnd?: string;
}
/** url / secret omitted keep the saved value, "" deletes it. */
export interface WebhookConfigSet {
  enabled: boolean;
  url?: string;
  secret?: string;
  quietStart?: string;
  quietEnd?: string;
}
/** notify.verify: the bot a token belongs to. */
export interface BotInfo {
  botId: string;
  botName: string;
}

/** Linking a chat with a 6-digit code (notify.link.*). '' = never started. */
export type LinkStateName = '' | 'waiting' | 'linked' | 'failed' | 'expired' | 'stopped';
export interface NotifyLinkState {
  /** The identity. */
  id: string;
  state: LinkStateName;
  code?: string;
  expiresAt?: string;
  botName?: string;
  chatId?: string;
  chatName?: string;
  /** Set when failed: an RPC error (code, message). */
  error?: { code: number; message: string };
}

/** notify.config.get: every identity and the webhook. */
export interface NotifyConfig {
  identities: NotifyIdentity[];
  webhook: WebhookConfig;
  /** Ids of the identities, and 'webhook', that are on and fully set up. */
  ready: string[];
}

export interface EventsListParams {
  deviceId?: string;
  /** Needs deviceId. */
  channel?: number;
  kind?: EventKind;
  /** Events that started in [from, to), at most 31 days apart. */
  from: string;
  to: string;
  /** Default 200, at most 1000. */
  limit?: number;
  /** 'ai': only events raised by VNVR's own detection; 'device': only the devices'. */
  source?: 'ai' | 'device';
}
/** What happens when a vehicle goes in or out (ai.visits.alerts). */
export interface VisitAlerts {
  in: boolean;
  out: boolean;
  unknown: boolean;
  overstay: boolean;
  notice: boolean;
  message: boolean;
  picture: boolean;
  /** '' (always) or 168 cells of 'a' or '-'. */
  schedule?: string;
}
/** A kind of monitoring switched for every camera. */
export type AIModule = 'visits' | 'count' | 'rules' | 'vehicle' | 'person' | 'people';
/** Sent when an event starts and again, with the same id, when it ends. */
export interface EventNotice {
  event: DeviceEvent;
}

/** A file the core saved for the user (absolute path). */
export interface SavedFile {
  path: string;
  /** Also recorded in the audit log. */
  sha256?: string;
}

/** Every method with its params and result. */
// ---- Security health check (docs/reference/local-rpc.md "Kiểm tra bảo mật") ----

export type SecuritySeverity = 'info' | 'warn' | 'critical';
/** A change the core makes on the device only after the user clicks and confirms. */
export type SecurityAction = 'upnp.off' | 'p2p.off';
export interface SecurityFinding {
  /** p2p, upnp, password.default, password.weak, firmware.<CVE>, telnet, ssh, http, onvif.anonymous */
  id: string;
  severity: SecuritySeverity;
  /** English, the UI shows its own copy by id and falls back to these. */
  title: string;
  detail?: string;
  fix: string;
  params?: Record<string, string>;
  links?: { label: string; url: string }[];
  action?: SecurityAction;
  /** Best estimate: say "may be affected". */
  uncertain?: boolean;
  /** The user chose "Keep as is". */
  acknowledged?: boolean;
}
export interface DeviceSecurity {
  deviceId: string;
  checkedAt: string;
  findings: SecurityFinding[];
  /** p2p, upnp, password, firmware, ports, onvif */
  checked: string[];
  error?: string;
}
export interface SecurityResult {
  devices: DeviceSecurity[];
  lastRunAt?: string;
  nextRunAt?: string;
}
export interface SecurityAlert {
  deviceId: string;
  deviceName: string;
  finding: SecurityFinding;
}

export interface Methods {
  hello: [HelloParams, HelloResult];
  'devices.list': [Record<string, never>, { devices: Device[]; groups?: DeviceGroup[]; order?: Record<string, string[]> }];
  'devices.order.set': [{ unitId: string; keys: string[] }, Record<string, never>];
  'groups.add': [{ name: string; deviceIds?: string[]; channels?: GroupChannel[] }, { group: DeviceGroup }];
  'groups.update': [{ groupId: string; name: string; channels?: GroupChannel[] }, { group: DeviceGroup }];
  'groups.remove': [{ groupId: string }, Record<string, never>];
  'devices.add': [AddDeviceParams, { device: Device }];
  'webcams.list': [Record<string, never>, WebcamList];
  'diag.report': [DiagReportParams, DiagReport];
  'diag.debug.get': [Record<string, never>, DiagDebug];
  'diag.debug.set': [{ on: boolean }, DiagDebug];
  'stats.get': [Record<string, never>, Stats];
  'stats.set': [{ enabled: boolean }, Stats];
  'handover.receive.start': [{ long?: boolean; fresh?: boolean }, HandoverCode];
  'handover.receive.stop': [Record<string, never>, Record<string, never>];
  'handover.receive.open': [{ data: string }, HandoverPreview];
  'handover.receive.preview': [Record<string, never>, { preview?: HandoverPreview }];
  'handover.receive.apply': [{ importId: string; plan: string; include?: string[] }, HandoverResult];
  'handover.receive.discard': [Record<string, never>, Record<string, never>];
  'devices.remove': [{ deviceId: string }, Record<string, never>];
  'devices.channels.set': [{ deviceId: string; remove?: number[]; restore?: boolean }, { device: Device }];
  'devices.events.get': [{ deviceId: string }, DeviceEventsInfo];
  'devices.events.set': [{ deviceId: string; on: boolean }, { device: Device }];
  'devices.refresh': [{ deviceId: string }, { device: Device }];
  'discovery.scan': [{ timeoutMs?: number }, { found: Found[] }];
  'tools.scan': [{ timeoutMs?: number }, { hosts: NetHost[] }];
  'tools.connect': [ToolsConnectParams, ToolsConnectResult];
  'tools.close': [{ id: string }, Record<string, never>];
  'tools.activate': [ToolsActivateParams, ToolsActivateResult];
  'tools.speed.start': [Record<string, never>, ToolsSpeedState];
  'tools.speed.cancel': [Record<string, never>, Record<string, never>];
  'live.open': [LiveOpenParams, LiveTicket];
  'live.close': [{ trackId: string }, Record<string, never>];
  'snapshot.get': [{ deviceId: string; channel: number }, Snapshot];
  'settings.get': [{ key: string }, { value: string }];
  'settings.set': [{ key: string; value: string }, Record<string, never>];
  'ptz.move': [PtzMoveParams, Record<string, never>];
  'ptz.stop': [PtzChannelParams, Record<string, never>];
  'ptz.preset.goto': [PtzPresetParams, Record<string, never>];
  'talk.open': [{ deviceId: string; channel: number }, { talkId: string; sampleRate: number }];
  'talk.data': [{ talkId: string; data: string }, Record<string, never>];
  'talk.close': [{ talkId: string }, Record<string, never>];
  'recordings.search': [RecordingsSearchParams, { recordings: Recording[] }];
  'playback.open': [PlaybackOpenParams, LiveTicket];
  'clip.start': [{ trackId: string; boxes?: ClipBoxes }, { clipId: string; path: string }];
  'clip.stop': [{ clipId: string }, { path: string; bytes: number; sha256?: string; boxes?: boolean }];
  'clip.boxes.cancel': [{ clipId: string }, Record<string, never>];
  'image.save': [{ deviceId: string; channel: number; data: string }, SavedFile];
  'events.list': [EventsListParams, { events: DeviceEvent[] }];
  'events.snapshot': [{ id: number }, Snapshot];
  'ai.settings.get': [{ deviceId: string; channel: number }, AISettings];
  'ai.settings.set': [AISettingsPatch, AISettings];
  'ai.download': [Record<string, never>, AIDownload];
  'ai.status': [Record<string, never>, AIStatus];
  'ai.watch': [{ deviceId: string; channel: number; on: boolean }, unknown];
  'ai.search': [AISearchParams, AISearchResult];
  'ai.stats': [AIStatsParams, AIStatsResult];
  'devices.exportQr': [{ deviceId: string }, DeviceExportQR];
  'ai.counts.adjust': [AICountsAdjustParams, Record<string, never>];
  'ai.rules.types': [Record<string, never>, { types: AIRuleType[] }];
  'ai.violations.list': [AIViolationsListParams, AIViolationsListResult];
  'ai.violations.review': [{ id: number; status: AIViolationStatus; note?: string }, AIViolation];
  'ai.violations.picture': [{ id: number }, Snapshot];
  'ai.objects.list': [AIObjectsListParams, AIObjectsPage];
  'ai.seen.scene': [{ id: number }, SeenScene];
  'ai.seen.recent': [SeenRecentParams, { seen: SeenObject[]; more?: boolean }];
  'ai.plates.search': [AIPlatesSearchParams, AIPlatesSearchResult];
  'ai.plates.recent': [AIPlatesRecentParams, AIPlatesRecentResult];
  'ai.plates.log': [PlateLogParams, PlateLogPage];
  'ai.plates.classes.get': [Record<string, never>, AIPlateClassesResult];
  'ai.plates.classes.set': [PlateClasses, AIPlateClassesResult];
  'ai.people.list': [Record<string, never>, PeopleList];
  'ai.people.add': [{ name: string; agreed: boolean }, KnownPerson];
  'ai.people.actions.set': [{ id: string; actions: PersonActions }, Record<string, never>];
  'ai.people.actions.test': [{ id: string; actions: PersonActions }, { sent: string[] }];
  'ai.people.recent': [Record<string, never>, { recent: Passer[]; minutes: number }];
  'ai.people.learn': [{ id: number; personId: string }, FaceAddResult];
  'ai.people.rename': [{ id: string; name: string }, Record<string, never>];
  'ai.people.remove': [{ id: string }, Record<string, never>];
  'ai.people.face.add': [{ personId: string; data: string }, FaceAddResult];
  'ai.people.face.remove': [{ id: number }, Record<string, never>];
  'ai.people.seen': [{ review?: boolean; personId?: string; before?: number; limit?: number }, PeopleSeen];
  'ai.people.review': [{ id: number; right: boolean; learn?: boolean }, FaceAddResult];
  'ai.pause': [{ paused: boolean }, AIStatus];
  'ai.visits.alerts.get': [Record<string, never>, VisitAlerts];
  'ai.visits.alerts.set': [VisitAlerts, VisitAlerts];
  'ai.background.set': [{ on: boolean }, AIStatus];
  'ai.modules.set': [{ module: AIModule; on: boolean }, AIStatus];
  'ai.gates.list': [{ utcOffsetMin: number }, { gates: GateInfo[]; paused: boolean }];
  'ai.gates.set': [{ gate: Gate; turnOnPlates?: boolean }, GateInfo];
  'ai.gates.delete': [{ id: string }, Record<string, never>];
  'ai.gates.webhook.test': [{ gateId?: string; webhook: GateWebhook }, GateWebhookResult];
  'ai.gates.rollcall': [{ gateId: string; from: string; to: string }, { vehicles: RollCallRow[] }];
  'ai.visits.list': [VisitQuery & { pictures?: boolean }, { visits: Visit[] }];
  'ai.visits.update': [{ id: number; plate?: string; close?: boolean; note?: string }, Visit];
  'ai.visits.export': [VisitQuery & { utcOffsetMin: number; format?: ExportFormat; labels?: string[]; words?: Record<string, string> }, ExportFile];
  'backup.get': [Record<string, never>, BackupInfo];
  'backup.set': [{ config: BackupConfig; passphrase?: string }, BackupInfo];
  'backup.run': [Record<string, never>, BackupInfo];
  'backup.inspect': [{ path: string; passphrase: string }, { manifest: BackupManifest; size: number; newer?: boolean }];
  'backup.restore': [{ path: string; passphrase: string }, { pending: BackupPending }];
  'backup.connect': [{ kind: BackupDriveKind } & BackupDriveParams, { url?: string; info: BackupInfo }];
  'backup.disconnect': [{ kind: BackupDriveKind }, BackupInfo];
  'backup.remoteFiles': [{ kind: BackupDriveKind }, { files: BackupRemoteFile[] }];
  'backup.fetch': [{ kind: BackupDriveKind; id: string }, { path: string }];
  'offsite.get': [Record<string, never>, OffsiteInfo];
  'offsite.set': [{ config: OffsiteConfig; password?: string }, OffsiteInfo];
  'offsite.estimate': [{ config: OffsiteConfig }, OffsiteEstimate];
  'offsite.retry': [Record<string, never>, OffsiteInfo];
  'offsite.files': [OffsiteQuery, { files: OffsiteFile[] }];
  'offsite.scan': [Record<string, never>, { added: number }];
  'offsite.unlock': [{ password: string }, { opened: number }];
  'offsite.open': [{ id: number }, { url: string; mime: string }];
  'offsite.save': [{ id: number }, { path: string }];
  'offsite.delete': [{ ids: number[] }, { deleted: number }];
  'ai.vehicles.export': [{ format?: ExportFormat; labels?: string[]; template?: boolean }, ExportFile];
  'ai.vehicles.parse': [{ name: string; data: string }, { rows: (Omit<FleetVehicle, 'id' | 'created'> & { line: number })[]; bad?: number[]; header?: boolean }];
  'flows.list': [Record<string, never>, FlowsList];
  'flows.save': [{ flow: Flow; accept?: boolean }, FlowState];
  'flows.turn': [{ id: string; on: boolean; accept?: boolean }, FlowState];
  'flows.remove': [{ id: string }, Record<string, never>];
  'flows.runs': [{ id: string }, { runs: FlowRun[] }];
  'flows.try': [{ flow: Flow; event?: string; answers?: Record<string, string> }, { steps: FlowStep[] }];
  'flows.speak': [{ text: string; volume: number; voice?: string; rate?: number }, { instead?: 'key' | 'nokey' | 'service' }];
  'speech.get': [Record<string, never>, SpeechSettings];
  'speech.set': [{ voice: string; rate: number }, SpeechSettings];
  'speech.key.set': [{ service: SpeechService; key: string; region?: string; accept?: boolean }, SpeechSettings];
  'speech.voices': [{ service: SpeechService }, { voices: SpeechVoice[] }];
  'flows.run': [{ flow: Flow; event?: string; cam?: FlowCam; plate?: string; data?: string; accept?: boolean; assume?: boolean }, { run: number }];
  'flows.send': [{ cfg: FlowCfg; values?: Record<string, string>; cam?: FlowCam; accept?: boolean }, FlowSent];
  'python.get': [{ cfg: FlowCfg }, PythonState];
  'python.agree': [{ cfg: FlowCfg; accept: boolean }, PythonState];
  'python.install': [{ cfg: FlowCfg; accept: boolean }, PythonState];
  'python.repo': [{ key: string; url: string }, PythonProject];
  'python.files': [{ cfg: FlowCfg }, PythonProject];
  'python.try': [{ cfg: FlowCfg; values?: Record<string, string>; cam?: FlowCam; accept: boolean }, PythonTried];
  'flows.calls': [{ key?: string }, FlowCalls];
  'mcp.get': [Record<string, never>, McpState];
  'mcp.set': [{ on: boolean; port: number; lan: boolean; accept?: boolean }, McpState];
  'mcp.key.add': [Pick<McpKey, 'name' | 'cams' | 'pictures' | 'plates' | 'control'> & { accept: boolean }, { key: string; state: McpState }];
  'mcp.key.remove': [{ id: string }, McpState];
  'flows.calls.set': [{ port: number }, FlowCalls];
  'flows.stop': [{ run: number }, Record<string, never>];
  'flows.picture': [{ run: number; node: string }, { jpeg?: string }];
  'ai.vehicles.list': [{ query?: string }, { vehicles: FleetVehicle[] }];
  'ai.vehicles.set': [{ vehicles: Omit<FleetVehicle, 'id' | 'created'>[] }, { added: number; updated: number }];
  'ai.vehicles.delete': [{ id: number }, Record<string, never>];
  'ai.scan.status': [{ jobId: string }, ScanProgress];
  'ai.scan.list': [Record<string, never>, { jobs: ScanProgress[] }];
  'ai.scan.cancel': [{ jobId: string }, Record<string, never>];
  'ai.scan.notify': [{ jobId: string; notify: boolean }, { sent: boolean }];
  'ai.live.start': [{ channels: { deviceId: string; channel: number }[]; kinds?: ('person' | 'vehicle')[]; notify?: boolean }, AILiveStart];
  'ai.live.stop': [{ watchId: string }, Record<string, never>];
  'ai.live.list': [Record<string, never>, { watchIds: string[] }];
  'ai.appearance.picture': [{ id: number }, Snapshot];
  'ai.settings.setMany': [{ items: AIChannelSwitch[] }, AIStatus];
  'ai.detectors.list': [Record<string, never>, { active: string; detectors: AIDetector[] }];
  'ai.detectors.addPack': [AIPackParams, AIDetector];
  'ai.detectors.draft': [{ path?: string; url?: string }, AIDraft];
  'ai.detectors.draftDrop': [{ id: string }, unknown];
  'ai.detectors.draftTry': [AIDraftTryParams, AIDraftTry];
  'ai.detectors.draftAdd': [{ model: AIOwnModel; accept: boolean }, AIDetector];
  'ai.detectors.export': [{ id: string; folder: string }, { path: string }];
  'ai.detectors.addCancel': [Record<string, never>, Record<string, never>];
  'ai.market.list': [{ refresh?: boolean }, AIMarket];
  'ai.market.install': [{ id: string; version: string; accept: boolean }, AIDetector];
  'ai.cloud.list': [Record<string, never>, AICloud];
  'ai.cloud.service.set': [AICloudServiceParams, AICloud];
  'ai.cloud.service.remove': [{ id: string }, AICloud];
  'ai.cloud.checks.set': [{ deviceId: string; channel: number; checks: AICloudCheck[]; accept: boolean }, AICloud];
  'ai.cloud.checks.test': [{ deviceId: string; channel: number; check: AICloudCheck; accept: boolean }, AICloudAnswer];
  'ai.detectors.addHttp': [AIHttpParams, AIDetector];
  'ai.detectors.test': [{ id: string }, AITestResult];
  'ai.detectors.select': [{ id: string }, AIStatus];
  'ai.detectors.remove': [{ id: string }, Record<string, never>];
  'ai.files.remove': [Record<string, never>, AIStatus];
  'security.report': [{ deviceId?: string }, SecurityResult];
  'security.audit': [{ deviceId?: string }, SecurityResult];
  'security.fix': [{ deviceId: string; action: SecurityAction }, { device: DeviceSecurity }];
  'security.ack': [{ deviceId: string; findingId: string; ack: boolean }, { device: DeviceSecurity }];
  'recording.config.get': [Record<string, never>, RecordingConfig];
  'recording.config.set': [RecordingConfigPatch, RecordingConfig];
  'recording.folder.check': [{ dir: string; login?: RecordingLogin }, RecordingFolderCheck];
  'storage.get': [{ refresh?: boolean }, StorageInfo];
  'storage.folder.get': [Record<string, never>, PictureFolder];
  'storage.folder.set': [{ dir: string; login?: RecordingLogin }, PictureFolder];
  'storage.folder.check': [{ dir: string; login?: RecordingLogin }, RecordingFolderCheck];
  'storage.pictures.clear': [{ kinds: PictureKind[]; before: string }, StorageInfo];
  'recording.settings.get': [{ deviceId: string; channel: number }, LocalRecordingSettings];
  'recording.settings.set': [{ deviceId: string; channel: number; enabled: boolean } & LocalRecordingPatch, LocalRecordingSettings];
  'recording.list': [{ deviceId: string; channel: number; from: string; to: string }, { files: LocalRecording[] }];
  'recording.open': [{ id: number }, { url: string; mime: string }];
  'notify.config.get': [Record<string, never>, NotifyConfig];
  'notify.config.set': [{ webhook?: WebhookConfigSet }, NotifyConfig];
  'notify.identity.set': [NotifyIdentitySet, NotifyIdentity];
  'notify.identity.remove': [{ id: string; accept?: boolean }, Record<string, never>];
  'notify.test': [{ id: string }, { sent: number }];
  'notify.verify': [{ provider: IdentityProvider; token: string }, BotInfo];
  'notify.link.start': [{ id: string; removeWebhook?: boolean }, NotifyLinkState];
  'notify.link.status': [{ id: string }, NotifyLinkState];
  'notify.link.cancel': [{ id: string }, Record<string, never>];
  'notify.signin.start': [{ id?: string; enabled: boolean; accept: boolean }, NotifySignIn];
  'notify.signin.status': [Record<string, never>, NotifySignIn];
  'notify.signin.cancel': [Record<string, never>, Record<string, never>];
  'notify.threads': [{ id: string }, { items: NotifyChat[] }];
  'alerts.rules.list': [Record<string, never>, { rules: StoredAlertRule[] }];
  'alerts.rules.set': [{ deviceId: string; channel: number; scope: AlertScope; part: AlertPart | null }, { rules: StoredAlertRule[] }];
  'alerts.recent': [{ limit?: number }, { items: AlertCheck[] }];
  'outages.get': [Record<string, never>, Outages];
  'outages.history': [{ before?: number; limit?: number }, { items: Outage[]; more: boolean }];
  'outages.config.set': [OutageConfig, Outages];
  'hub.status': [Record<string, never>, HubStatus];
  'hub.config.set': [HubConfigSet, HubStatus];
  'hub.turn.set': [{ keyId: string; token: string }, HubStatus];
  'hub.pair.start': [{ role: HubRole; channels?: HubChan[] }, PairingState];
  'hub.pair.confirm': [{ accept: boolean }, Record<string, never>];
  'hub.pair.cancel': [Record<string, never>, Record<string, never>];
  'hub.clients.list': [Record<string, never>, { clients: HubClient[] }];
  'hub.clients.update': [{ id: string; role: HubRole; channels: HubChan[] }, Record<string, never>];
  'hub.clients.revoke': [{ id: string }, Record<string, never>];
  'hub.sessions.list': [Record<string, never>, { sessions: HubSession[] }];
  'hub.sessions.close': [{ id: string }, Record<string, never>];
  'hub.connect.preview': [{ link: string }, ConnectPreview];
  'hub.connect.pair': [{ link: string; allowMaintenance?: boolean }, HubStatus];
  'hub.handover.start': [{ maintenanceDays: number; installer?: string }, PairingState];
  'hub.remote.access.list': [Record<string, never>, { clients: AccessEntry[] }];
  'hub.remote.access.revoke': [{ id: string }, Record<string, never>];
  'hub.remote.devices.scan': [{ timeoutMs?: number }, { found: Found[] }];
  'hub.remote.devices.add': [AddDeviceParams, { device: Device }];
  'devices.update': [DeviceUpdate, { device: Device }];
  'devices.time.get': [{ deviceId: string }, DeviceTime];
  'devices.time.sync': [{ deviceId: string }, DeviceTime];
  'devices.config.get': [{ deviceId: string; channel?: number; sections?: ConfigSection[] }, DeviceConfig];
  'devices.config.check': [ConfigSetParams, ConfigCheck];
  'devices.config.set': [ConfigSetParams, ConfigSetResult];
  'devices.password.change': [{ deviceId: string; password: string }, { device: Device }];
  'devices.reboot': [{ deviceId: string }, FollowState];
  'discovery.network.set': [DiscoveryNetworkParams, DiscoveryNetworkResult];
  'installer.status': [Record<string, never>, InstallerStatus];
  'installer.set': [{ enabled: boolean; name?: string }, InstallerStatus];
  'installer.credentials.set': [{ username: string; password: string }, InstallerStatus];
  'installer.bulkAdd': [BulkAddParams, BulkJob];
  'installer.bulk.status': [Record<string, never>, BulkJob];
  'installer.checklist': [Record<string, never>, Checklist];
  'audit.list': [AuditQuery, { entries: AuditEntry[]; next?: number }];
  'audit.verify': [Record<string, never>, AuditVerify];
  'audit.export': [AuditQuery, { path: string; count: number }];
  'hub.connect.forget': [Record<string, never>, HubStatus];
  'hub.cloud': [{ refresh?: boolean }, HubCloud];
  'hub.cloud.licence': [{ licence: string }, HubCloud];
  'hub.cloud.login': [Record<string, never>, HubCloud];
  'hub.cloud.login.cancel': [Record<string, never>, HubCloud];
  'hub.cloud.signout': [{ delete?: boolean }, HubCloud];
  'notifications.list': [{ limit?: number }, NoticeList];
  'notifications.add': [{ kind: string; level: NoticeLevel; params?: Record<string, string>; link?: string; key?: string }, { item: NoticeItem }];
  'notifications.markRead': [{ ids?: number[] }, { unread: number }];
  'notifications.clear': [Record<string, never>, { unread: number }];
  'system.info': [Record<string, never>, SystemInfo];
}
export type Method = keyof Methods;

// ---- Counts for the overview (ai.stats) ----

/** Which way an object went: across a counting line, or past the camera. */
export type ObjectDir = 'in' | 'out' | 'pass';
export interface AIStatsParams {
  /** 1–64 channels. */
  channels: { deviceId: string; channel: number }[];
  from: string;
  /** At most 400 days after from. */
  to: string;
  /** Default 'hour'. */
  bucket?: 'hour' | 'day';
  /** Puts day buckets on the viewer's midnight: -new Date().getTimezoneOffset(). */
  utcOffsetMin?: number;
  /** person, car, motorbike, bus, truck, bicycle or a custom class; empty = all. */
  classes?: string[];
}
export interface AICounts {
  in: number;
  out: number;
  pass: number;
}
/** One bucket of one class; empty buckets are left out. */
export interface AIStatsPoint extends AICounts {
  /** The bucket's start (ISO time). */
  t: string;
  class: string;
}
export interface AIStatsResult {
  /** By time, then class. */
  series: AIStatsPoint[];
  /** By class. */
  totals: Record<string, AICounts>;
  /** Corrected by hand in the period; series and totals do not include it. */
  adjust?: Partial<Record<CountGroup, AICounts>>;
}
export interface DeviceExportQR {
  /** SVG path data, one unit per module. */
  qr: string;
  qrSize: number;
  serial: string;
  name: string;
}
export type CountGroup = 'vehicle' | 'person';
export interface AICountsAdjustParams {
  deviceId: string;
  channel: number;
  /** The viewer's midnight: the numbers are today's. */
  from: string;
  /** The numbers to show; a group left out keeps its own. */
  vehicle?: { in: number; out: number };
  person?: { in: number; out: number };
  /** Takes back the corrections made since from. */
  clear?: boolean;
}

// ---- Objects with colours (ai.objects.list) ----

/** Colour names (no model; 'unknown' when the camera was in infrared). */
export type ColorName = 'white' | 'black' | 'grey' | 'red' | 'orange' | 'yellow' | 'green' | 'blue' | 'brown' | 'purple';
export const COLOR_NAMES: readonly ColorName[] = ['white', 'black', 'grey', 'red', 'orange', 'yellow', 'green', 'blue', 'brown', 'purple'];
export type AIConfidence = 'high' | 'medium' | 'low';
export interface AIObjectsListParams {
  /** 1–64 channels. */
  channels: { deviceId: string; channel: number }[];
  from: string;
  /** At most 31 days after from. */
  to: string;
  kinds?: ('person' | 'vehicle' | 'object')[];
  /** car, motorbike, bus, truck, bicycle, person or a custom class. */
  classes?: string[];
  /** A vehicle's body or a person's upper clothes, any of these. */
  colors?: (ColorName | 'unknown')[];
  /** A person's lower clothes, any of these. */
  colors2?: (ColorName | 'unknown')[];
  /** No near colours: by default white also finds silver (grey) vehicles and the other way round, marked `near`. */
  exactColor?: boolean;
  dirs?: ObjectDir[];
  /** The least confidence kept; empty = all. */
  confidence?: AIConfidence;
  /** `next` of the previous page. */
  cursor?: string;
  /** 1–100, default 50. */
  limit?: number;
}
/** One person or vehicle that went past a camera. */
export interface AIObject {
  id: number;
  deviceId: string;
  channel: number;
  kind: 'person' | 'vehicle' | 'object';
  class: string;
  first: string;
  last: string;
  dir: ObjectDir;
  score: number;
  color?: ColorName | 'unknown';
  /** A person's lower clothes. */
  color2?: ColorName | 'unknown';
  confidence?: AIConfidence;
  /** A small JPEG of the object, base64. */
  thumb?: string;
  /** Found for a near colour of the search (silver for white, or the other way round). */
  near?: boolean;
}
export interface AIObjectsPage {
  /** Newest first. */
  objects: AIObject[];
  /** Absent on the last page. */
  next?: string;
}

/** ai.seen.recent: what these cameras saw last; `before` is the last id of the list so far. */
export interface SeenRecentParams {
  channels: { deviceId: string; channel: number }[];
  before?: number;
  /** 1–50, default 50. */
  limit?: number;
  /** Narrows it down over everything stored: when it came into view, … */
  from?: string;
  to?: string;
  kinds?: ('person' | 'vehicle' | 'object')[];
  classes?: string[];
  /** Only those that broke a rule. */
  violations?: boolean;
  /** Only this object. */
  object?: number;
  /** At most 40 characters: part of a plate, or of a known vehicle's or person's name. */
  text?: string;
}
/** The whole view of the camera when an object was seen best, and where it is in it (0..1). */
export interface SeenScene extends Snapshot {
  box: [number, number, number, number];
}
/** Somebody or something that went past, with all that is known about it. */
export interface SeenObject extends AIObject {
  /** Counting lines crossed (zone ids). */
  crossings?: { line: string; dir: 'in' | 'out'; at: string }[];
  /** The camera reads plates; empty text when unreadable. */
  plate?: PlateHit;
  /** The plate is on the list of known vehicles. */
  vehicle?: { id: number; name?: string; group?: string; note?: string };
  /** Recognised for sure. */
  person?: { id: string; name: string };
  violations?: AIViolation[];
}

// ---- Searching recordings with AI (ai.search, ai.scan.*) ----

export type AppearanceKind = 'person' | 'vehicle' | 'other';
export interface TimeRange {
  start: string;
  end: string;
}
/** Someone or something found in a recording. */
export interface Appearance {
  id: number;
  deviceId: string;
  channel: number;
  kind: AppearanceKind;
  class?: string;
  start: string;
  end: string;
  maxCount: number;
  score: number;
  picture: boolean;
  source: 'scan';
}
export interface ChannelCoverage {
  deviceId: string;
  channel: number;
  /** Analysed already. */
  analyzed: TimeRange[];
  /** Recorded, not analysed yet (the job scans it). */
  missing: TimeRange[];
  /** No recording to analyse. */
  unrecorded: TimeRange[];
}
/** A live search on the Live wall (ai.live.start): results are AI events (events.new) from `since`. */
export interface AILiveStart {
  watchId: string;
  since: string;
}
export interface AISearchParams {
  channels: { deviceId: string; channel: number }[];
  from: string;
  to: string;
  kinds?: AppearanceKind[];
}
export interface AISearchResult {
  results: Appearance[];
  coverage: ChannelCoverage[];
  /** Set when the missing parts are being scanned. */
  jobId?: string;
}
export type ScanState = 'running' | 'done' | 'cancelled' | 'failed';
export interface ScanProgress {
  jobId: string;
  state: ScanState;
  chunksDone: number;
  chunksTotal: number;
  failed: number;
  found: number;
  etaSec: number;
  query: AISearchParams;
  created: string;
  error?: string;
}
export type ParamsOf<M extends Method> = Methods[M][0];
export type ResultOf<M extends Method> = Methods[M][1];

export interface Notifications {
  'devices.changed': undefined;
  'stream.state': StreamStateNotice;
  'events.new': EventNotice;
  'ai.download': AIDownload;
  'ai.detectors.addProgress': AIAddProgress;
  'ai.status': AIStatus;
  'ai.tracks': AITracks;
  'clip.boxes': ClipBoxesState;
  'ai.result': { jobId: string; appearance: Appearance };
  'ai.scan.progress': ScanProgress;
  'ai.lab.progress': AILabStatus;
  'ai.gates.changed': Record<string, never>;
  'ai.plates.changed': Record<string, never>;
  'ai.seen.new': { deviceId: string; channel: number };
  'ai.people.changed': Record<string, never>;
  'flows.changed': { id: string };
  'flows.progress': FlowProgress;
  'backup.status': BackupInfo;
  'backup.signInFailed': { kind: BackupDriveKind; error: string };
  'offsite.status': OffsiteStatus;
  'tools.speed': ToolsSpeedState;
  'security.changed': SecurityResult;
  'security.alert': SecurityAlert;
  'hub.changed': HubStatus;
  'hub.clients.changed': { clients: HubClient[] };
  'hub.sessions.changed': { sessions: HubSession[] };
  'hub.cloud.changed': HubCloud;
  'installer.changed': InstallerStatus;
  'installer.bulk': BulkJob;
  'audit.new': AuditEntry;
  'devices.follow': FollowState;
  notification: { item: NoticeItem; unread: number };
  'notifications.changed': { unread: number };
  'outages.changed': undefined;
}
export type Notification =
  | { method: 'devices.changed'; params?: undefined }
  | { method: 'stream.state'; params: StreamStateNotice }
  | { method: 'events.new'; params: EventNotice }
  | { method: 'ai.download'; params: AIDownload }
  | { method: 'ai.detectors.addProgress'; params: AIAddProgress }
  | { method: 'ai.status'; params: AIStatus }
  | { method: 'ai.tracks'; params: AITracks }
  | { method: 'clip.boxes'; params: ClipBoxesState }
  | { method: 'backup.status'; params: BackupInfo }
  | { method: 'backup.signInFailed'; params: { kind: BackupDriveKind; error: string } }
  | { method: 'offsite.status'; params: OffsiteStatus }
  | { method: 'tools.speed'; params: ToolsSpeedState }
  | { method: 'security.changed'; params: SecurityResult }
  | { method: 'security.alert'; params: SecurityAlert }
  | { method: 'hub.changed'; params: HubStatus }
  | { method: 'hub.clients.changed'; params: { clients: HubClient[] } }
  | { method: 'hub.sessions.changed'; params: { sessions: HubSession[] } }
  | { method: 'hub.cloud.changed'; params: HubCloud }
  | { method: 'installer.changed'; params: InstallerStatus }
  | { method: 'installer.bulk'; params: BulkJob }
  | { method: 'audit.new'; params: AuditEntry }
  | { method: 'devices.follow'; params: FollowState }
  | { method: 'notification'; params: { item: NoticeItem; unread: number } }
  | { method: 'notifications.changed'; params: { unread: number } }
  | { method: 'outages.changed'; params?: undefined }
  | { method: 'ai.result'; params: { jobId: string; appearance: Appearance } }
  | { method: 'ai.scan.progress'; params: ScanProgress }
  | { method: 'ai.lab.progress'; params: AILabStatus }
  | { method: 'ai.gates.changed'; params: Record<string, never> }
  | { method: 'ai.plates.changed'; params: Record<string, never> }
  | { method: 'ai.seen.new'; params: { deviceId: string; channel: number } }
  | { method: 'ai.people.changed'; params: Record<string, never> }
  | { method: 'flows.changed'; params: { id: string } }
  | { method: 'flows.progress'; params: FlowProgress }
  | { method: 'handover.receive.changed'; params: Record<string, never> };

/** Error codes. `message` is always an English sentence usable as a t() key. */
export const ErrorCode = {
  Unauthorized: 1001,
  Forbidden: 1002,
  NotFound: 1003,
  DeviceAuth: 1101,
  DeviceLocked: 1102,
  Unreachable: 1103,
  Unsupported: 1104,
  /** The device encrypts its video; the password for it is missing or wrong. */
  VideoKey: 1105,
  Invalid: 1200,
  /** Not from the core: the UI could not reach it (shell or transport error). */
  CoreUnavailable: -1,
} as const;

/** Settings keys used in v0.1. */
export const SettingKey = {
  language: 'ui.language',
  theme: 'ui.theme',
  wallLayout: 'ui.wall.layout',
  tourSeconds: 'ui.wall.tourSeconds',
  auditRetentionDays: 'audit.retentionDays',
} as const;

// ---- Remote access (docs/reference/hub-protocol.md, core/internal/rpc/hub.go) ----

export type RelayMode = 'cloud' | 'self' | 'lan';

/** The relay run by VNVR (core: hub.DefaultCloudRelay). */
export const CLOUD_RELAY_URL = 'wss://relay.vnvr.app';
export type HubRole = 'owner' | 'operator' | 'viewer';
export type RelayState = 'off' | 'connecting' | 'online' | 'error';
export type RemotePath = 'lan' | 'p2p' | 'relay' | '';

export interface HubChan {
  deviceId: string;
  channel: number;
}

export interface HubStatus {
  role: Role;
  /** How this Hub appears on paired devices. */
  name: string;
  hubId?: string;
  relay: { mode: RelayMode; url: string };
  relayState: RelayState;
  relayError?: string;
  /** Set while a pairing is open on this Hub. */
  pairing?: PairingState;
  /** The Hub this machine connects to (role "client"). */
  remote?: RemoteHub;
  /** Other VNVR on the local network can find this Hub (on unless turned off). */
  discoverable: boolean;
  /** The owner's own Cloudflare TURN key; its token never comes back from the core. */
  ownTurn?: OwnTurn;
}

/** Plan as the relay reports it ('' = unknown: relay offline or older). */
export type CloudPlan = 'free' | 'cloud' | 'unlimited' | '';
export type LicenceStatus = 'pending' | 'ok' | 'invalid' | 'expired' | 'wrong_hub' | 'revoked' | 'unsupported';

/** VNVR Cloud for this Hub: hub.cloud (docs/reference/relay-licence.md). */
export interface HubCloud {
  relayMode: RelayMode;
  relayState: RelayState;
  plan: CloudPlan;
  usage?: CloudUsage;
  /** The licence key saved on this Hub (never returned whole). */
  licence?: CloudLicence;
  /** Last time the relay reported this Hub over a plan limit (on the Starter plan
   *  no more video is relayed; on a paid plan it goes at standard quality),
   *  and which limit. */
  lastLimit?: 'turn_quota' | 'turn_sessions';
  lastLimitAt?: string;
  upgradeUrl: string;
  /** On a Hub that uses VNVR Cloud: the account the relay needs. */
  account?: CloudAccount;
}

/** Who is signed in to VNVR Cloud ('' nobody), and a sign-in under way. */
export interface CloudAccount {
  email: string;
  login?: { url: string; code: string; expires: string };
}

/** TURN usage this month (UTC) on the relay. Caps of 0 mean unlimited. */
export interface CloudUsage {
  /** False when the relay does not count TURN bytes. */
  metered: boolean;
  turnBytesUsed: number;
  turnBytesCap: number;
  turnSessions: number;
  turnSessionsCap: number;
  periodStart: string;
  resetAt: string;
}

export interface CloudLicence {
  id: string;
  plan: string;
  turnBytes: number;
  turnSessions: number;
  expires: string;
  status: LicenceStatus;
}

export interface OwnTurn {
  keyId: string;
  /** How the last request to Cloudflare went; absent before the first. */
  state?: 'ok' | 'refused' | 'unreachable';
}

export interface HubConfigSet {
  role?: Role;
  relayMode?: RelayMode;
  relayUrl?: string;
  name?: string;
  discoverable?: boolean;
}

export interface PairingState {
  link: string;
  /** SVG path data of the link's QR code (1 unit per module, qrSize modules wide). */
  qr: string;
  qrSize: number;
  expiresAt: string;
  role: HubRole;
  channels?: HubChan[];
  /** A device waiting for the owner to compare codes and accept. */
  request?: { name: string; platform: string; sas: string };
  /** The device that just paired. */
  done?: HubClient;
  /** Set for an installer handover (hub.handover.start). */
  handover?: HandoverState;
}

export interface HandoverState {
  maintenanceDays: number;
  installer?: string;
  /** The customer's answer, once their device asks. */
  maintenanceAllowed?: boolean;
  done?: boolean;
  removed?: number;
  /** When the installer's access ends; missing: removed. */
  maintenanceUntil?: string;
}

export interface ConnectPreview {
  hubId: string;
  hubName: string;
  sas: string;
  /** Set for an installer's handover link. */
  handover?: { installer?: string; maintenanceDays: number };
}

/** A device paired with the Hub, as its owner sees it remotely (access.list). */
export interface AccessEntry {
  id: string;
  name: string;
  platform: string;
  role: HubRole;
  access?: '' | 'installer' | 'maintenance';
  /** Unix seconds; missing: no expiry. */
  expiresAt?: number;
  pairedAt: number;
  lastSeen?: number;
  online: boolean;
  self?: boolean;
}

export interface HubClient {
  id: string;
  name: string;
  platform: string;
  role: HubRole;
  /** Empty or missing: every channel. */
  channels?: HubChan[];
  pairedAt: string;
  lastSeen?: string;
  online: boolean;
  /** "installer": paired in installer mode; "maintenance": the installer's access after handover. */
  access?: '' | 'installer' | 'maintenance';
  /** When the access ends (maintenance). */
  expiresAt?: string;
}

export interface HubSession {
  id: string;
  clientId: string;
  name: string;
  path: RemotePath;
  rttMs?: number;
  since: string;
  tracks: { deviceId: string; channel: number; kind: 'live' | 'playback' }[];
}

export interface RemoteHub {
  hubId: string;
  name: string;
  /** "off": paired, but this computer is not in the client role now. */
  state: 'connecting' | 'online' | 'offline' | 'revoked' | 'off';
  path?: RemotePath;
  error?: string;
  role: HubRole;
  perms?: string[];
  /** Whether this computer can add, edit and remove the Hub's devices, or why
   *  not: no owner, an owner of only some cameras, or a Hub with an older
   *  VNVR. Missing while the Hub is not connected. */
  manage?: 'ok' | 'role' | 'cameras' | 'version';
  /** Set when this computer became the owner in an installer handover. */
  handover?: { at: string; installer?: string; maintenanceUntil?: string };
}

// ---- Installer mode and audit log (docs/reference/local-rpc.md) ----

/** Edits a device; missing fields are kept. A new address or login is checked against the device first. */
export interface DeviceUpdate {
  deviceId: string;
  name?: string;
  username?: string;
  password?: string;
  /** A device reached directly (not RTSP, not a cloud link). */
  host?: string;
  port?: number;
  /** An RTSP camera's stream address. */
  rtspUrl?: string;
  /** A device reached through a vendor cloud. */
  serial?: string;
  /** Moves a camera into a group; '' takes it out. */
  groupId?: string;
  /** Password of the device's stream encryption, tried on the video first. */
  videoKey?: string;
}

export interface DeviceTime {
  supported: boolean;
  deviceTime?: string;
  computerTime: string;
  /** Device minus computer, wall clock to wall clock. */
  driftSeconds: number;
  zoneDiffers?: boolean;
  ok: boolean;
}

export interface InstallerStatus {
  enabled: boolean;
  name?: string;
  sharedUsername?: string;
  hasSharedPassword: boolean;
  handedOver?: { at: string; owner: string };
  bulk?: BulkJob;
}

export interface BulkItem {
  host: string;
  port?: number;
  vendor?: Vendor;
  name?: string;
}

export interface BulkAddParams {
  devices: BulkItem[];
  namePattern?: string;
  startNumber?: number;
  username?: string;
  password?: string;
}

export type BulkState = 'pending' | 'adding' | 'added' | 'exists' | 'failed' | 'canceled';

export interface BulkResult {
  host: string;
  port?: number;
  name?: string;
  state: BulkState;
  deviceId?: string;
  code?: number;
  error?: string;
}

export interface BulkJob {
  id: string;
  running: boolean;
  total: number;
  done: number;
  added: number;
  failed: number;
  results: BulkResult[];
}

export interface ChecklistDevice {
  deviceId: string;
  name: string;
  host?: string;
  reachable: boolean;
  code?: number;
  error?: string;
  channelsTotal: number;
  channelsOnline: number;
  offline?: string[];
  recordingEnabled: number;
  recordingOnComputer: number;
  /** Channels with footage on the recorder in the last hour, out of deviceChecked. */
  deviceFootage: number;
  deviceChecked: number;
  time?: DeviceTime;
}

export interface Checklist {
  at: string;
  devices: ChecklistDevice[];
  recordingOnComputer: boolean;
  hub: { role: string; relayState?: string; owners: number; installer: number; ready: boolean };
  /** Set when this VNVR service has the security check. */
  security?: { method: string };
}

export interface AuditActor {
  kind: 'local' | 'remote' | 'system' | 'agent';
  id?: string;
  name?: string;
}

export interface AuditEntry {
  id: number;
  time: string;
  kind: string;
  actor: AuditActor;
  target?: string;
  detail?: Record<string, unknown>;
  hash: string;
}

export interface AuditQuery {
  from?: string;
  to?: string;
  kinds?: string[];
  /** "local", "system" or a paired device id. */
  actor?: string;
  before?: number;
  limit?: number;
}

export interface AuditVerify {
  ok: boolean;
  checked: number;
  firstId?: number;
  lastId?: number;
  badId?: number;
  problem?: 'edited' | 'missing' | 'start' | 'truncated';
}

// ---- Notification center (notifications.*, docs/reference/local-rpc.md) ----

export type NoticeLevel = 'info' | 'ok' | 'warn' | 'error';

/** One notification. The UI writes the text from `kind` and `params`. */
export interface NoticeItem {
  id: number;
  kind: string;
  level: NoticeLevel;
  params: Record<string, string>;
  /** Page to open: "settings/about", "settings/recording", "hub", "ai". */
  link?: string;
  at: string;
  read: boolean;
}

export interface NoticeList {
  items: NoticeItem[];
  unread: number;
}

/** Versions of the parts of the VNVR service. */
export interface SystemInfo {
  coreVersion: string;
  go2rtcVersion?: string;
  /** Clips can get a copy with the AI's boxes on this computer. */
  clipBoxes?: boolean;
}

/** What to draw on the copy of a clip, as on the live picture. */
export interface ClipBoxes {
  people: boolean;
  vehicles: boolean;
  others: boolean;
  zones: { line: boolean; points: [number, number][] }[];
  /** Boxes later (+) or earlier (-). */
  trimMs: number;
  /** PNGs (base64) of the words, by class and by character. */
  labels: Record<string, string>;
  glyphs: Record<string, string>;
  /** Plates just read float up at the bottom left, after the icon of their class. */
  plates?: boolean;
  icons?: Record<string, string>;
  /** The lit AI sign at the top right. */
  badge?: string;
  /** VNVR's logo and address, at the bottom in the middle. */
  brand?: string;
}

export interface ClipBoxesState {
  clipId: string;
  state: 'running' | 'done' | 'empty' | 'failed' | 'cancelled';
  /** 0..1 */
  progress: number;
  path?: string;
  bytes?: number;
}

// ---- Device configuration ----

export type ConfigSection = 'network' | 'ports' | 'name' | 'channelTitle' | 'time' | 'encoding';

export interface NetConfig {
  dhcp: boolean;
  address: string;
  mask: string;
  gateway: string;
  dns1: string;
  dns2: string;
  /** Read-only. */
  mac?: string;
  mtu?: number;
}

/** 0 means "not reported" (and, when writing, "leave as it is"). */
export interface PortConfig {
  http: number;
  https: number;
  rtsp: number;
  sdk: number;
}

export interface TimeConfig {
  ntpEnabled: boolean;
  ntpServer: string;
  ntpPort: number;
  ntpIntervalMin: number;
  /** UTC offset in seconds, east positive. */
  offsetSec: number;
  hasOffset: boolean;
  dst: boolean;
  hasDst: boolean;
}

export interface StreamConfig {
  codec: string;
  width: number;
  height: number;
  fps: number;
  bitrateKbps: number;
  bitrateMode: '' | 'cbr' | 'vbr';
  gop: number;
}

export interface StreamOptions {
  codecs?: string[];
  resolutions?: { w: number; h: number }[];
  maxFps?: number;
  minKbps?: number;
  maxKbps?: number;
  maxGop?: number;
}

export interface EncodeConfig {
  main: StreamConfig;
  sub: StreamConfig;
  mainOptions?: StreamOptions;
  subOptions?: StreamOptions;
}

export interface ConfigCaps {
  network: boolean;
  ports: boolean;
  name: boolean;
  channelTitle: boolean;
  time: boolean;
  encoding: boolean;
  password: boolean;
  reboot: boolean;
}

export interface DeviceConfig {
  deviceId: string;
  channel?: number;
  caps: ConfigCaps;
  network?: NetConfig;
  ports?: PortConfig;
  name?: string;
  channelTitle?: string;
  time?: TimeConfig;
  encoding?: EncodeConfig;
  /** Sections that failed to read: section -> English message. */
  errors?: Partial<Record<ConfigSection, string>>;
}

export interface ConfigSetParams {
  deviceId: string;
  channel?: number;
  section: ConfigSection;
  values: unknown;
  force?: boolean;
}

/** message is an English t() key; params fill its {placeholders}. */
export interface ConfigIssue {
  field: string;
  message: string;
  params?: Record<string, string>;
}

export interface ConfigCheck {
  ok: boolean;
  errors: ConfigIssue[];
  warnings: ConfigIssue[];
}

export interface FollowState {
  deviceId: string;
  reason: 'network' | 'ports' | 'reboot';
  state: 'waiting' | 'back' | 'unchanged' | 'lost';
  host: string;
  port: number;
  fromHost: string;
  fromPort: number;
  since: string;
  until: string;
}

export interface ConfigSetResult {
  check: ConfigCheck;
  applied: boolean;
  follow?: FollowState;
  config?: DeviceConfig;
}

/** discovery.network.set: give a found (not added) device its address. */
export interface DiscoveryNetworkParams {
  host: string;
  port?: number;
  vendor: Vendor;
  mac?: string;
  username: string;
  password: string;
  network: NetConfig;
  force?: boolean;
}

export interface DiscoveryNetworkResult {
  check: ConfigCheck;
  applied: boolean;
  state?: 'back' | 'unchanged' | 'lost';
  host?: string;
}

// ---- AI rules and violations ----

/** One rule of a channel; it points at one of the channel's zones (an area or a line, as its type needs). */
export interface AIRule {
  /** [a-z0-9]{1,16}, unique in the channel. */
  id: string;
  /** A ready type of ai.rules.types. */
  type: string;
  name?: string;
  /** Exactly one zone id. */
  zones: string[];
  /** Empty: the type's defaults. */
  classes?: string[];
  /** The type's own parameters (numbers, or strings for an enum); missing ones take their default. */
  params?: Record<string, number | string>;
  /** '' = always; else 168 cells of 'a' (on) or '-' (off), Monday 00:00 first, local time. */
  schedule?: string;
  enabled: boolean;
}
export interface AIRuleParam {
  name: string;
  kind: 'number' | 'enum';
  /** s, min, ms, m, km/h… */
  unit?: string;
  min?: number;
  max?: number;
  /** 1: whole numbers. */
  step?: number;
  default?: number;
  options?: string[];
  defaultStr?: string;
}
/** One entry of the table of rule types; ready false = announced for later (traffic). */
export interface AIRuleType {
  type: string;
  group: 'behaviour' | 'traffic';
  zone: 'area' | 'line';
  /** Default classes. */
  classes: string[];
  /** What may be picked; absent = any class. */
  choices?: string[];
  params: AIRuleParam[];
  ready: boolean;
}
export type AIViolationStatus = 'new' | 'confirmed' | 'dismissed';
export interface AIViolation {
  id: number;
  deviceId: string;
  channel: number;
  /** Its event (kind 'violation'); the event's picture is the same frame. */
  eventId?: number;
  /** The track's object, once the track ended (parked vehicles never become one). */
  objectId?: number;
  ruleId: string;
  ruleType: string;
  ruleName?: string;
  class?: string;
  /** When the condition began (entered, stopped…). */
  start: string;
  /** When it became a violation. */
  at: string;
  zone?: string;
  /** The rule's measurements ({seconds}, {minutes}, {count}, {dir}); box = [x1, y1, x2, y2] normalised. */
  detail: Record<string, unknown> & { box?: number[] };
  /** Bitmask: 1 whole frame (2 before, 4 after, 8 plate: later). */
  pictures: number;
  status: AIViolationStatus;
  reviewedBy?: string;
  reviewedAt?: string;
  note?: string;
}
export interface AIViolationsListParams {
  channels?: { deviceId: string; channel: number }[];
  from?: string;
  to?: string;
  status?: AIViolationStatus;
  types?: string[];
  /** An id: only older rows (paging). */
  before?: number;
  /** At most 200. */
  limit?: number;
}
export interface AIViolationsListResult {
  /** Newest first. */
  violations: AIViolation[];
  /** Rows of the query still 'new' (any status filter aside); -1 when the Hub cannot say. */
  unreviewed: number;
}

// ---- Licence plates (ai.plates.search) ----

/** exact; prefix ("51F"); fuzzy (look-alikes cost less, the default); pattern ("?" one, "*" any). */
export type PlateMode = 'exact' | 'prefix' | 'fuzzy' | 'pattern' | 'all';
/** A plate's background colour; 'unknown' in infrared. */
export type PlateColor = 'white' | 'yellow' | 'blue' | 'red' | 'green' | 'black';
export const PLATE_COLORS: readonly PlateColor[] = ['white', 'yellow', 'blue', 'red', 'green', 'black'];
/** One kind of plate: the first class whose colours hold the plate's background and whose pattern matches its text. */
export interface PlateClass {
  /** [a-z0-9_-]{1,24}. */
  id: string;
  /** Shown as is; presets give English that the UI translates. */
  name: string;
  colors?: PlateColor[];
  /** "?" one character, "*" any. */
  pattern?: string;
}
export type PlateScheme = 'off' | 'custom' | 'vn';
export interface PlateClasses {
  scheme: PlateScheme;
  /** Custom scheme only. */
  classes?: PlateClass[];
}
export interface PlatePreset {
  scheme: PlateScheme;
  name: string;
  classes: PlateClass[];
}
export interface AIPlateClassesResult extends PlateClasses {
  /** The classes applied (the preset's or the custom ones). */
  effective: PlateClass[];
  presets: PlatePreset[];
  colors: PlateColor[];
}
/** high / medium / low; unreadable: looked for but not read (a search shows its guesses as "needs checking"). */
export type PlateConfidence = 'high' | 'medium' | 'low' | 'unreadable';
export interface AIPlatesSearchParams {
  /** 1–64 channels. */
  channels: { deviceId: string; channel: number }[];
  from: string;
  /** At most 31 days after from. */
  to: string;
  plate: { text: string; mode?: PlateMode; maxDistance?: number };
  /** Class ids ('none': plates in no class); with classes or colors, plate may be { text: '', mode: 'all' }. */
  classes?: string[];
  colors?: (PlateColor | 'unknown')[];
  /** The least kept; empty also returns unreadable plates whose guesses match a fuzzy search. */
  confidence?: 'high' | 'medium' | 'low';
  /** 1–200, default 50. */
  limit?: number;
  /** Also read the recordings not read yet (at most 7 days, 16 cameras). */
  scan?: boolean;
}
/** One difference between the query and the plate: want is the query's character, got the plate's. */
export interface PlateEdit {
  /** 0-based position in the query. */
  pos: number;
  want?: string;
  got?: string;
  kind: 'confusable' | 'other' | 'insert' | 'delete';
}
export interface PlateMatch {
  mode: PlateMode;
  distance: number;
  edits?: PlateEdit[];
  /** Set when another read of the plate matched, not the voted one. */
  alt?: string;
}
export interface PlateHit {
  id: number;
  objectId?: number;
  deviceId: string;
  channel: number;
  class: string;
  first: string;
  last: string;
  /** Normalised ("30E23510"); empty when unreadable. */
  plate: string;
  /** As printed ("30E-235.10"). */
  display: string;
  score: number;
  confidence: PlateConfidence;
  alts?: { text: string; score: number }[];
  match: PlateMatch;
  /** Background colour; absent for plates read before colours were measured. */
  color?: PlateColor | 'unknown';
  /** Its class under the plate classes, if any. */
  classId?: string;
  className?: string;
  /** Base64 JPEGs. */
  plateJpeg?: string;
  vehicleJpeg?: string;
}
/** ai.plates.recent: vehicles read live, newest first; `before` is the last id of the list so far. */
export interface AIPlatesRecentParams {
  before?: number;
  readOnly?: boolean;
  limit?: number;
}
/** ai.plates.log: every vehicle kept (30 days) of all cameras; each field narrows it. */
export interface PlateLogFilter {
  /** Any part of the plate, or a pattern with ? and *. */
  text?: string;
  /** Also plates that are nearly the text (look-alike or one wrong character). */
  near?: boolean;
  status?: 'read' | 'unread';
  deviceId?: string;
  channel?: number;
  class?: string;
  from?: string;
  to?: string;
  /** "HH:MM", the same part of every day; over midnight when fromTime is later. */
  fromTime?: string;
  toTime?: string;
  /** In the vehicle list, or not. */
  list?: 'yes' | 'no';
  /** A group of the vehicle list. */
  group?: string;
}
export interface PlateLogParams extends PlateLogFilter {
  offset?: number;
  /** 1–200, default 50. */
  limit?: number;
}
export interface PlateLogHit extends PlateHit {
  /** Its plate is in the vehicle list, under this name and group. */
  listed?: boolean;
  vehicleName?: string;
  group?: string;
}
/** Everything kept, whatever the filters. */
export interface PlateLogCounts {
  total: number;
  today: number;
  read: number;
  unread: number;
  listed: number;
}
export interface PlateLogPage {
  /** Newest first. */
  plates: PlateLogHit[];
  /** How many match the filters. */
  total: number;
  counts: PlateLogCounts;
}
export interface AIPlatesRecentResult {
  plates: PlateHit[];
  more?: boolean;
}
/** How well a camera read plates in the searched time. */
export interface PlateCamera {
  deviceId: string;
  channel: number;
  vehicles: number;
  read: number;
  high: number;
  readability: 'good' | 'partial' | 'none' | 'unknown';
}
export interface AIPlatesSearchResult {
  /** Closest first, then surest, then newest. */
  results: PlateHit[];
  cameras: PlateCamera[];
  truncated?: boolean;
  /** Vehicles whose plate could not be read, newest first (at most 100 of unreadTotal). */
  unread?: PlateHit[];
  unreadTotal?: number;
  /** The ai.scan job reading the rest of the recordings. */
  jobId?: string;
  coverage?: ChannelCoverage[];
  /** Why the recordings are not being read. */
  scanError?: string;
}

// ---- AI video lab (ai.lab.*) ----
// A video file or a stream URL goes through VNVR AI as a camera would; the
// results stay in a temporary folder for this session only. Local only.

export type AILabState = 'capturing' | 'preparing' | 'ready' | 'analysing' | 'done' | 'failed' | 'cancelled';
export interface AILabInfo {
  /** Seconds. */
  duration: number;
  codec?: string;
  width?: number;
  height?: number;
}
export interface AILabStatus {
  id: string;
  state: AILabState;
  /** 0–1 of the current state. */
  progress: number;
  /** File name, or the URL without password and query. */
  source: string;
  isUrl?: boolean;
  /** The video is here (from "ready" on). */
  ready: boolean;
  info?: AILabInfo;
  /** Analyses started on this video. */
  runs: number;
  frames: number;
  objects: number;
  detectMs?: number;
  error?: string;
  created: string;
}
export interface AILabOpenParams {
  /** Absolute path of a video file on this computer. */
  path?: string;
  /** rtsp://, rtsps://, http(s):// (a file or an HLS playlist). */
  url?: string;
  /** Files: seconds skipped at the start. */
  startSec?: number;
  /** Files: length kept (to the end, at most 600). Streams: recording length (60). */
  seconds?: number;
}
/** A camera's AI settings plus the analysis rate. */
export interface AILabSettings {
  kinds: string[];
  sensitivity: AISensitivity;
  zones: Zone[];
  /** 1–15; 0 lets the core pick (10 with a counting line, else 5). */
  fps: number;
}
export interface AILabCount {
  in: number;
  out: number;
  pass: number;
}
export interface AILabCrossing {
  /** The line's zone id. */
  line: string;
  dir: 'in' | 'out';
  /** Seconds from the start of the video. */
  at: number;
}
/** One finished track; times in seconds from the start of the video. */
export interface AILabObject {
  id: number;
  kind: string;
  class: string;
  start: number;
  end: number;
  score: number;
  dir: ObjectDir;
  crossings: AILabCrossing[];
  /** Crops kept: first sighting, best, last. */
  pictures: number;
}
/** A box in a frame, 0–1 of the picture (short keys: thousands of frames). */
export interface AILabTrack {
  i: number;
  c: string;
  s: number;
  b: [number, number, number, number];
  /** Lost: predicted, not seen in this frame. */
  l?: boolean;
}
export interface AILabFrame {
  t: number;
  k: AILabTrack[];
  /** The camera moved (lines paused). */
  m?: boolean;
}
export interface AILabTiming {
  frames: number;
  detectMs: number;
  perFrameMs: number;
  wallMs: number;
  startMs: number;
  prepareMs: number;
  provider?: string;
  model?: string;
}
export interface AILabLineTotal {
  id: string;
  name?: string;
  totals: Record<string, AILabCount>;
}
export interface AILabResult {
  id: string;
  source: string;
  isUrl?: boolean;
  info: AILabInfo;
  startSec: number;
  settings: AILabSettings;
  totals: Record<string, AILabCount>;
  lines: AILabLineTotal[];
  objects: AILabObject[];
  timing: AILabTiming;
  created: string;
  /** Plays the analysed video (exactly what the AI saw). */
  videoUrl: string;
}
export interface AILabPreview extends Snapshot {
  videoUrl: string;
}

// Merged into Methods above.
export interface Methods {
  'ai.lab.open': [AILabOpenParams, AILabStatus];
  'ai.lab.preview': [{ id: string }, AILabPreview];
  'ai.lab.start': [{ id: string } & Partial<AILabSettings>, AILabStatus];
  'ai.lab.stop': [{ id: string }, Record<string, never>];
  'ai.lab.status': [{ id: string }, AILabStatus];
  'ai.lab.list': [Record<string, never>, { jobs: AILabStatus[] }];
  'ai.lab.cancel': [{ id: string }, Record<string, never>];
  'ai.lab.close': [{ id: string }, Record<string, never>];
  'ai.lab.result': [{ id: string }, AILabResult];
  'ai.lab.frames': [{ id: string; from?: number; to?: number }, { frames: AILabFrame[] }];
  'ai.lab.picture': [{ id: string; object: number; n: number }, Snapshot];
  'ai.lab.save': [{ name: string; text?: string; data?: string; folder?: 'gates' | 'scenarios' | 'devices' }, { path: string }];
}

// ---- Vehicle log of gates and car parks ----

/** A stored code, never a label. A newer VNVR may add kinds: keep any string. */
export type GateKind = 'depot' | 'parking' | (string & {});
export type LaneRole = 'in' | 'out' | 'both';
export interface GateLane {
  deviceId: string;
  channel: number;
  /** in: every vehicle this camera reads comes in; out: goes out; both: its counting line says. */
  role: LaneRole;
}
export interface Gate {
  /** [a-z0-9_-]{1,32}. */
  id: string;
  name: string;
  kind: GateKind;
  /** Places; 0 or absent: not set. */
  capacity?: number;
  /** 1–8. */
  lanes: GateLane[];
  /** A vehicle not on the list raises an unknown_vehicle violation. */
  alertUnknown?: boolean;
  /** Visits inside longer than this are marked; 0: never. */
  overstayHours?: number;
  /** Sends each pass to another program by webhook (optional). */
  webhook?: GateWebhook;
  enabled: boolean;
  created?: string;
  updated?: string;
}
export type GateWebhookEvent = 'in' | 'out' | 'closed';
export interface GateWebhook {
  enabled: boolean;
  /** http(s), no credentials in it, ≤ 500 characters. */
  url: string;
  /** Write-only: set to change it (16–128 characters); never returned. */
  secret?: string;
  hasSecret?: boolean;
  /** Empty: all three. */
  events?: GateWebhookEvent[];
  /** Adds the plate picture (JPEG, base64). */
  pictures?: boolean;
}
export interface GateWebhookStatus {
  lastAt?: string;
  lastOk: boolean;
  lastCode?: number;
  /** English. */
  lastError?: string;
  sent: number;
  failed: number;
  pending: number;
}
export interface GateWebhookResult {
  code?: number;
  ms: number;
  /** English. */
  error?: string;
}
export interface GateStatus {
  inside: number;
  inToday: number;
  outToday: number;
  unknownInside: number;
  unread: number;
  overstay: number;
  exitOnlyToday: number;
  lastPass?: string;
}
export type GateProblemCode = 'ai_off' | 'plates_off' | 'no_line';
export interface GateInfo extends Gate {
  status: GateStatus;
  problems: { code: GateProblemCode; deviceId: string; channel: number }[];
  webhookStatus?: GateWebhookStatus;
}
export type VisitState = 'inside' | 'out' | 'exit_only' | 'missed_exit' | 'closed';
export interface Visit {
  id: number;
  gateId: string;
  /** Normalised; empty when unreadable. */
  plate: string;
  vehicleId?: number;
  vehicleName?: string;
  group?: string;
  class?: string;
  confidence?: string;
  inAt?: string;
  inDevice?: string;
  inChannel?: number;
  outAt?: string;
  outDevice?: string;
  outChannel?: number;
  /** Plate distance of the exit to the entry; 0 same. */
  match?: number;
  state: VisitState;
  note?: string;
  closedBy?: string;
  inPlateJpeg?: string;
  inVehicleJpeg?: string;
  outPlateJpeg?: string;
  outVehicleJpeg?: string;
}
export interface VisitQuery {
  gateId: string;
  from?: string;
  to?: string;
  plate?: string;
  states?: VisitState[];
  unknown?: boolean;
  /** Every visit inside now, whatever from and to. */
  inside?: boolean;
  limit?: number;
}
/** Events whose clips are sent to the user's storage. */
export type OffsiteGroup = 'alerts' | 'incidents' | 'events' | 'motion';
/** Clips and recordings sent to the user's own storage (core/internal/offsite). */
export interface OffsiteConfig {
  enabled: boolean;
  drive: BackupDriveKind | '';
  groups: OffsiteGroup[];
  everyday: boolean;
  /** Empty: every camera. */
  cameras: HubChan[];
  /** 168 cells of 'c' or '-'; empty: always. */
  schedule: string;
  /** 0: no limit, as the two below. */
  keepDays: number;
  maxGB: number;
  limitMbps: number;
  encrypt: boolean;
}
export interface OffsiteSpace {
  used: number;
  /** 0: no limit. */
  total: number;
}
export interface OffsiteProgress {
  id: number;
  camera: string;
  kind: 'clip' | 'recording';
  start: string;
  done: number;
  size: number;
}
export interface OffsiteStatus {
  state: 'off' | 'idle' | 'sending' | 'retry' | 'reconnect' | 'full' | 'password';
  error?: string;
  retryAt?: string;
  account?: string;
  waiting: number;
  failed: number;
  failedError?: string;
  /** Nothing was recorded on this computer at the time of the event. */
  missing: number;
  sent: number;
  sentBytes: number;
  lastAt?: string;
  sending: OffsiteProgress[];
  /** Somebody is viewing from outside: uploads give way. */
  slowed?: boolean;
  space?: OffsiteSpace;
}
export interface OffsiteCamera extends HubChan {
  name: string;
  /** Recorded on this computer; clips are cut from these recordings. */
  recorded: boolean;
}
export interface OffsiteInfo {
  config: OffsiteConfig;
  hasPassword: boolean;
  status: OffsiteStatus;
  cameras: OffsiteCamera[];
}
export interface OffsiteEstimate {
  clipsPerDay: number;
  everydayPerDay: number;
  /** 0: nothing is ever removed. */
  total: number;
  mbps: number;
  guessed: boolean;
  cameras: number;
  /** Files this setup deletes from the storage at once. */
  removes: number;
  removeBytes: number;
  space?: OffsiteSpace;
}
export interface OffsiteQuery {
  from?: string;
  to?: string;
  deviceId?: string;
  channel?: number;
  kind?: 'clip' | 'recording';
  limit?: number;
}
export interface OffsiteFile extends HubChan {
  id: number;
  kind: 'clip' | 'recording';
  camera: string;
  /** Event kinds joined by commas, or "recording". */
  label: string;
  start: string;
  end: string;
  path: string;
  size: number;
  encrypted: boolean;
  computer: string;
  mine: boolean;
  locked: boolean;
}

/** Scheduled backups. */
export interface BackupConfig {
  enabled: boolean;
  folder: string;
  schedule: 'daily' | 'weekly';
  /** HH:MM, local time. */
  time: string;
  /** 0 Sunday … 6, for weekly. */
  weekday: number;
  keep: number;
  pictures: boolean;
}
export interface BackupStatus {
  running: boolean;
  lastAt?: string;
  lastOk: boolean;
  lastError?: string;
  lastPath?: string;
  lastSize?: number;
  lastSuccessAt?: string;
  nextAt?: string;
  failures?: number;
}
export interface BackupLocation {
  kind: string;
  name: string;
  path: string;
  root: string;
}
export interface BackupFile {
  name: string;
  path: string;
  size: number;
  modified: string;
}
export interface BackupManifest {
  format: number;
  app: string;
  version: string;
  schema: number;
  created: string;
  machine: string;
  pictures: boolean;
  devices: number;
  secrets: number;
  dbSize: number;
  files: number;
}
export interface BackupPending {
  manifest: BackupManifest;
  from: string;
  safety?: string;
  at: string;
}
export type BackupDriveKind = 'google-drive' | 'onedrive' | 'dropbox' | 'webdav' | 's3';
/** A storage VNVR uploads backups to itself. */
export interface BackupDrive {
  kind: BackupDriveKind;
  /** This build can connect it. */
  available: boolean;
  connected: boolean;
  account: string;
  pending?: string;
  uploading?: boolean;
  lastAt?: string;
  lastSuccessAt?: string;
  error?: string;
  reconnect?: boolean;
  failures?: number;
  retryAt?: string;
}
/** WebDAV and S3 fields; `vietnamese` is for the sign-in's last page. */
export interface BackupDriveParams {
  url?: string;
  user?: string;
  password?: string;
  region?: string;
  bucket?: string;
  vietnamese?: boolean;
}
export interface BackupRemoteFile {
  id: string;
  name: string;
  size: number;
  modified: string;
}
export interface BackupInfo {
  clouds: BackupDrive[];
  config: BackupConfig;
  hasPassphrase: boolean;
  status: BackupStatus;
  kind: string;
  locations: BackupLocation[];
  files: BackupFile[];
  pending?: BackupPending;
  restored?: { manifest: BackupManifest; at: string; previous?: string; pictures?: number; error?: string };
  machine: string;
}
export type ExportFormat = 'csv' | 'xlsx';
/** An exported file: csv is text with a BOM, xlsx is base64. */
export interface ExportFile {
  filename: string;
  csv?: string;
  xlsx?: string;
  rows: number;
}
export interface FleetVehicle {
  id: number;
  plate: string;
  name?: string;
  group?: string;
  note?: string;
  created?: string;
}
export interface RollCallRow {
  vehicle: FleetVehicle;
  inside: boolean;
  firstIn?: string;
  lastOut?: string;
  visits: number;
}

// ---- Known people (ai.people.*) ----

/** One picture in a person's memory (JPEG, base64). */
export interface KnownFace {
  id: number;
  created: string;
  picture?: string;
  /** Made with an older face model: not used until added again. */
  stale?: boolean;
}
export interface PersonSeen {
  id: number;
  personId: string;
  name: string;
  deviceId: string;
  channel: number;
  /** RFC 3339: first and last sight of this visit. */
  at: string;
  last: string;
  /** sure: recognised; review: waits for the user; right / wrong: answered. */
  status: 'sure' | 'review' | 'right' | 'wrong';
  score: number;
  picture?: string;
}
/** What happens when a person is recognised for sure. */
export interface PersonActions {
  /** Show it in the notification centre (the bell). */
  notice: boolean;
  /** Send it to every provider that is on: Telegram, Zalo, webhook. */
  message: boolean;
  /** With the face. */
  picture: boolean;
  /** Minutes of silence about this person after telling: 10, 30, 60, 240 or 720. */
  gapMin: number;
}
export interface KnownPerson {
  id: string;
  name: string;
  /** Only for people added by an early build. */
  consentBy?: string;
  created: string;
  faces: KnownFace[];
  actions: PersonActions;
  lastSeen?: PersonSeen;
}
export interface PeopleList {
  people: KnownPerson[];
  review: number;
  available: boolean;
  maxPeople: number;
  maxFaces: number;
  goodFaces: number;
}
export interface PeopleSeen {
  seen: PersonSeen[];
  review: number;
}
/** Somebody who walked past without being recognised; the core keeps them in memory for minutes only. */
export interface Passer {
  id: number;
  deviceId: string;
  channel: number;
  at: string;
  picture?: string;
  why: 'no_face' | 'small' | 'turned' | 'near' | 'nobody';
  /** Who they were most like (0..1). */
  likeId?: string;
  score?: number;
  looks: number;
  found: number;
  eyes?: number;
  turn?: number;
}
/** Why a picture was not kept. */
export type FaceReason = 'no_face' | 'many_faces' | 'small' | 'turned' | 'dark' | 'bright' | 'blurred';
export interface FaceAddResult {
  face?: KnownFace;
  reason?: FaceReason;
  /** Another enrolled person this one looks like. */
  like?: string;
  /** Far from the person's other pictures. */
  unlike?: boolean;
}

/** One tracked object in view, its box normalised x1, y1, x2, y2 (ai.tracks). */
export interface AITrackBox {
  id: number;
  class: string;
  box: [number, number, number, number];
  /** What its plate reads so far, on a camera that reads plates. */
  plate?: string;
}
export interface AITracks {
  deviceId: string;
  channel: number;
  boxes: AITrackBox[];
  /** When the analysed picture reached this computer, ms since 1970. */
  at?: number;
}

// ---- Receiving an installer's handover (handover.receive.*) ----

/** The receive code this computer shows. */
export interface HandoverCode {
  link: string;
  /** The link as a QR code: SVG path data, one unit per module. */
  qr: string;
  qrSize: number;
  /** This code's fingerprint, five groups of four digits. */
  fingerprint: string;
  /** Unix seconds. */
  exp: number;
  /** A 24 hour code, to send as a link. */
  long: boolean;
  /** A package can arrive over the local network. */
  listening: boolean;
  port?: number;
  /** A package is waiting to be confirmed. */
  pending: boolean;
}

export type ReceiveState = 'new' | 'update' | 'old' | 'other_installer';
export type HandoverAction = 'add' | 'change' | 'remove' | 'same' | 'duplicate' | 'readd' | 'unsupported';
export type HandoverNote = 'no_password' | 'rtsp_port' | 'kept_by_user';

export interface HandoverChange {
  field: 'name' | 'address' | 'user' | 'password' | 'channel';
  from?: string;
  to?: string;
}

export interface HandoverItem {
  key: string;
  action: HandoverAction;
  name: string;
  vendor?: Vendor;
  link?: string;
  /** host:port, or the serial number. */
  address?: string;
  user?: string;
  channels?: number;
  changes?: HandoverChange[];
  /** The camera already here, for a duplicate. */
  existing?: string;
  notes?: HandoverNote[];
}

export interface HandoverProject {
  id: string;
  name: string;
  address?: string;
  revision: number;
  warrantyUntil?: string;
  state: ReceiveState;
  items: HandoverItem[];
}

/** What the waiting package would do. Passwords are never part of it. */
export interface HandoverPreview {
  importId: string;
  plan: string;
  installer: { name: string; phone?: string; keepsPassword: boolean };
  /** The installer's fingerprint, and this receive code's. */
  fingerprint: string;
  receiverFingerprint: string;
  known: boolean;
  keyChanged: boolean;
  projects: HandoverProject[];
}

export interface HandoverResult {
  added: number;
  changed: number;
  removed: number;
  needPassword: string[];
}

// ---- Scenarios (flows.*, docs/reference/scenarios.md) ----
export type FlowNodeType =
  | 'start' | 'see' | 'behave' | 'plate' | 'device' | 'clock' | 'face' | 'ask' | 'list' | 'hours'
  | 'snap' | 'zalo' | 'tele' | 'notice' | 'hook' | 'mark' | 'speak' | 'end'
  | 'wait'
  | 'once'
  | 'http'
  | 'python'
  | 'cond'
  | 'call'
  | 'zchat';
/** A parameter, a header or a form field. */
export interface FlowPair {
  name: string;
  value: string;
}
export interface FlowCam {
  device: string;
  channel: number;
}
/** Blocks that send through an identity of Settings, Notifications. */
export type FlowSender = 'tele' | 'zalo' | 'zchat';
/** Settings of a block; each type uses its own fields. */
export interface FlowCfg {
  cams?: FlowCam[];
  /** Seconds between two runs on one camera. */
  rest?: number;
  busy?: 'skip' | 'queue' | 'both';
  /** Also tells every linked chat there when a block fails. */
  alarm?: FlowSender;
  /** "HH:MM"; both empty: all day. */
  from?: string;
  to?: string;
  /** person, vehicle (any) or a class of an own model. */
  class?: string;
  zone?: string;
  hold?: number;
  rule?: string;
  kind?: 'loss' | 'tamper' | 'motion';
  every?: number;
  /** Clock: "HH:MM" instead of every, on days (0 is Sunday; none: every day). */
  at?: string;
  days?: number[];
  /** Ids of saved people; empty: everybody saved. */
  people?: string[];
  wait?: number;
  service?: string;
  question?: string;
  fail?: 'yes' | 'no' | 'unsure';
  group?: string;
  cam?: FlowCam;
  object?: boolean;
  /** Senders, and alarm of Start: the identity. Empty: the bot an older version had. */
  identity?: string;
  /** Who gets the message, or with alarm is told of a failure. Empty: nobody, and the scenario cannot be turned on. */
  chats?: string[];
  /** May hold {camera} {time} {person} {plate} {answer} {reply} {status} {data}. */
  text?: string;
  picture?: boolean;
  loud?: boolean;
  url?: string;
  label?: string;
  where?: 'computer' | 'remote';
  volume?: number;
  /** 'computer' or 'service:name'; none: the voice of the app. */
  voice?: string;
  /** Percent of the usual speed; none: as set for the app. */
  rate?: number;
  /** Wait: seconds. */
  secs?: number;
  /** Once: seconds before it goes on as yes again on the same camera. */
  gap?: number;
  /** Blocks that call something outside: seconds one try may take (0: as the service allows), and further tries. */
  limit?: number;
  retry?: number;
  /** http: the request; url, values and raw may hold tokens. */
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  query?: FlowPair[];
  headers?: FlowPair[];
  auth?: 'bearer' | 'basic';
  user?: string;
  secret?: string;
  body?: 'json' | 'form' | 'multi' | 'text';
  raw?: string;
  fields?: FlowPair[];
  /** The part of a JSON answer to keep: "data.0.name". */
  pick?: string;
  /** http: an address at home may have a self-signed certificate. */
  selfSigned?: boolean;
  /** call: the secret part of the address others call. */
  key?: string;
  /** python: defines run(data); data holds fields and, with picture, the picture. */
  code?: string;
  packages?: string[];
  internet?: boolean;
  /** python: the only sites it may reach; "*": any. */
  hosts?: string[];
  /** python: a project from GitHub the code can import from. */
  repo?: PythonRepo;
  /** cond: the value of token left against value. */
  left?: 'data' | 'answer' | 'reply' | 'status' | 'person' | 'plate' | 'camera';
  op?: 'is' | 'not' | 'has' | 'hasnot' | 'more' | 'less' | 'empty' | 'filled';
  value?: string;
}
/** Lets one program in. cams: "<device>:<channel>"; none: every camera. */
export interface McpKey {
  id: string;
  name: string;
  cams?: string[];
  pictures?: boolean;
  plates?: boolean;
  control?: boolean;
  created: string;
  usedAt?: string;
  usedBy?: string;
}
export interface McpState {
  on: boolean;
  port: number;
  /** Also programs on other computers of the private network. */
  lan: boolean;
  open: boolean;
  /** 'busy': another program has the port. */
  error?: string;
  addresses: string[];
  keys: McpKey[];
}
export interface SpeechVoice {
  id: string;
  name: string;
  lang: string;
  gender?: 'female' | 'male' | (string & {});
}
export type SpeechService = 'azure' | 'google';
/** How sentences are read aloud on this computer. */
export interface SpeechSettings {
  /** Empty: Microsoft's once there is an Azure key, else the computer's. */
  voice: string;
  rate: number;
  /** The one that makes. */
  used: string;
  lang: 'vi' | 'en';
  hasAzure: boolean;
  azureRegion?: string;
  hasGoogle: boolean;
}
export interface FlowNode {
  id: string;
  type: FlowNodeType;
  /** Its centre, and its top. */
  x: number;
  y: number;
  cfg: FlowCfg;
  /** Switched off by the user: an event starts nothing, another block is passed over. */
  off?: boolean;
}
export interface FlowEdge {
  id: string;
  from: string;
  port: string;
  to: string;
}
export interface Flow {
  /** '' for one not saved yet. */
  id: string;
  name: string;
  icon?: string;
  on: boolean;
  nodes: FlowNode[];
  edges: FlowEdge[];
  updated?: string;
}
export interface FlowProblem {
  node?: string;
  code: 'no_camera' | 'no_event' | 'not_an_event' | 'event_inside' | 'unreachable' | 'empty' | 'zone_many_cameras' | 'event_off' | 'bad_json' | 'no_action' | 'open_branch';
  field?: string;
  port?: string;
  warning?: boolean;
}
/** Something a camera lacks for the scenario to work there; 'module': class is switched off on the whole computer. */
export interface FlowNeed {
  cam: FlowCam;
  node: string;
  what: 'ai' | 'model' | 'kind' | 'rule' | 'plates' | 'people' | 'camera' | 'module';
  class?: string;
  rule?: string;
}
export interface FlowStep {
  node: string;
  port?: string;
  note?: string;
  error?: string;
  /** The block is switched off. */
  skip?: boolean;
  /** Since the run began. */
  ms: number;
  /** The block before it; none: the event started this one. */
  from?: string;
  /** What was known after it: camera, time, class, rule, person, plate, answer, reply, status, data, and text for what it sent. */
  data?: Record<string, string>;
  /** It went on with a picture (flows.picture). */
  picture?: boolean;
}
export interface FlowRun {
  id: number;
  flow: string;
  at: string;
  cam: FlowCam;
  steps: FlowStep[];
  done: boolean;
  /** Run by hand. */
  test?: boolean;
}
/** A run under way: node begins, step ended, or (end) all is over; done: it was not stopped. */
export interface FlowProgress {
  run: number;
  flow: string;
  cam: FlowCam;
  test?: boolean;
  node?: string;
  step?: FlowStep;
  end?: boolean;
  done?: boolean;
}
export interface FlowState extends Flow {
  problems: FlowProblem[];
  needs: FlowNeed[];
  sends: ('ask' | FlowSender | 'hook' | 'http' | 'speak' | 'call' | 'python')[];
  lastRun?: FlowRun;
}
/** Where other systems call this computer to start a scenario. */
export interface FlowCalls {
  port: number;
  /** Private ones of this computer. */
  addresses: string[];
  open: boolean;
  /** A scenario that is on waits for calls. */
  wanted: boolean;
  /** 'busy': another program has the port. */
  error?: string;
  /** What the last call with the key asked about held. */
  last?: { at: string; body: string };
}
/** What an API block sent once by hand got back, whatever the status. */
export interface FlowSent {
  status: number;
  body: string;
  /** Only the beginning is in body. */
  cut?: boolean;
  ms: number;
  sentUrl: string;
  sentBody?: string;
}
/** Whether the code of a Python block can run here. */
export interface PythonState {
  supported: boolean;
  installed: boolean;
  /** With the packages of the block. */
  ready: boolean;
  /** The files of the project are not on this computer. */
  noProject?: boolean;
  /** The user said yes to this very code. */
  agreed: boolean;
  version: string;
  size: number;
  state?: 'python' | 'packages' | 'failed';
  received?: number;
  total?: number;
  error?: string;
  /** What the installer said. */
  detail?: string;
}
/** One state of a project on GitHub: a commit and the sum of its files. */
export interface PythonRepo {
  /** owner/name */
  name: string;
  commit: string;
  sum: string;
  /** The branch or tag followed; none: the usual branch. */
  ref?: string;
  /** The folder used, when not all of it. */
  dir?: string;
}
export interface PythonFile {
  path: string;
  size: number;
  /** When a person can read it. */
  text?: string;
  /** Not kept: machine code, compiled Python or a link. */
  out?: boolean;
}
export interface PythonProject {
  repo: PythonRepo;
  /** The address named this file. */
  file?: string;
  files: PythonFile[];
  packages?: string[];
  /** Asked for, but not possible here. */
  skipped?: string[];
}
export interface PythonTried {
  /** JSON. */
  result?: string;
  log?: string;
  error?: string;
  ms: number;
}
export interface FlowsList {
  flows: FlowState[];
  paused: boolean;
  /** These and the AI settings are encrypted on the disk. */
  sealed: boolean;
}
