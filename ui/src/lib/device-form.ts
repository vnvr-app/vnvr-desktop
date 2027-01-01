// Add-device form logic, kept out of the component so it can be tested.

import type { AddDeviceParams, Device, DeviceGroup, DeviceLink, DeviceUpdate, Found, Vendor } from '../core/types.ts';

export interface DeviceForm {
  vendor: Vendor | '';
  host: string;
  port: string;
  username: string;
  password: string;
  name: string;
  rtspUrl: string;
  /** Serial number, for the vendor cloud tab. */
  serial: string;
  /** LAN_BRANDS id picked in the manual tab; '' for none. */
  brand: string;
  /** Camera group the new camera goes into; '' for none. */
  groupId: string;
}

/** Marks English keys for i18n-extract; the component translates them when shown. */
const t = (key: string): string => key;

export type FormErrors = Partial<Record<keyof DeviceForm, string>>;

export const emptyForm = (): DeviceForm => ({ vendor: '', host: '', port: '', username: 'admin', password: '', name: '', rtspUrl: '', serial: '', brand: '', groupId: '' });

export const VENDOR_LABELS: Record<Vendor, string> = {
  hikvision: 'Hikvision',
  dahua: 'Dahua',
  onvif: 'ONVIF',
  rtsp: 'RTSP',
  webcam: 'Capture device',
  phone: 'Phone',
};

/** Prefills the form from a discovery result. */
export function fromFound(f: Found, previous: DeviceForm = emptyForm()): DeviceForm {
  const form: DeviceForm = {
    ...previous,
    vendor: f.vendor ?? '',
    host: f.host,
    port: f.port && f.port !== 80 ? String(f.port) : '',
    name: previous.name || f.model || '',
    rtspUrl: '',
    brand: '',
  };
  const brand = scanBrand(f);
  return brand ? applyBrand(form, brand) : form;
}

/**
 * The LAN brand of a discovery result: the port scan's hint, or EZVIZ by its
 * model code. EZVIZ models start with "CS-" and answer Hikvision's SADP, so
 * the scan alone calls them Hikvision.
 */
export function scanBrand(f: Pick<Found, 'brand' | 'model' | 'vendor'>): LanBrand | undefined {
  if (f.brand) return lanBrand(f.brand);
  return f.vendor !== 'dahua' && /^CS-/i.test(f.model ?? '') ? lanBrand('ezviz') : undefined;
}

/** What to say instead of "cannot connect" when the brand needs more; an English key. */
export function unreachableHint(f: Pick<DeviceForm, 'brand' | 'vendor'>): string | undefined {
  if (f.brand !== 'ezviz') return undefined;
  return f.vendor === 'rtsp'
    ? t('Cannot connect to the camera. Turn on RTSP in the EZVIZ app or EZVIZ Studio and use the verification code as the password. Also check the address and that the camera is on this network.')
    : t('Cannot connect to the camera. Not every EZVIZ model supports ONVIF: set Type to RTSP stream address, turn on RTSP in the EZVIZ app or EZVIZ Studio, and use the verification code as the password.');
}

/**
 * Said after adding or refreshing a device that shows one camera only because
 * its HTTP port did not answer: a recorder has more. An English key.
 */
export function oneCameraHint(d: Pick<Device, 'channels' | 'info' | 'link'>): string | undefined {
  if (!d.info.noApi || d.channels.length !== 1) return undefined;
  // Through a vendor cloud there is no HTTP port to enter.
  if (d.link) return t('Only 1 camera of {name} was found, because its HTTP port does not give the list of cameras. If it is a recorder, turn off the redirect from HTTP to HTTPS in its network settings, then remove it here and add it again.');
  return t('Only 1 camera of {name} was found, because its HTTP port did not answer. If it is a recorder, open Edit camera and enter the HTTP port from its network settings.');
}

/**
 * Consumer brands viewed on the local network (docs/reference/camera-brands.md).
 * Picking one sets the driver that gives the most (Dahua or ONVIF bring
 * channels, PTZ and events; plain RTSP is the fallback), the port, an RTSP
 * address template, and a one-line hint on which password to use and what
 * to turn on first. Text values are English i18n keys.
 */
export interface LanBrand {
  id: string;
  label: string;
  vendor: Vendor;
  /** Port to prefill ('' keeps the driver default). */
  port?: string;
  /** For vendor 'rtsp': main stream address, {host} replaced by the address. */
  rtsp?: string;
  hint: string;
  /** No local stream on most models: the hint says so, shown as a warning. */
  limited?: boolean;
}

export const LAN_BRANDS: LanBrand[] = [
  { id: 'dahua', label: 'Dahua / KBVision', vendor: 'dahua',
    hint: t('Use the device password set at first setup.') },
  { id: 'imou', label: 'Imou', vendor: 'dahua',
    hint: t('User admin. The password is the safety code on the device label, or the device password set in the phone app. If it does not connect, turn on RTSP or ONVIF in the camera settings of the phone app.') },
  { id: 'hikvision', label: 'Hikvision / HiLook', vendor: 'hikvision',
    hint: t('Use the admin password set when the device was activated.') },
  { id: 'ezviz', label: 'EZVIZ', vendor: 'rtsp', rtsp: 'rtsp://{host}:554/Streaming/Channels/101',
    hint: t('User admin. The password is the 6-letter verification code on the device label. Turn on RTSP in the EZVIZ app (local service settings) or EZVIZ Studio, and turn off video encryption. Some models also support ONVIF, which you can choose as the type.') },
  { id: 'xmeye', label: 'XMeye / iCSee', vendor: 'onvif', port: '8899',
    hint: t('Use the device password. Many of these devices ship with user admin and an empty password: set one first. If ONVIF does not answer, choose RTSP stream address.') },
  { id: 'yoosee', label: 'Yoosee', vendor: 'rtsp', rtsp: 'rtsp://{host}:554/onvif1',
    hint: t('User admin. In the phone app, turn on RTSP and set an RTSP password, then use that password here.') },
  { id: 'tapo', label: 'TP-Link Tapo', vendor: 'onvif', port: '2020',
    hint: t('Create a camera account in the phone app (advanced settings) and use it here. Battery models have no local stream.') },
  { id: 'tuya', label: 'Tuya / Smart Life', vendor: 'rtsp', rtsp: 'rtsp://{host}:554/live/ch00_0', limited: true,
    hint: t('Most of these cameras have no local stream and only work through the vendor cloud. Models with an ONVIF or local RTSP switch in the phone app work: use the password set there.') },
  { id: 'xiaomi', label: 'Xiaomi', vendor: 'rtsp', limited: true,
    hint: t('Xiaomi cameras have no local stream with their own firmware.') },
];

export const lanBrand = (id: string): LanBrand | undefined => LAN_BRANDS.find((b) => b.id === id);

/** The RTSP template of a brand for this host (an example address when the host is empty). */
export const brandRtsp = (b: LanBrand, host: string): string => (b.rtsp ? b.rtsp.replace('{host}', host.trim() || '192.168.1.64') : '');

/** Applies a brand to the form: driver, port and, for RTSP, the address template. */
export function applyBrand(f: DeviceForm, b: LanBrand | undefined): DeviceForm {
  if (!b) return { ...f, brand: '' };
  const next: DeviceForm = { ...f, brand: b.id, vendor: b.vendor, port: b.port ?? '' };
  if (b.vendor === 'rtsp') next.rtspUrl = b.rtsp && f.host.trim() ? brandRtsp(b, f.host) : '';
  return next;
}

/**
 * Splits credentials out of an RTSP URL a user pasted
 * (rtsp://user:pass@host/…), so they go in the password field and never sit in the URL.
 */
export function splitRtspUrl(raw: string): { url: string; host: string; username?: string; password?: string } | null {
  let u: URL;
  try {
    u = new URL(raw.trim());
  } catch {
    return null;
  }
  if (u.protocol !== 'rtsp:' && u.protocol !== 'rtsps:') return null;
  const username = u.username ? decodeURIComponent(u.username) : undefined;
  const password = u.password ? decodeURIComponent(u.password) : undefined;
  u.username = '';
  u.password = '';
  return { url: u.toString(), host: u.hostname.replace(/^\[|\]$/g, ''), username, password };
}

const HOST = /^(?:[a-zA-Z0-9-]+\.)*[a-zA-Z0-9-]+$|^\[?[0-9a-fA-F:]+\]?$/;

/** Returns English error keys per field (shown through t()), empty when valid. */
export function validate(f: DeviceForm): FormErrors {
  const e: FormErrors = {};
  if (f.vendor === 'rtsp') {
    if (!splitRtspUrl(f.rtspUrl)) e.rtspUrl = t('Enter a stream address that starts with rtsp://');
  } else if (!f.host.trim()) {
    e.host = t('Enter the IP address or host name');
  } else if (!HOST.test(f.host.trim())) {
    e.host = t('This is not a valid IP address or host name');
  }
  if (f.port.trim()) {
    const n = Number(f.port);
    if (!Number.isInteger(n) || n < 1 || n > 65535) e.port = t('Use a port from 1 to 65535');
  }
  if (!f.username.trim()) e.username = t('Enter the user name');
  return e;
}

export function toParams(f: DeviceForm): AddDeviceParams {
  const p: AddDeviceParams = {
    host: f.host.trim(),
    username: f.username.trim(),
    password: f.password,
  };
  if (f.vendor) p.vendor = f.vendor;
  if (f.port.trim()) p.port = Number(f.port);
  if (f.name.trim()) p.name = f.name.trim();
  if (f.groupId) p.groupId = f.groupId;
  if (f.vendor === 'rtsp') {
    const r = splitRtspUrl(f.rtspUrl);
    if (r) {
      p.rtspUrl = r.url;
      p.host = r.host;
    }
  }
  return p;
}

/**
 * Vendor P2P/cloud services the "Via vendor cloud" tab offers, one entry per
 * core link provider (core/internal/link). Adding a service: register it in
 * the core, add its id to DeviceLink and an entry here; the dialog, lists and
 * validation follow. Text values are English i18n keys.
 */
export interface CloudProvider {
  link: DeviceLink;
  vendor: Vendor;
  /** Choice in the tab. */
  label: string;
  /** Short name in device lists ("Via …"). */
  via: string;
  /** What the owner must know, in one line. */
  note: string;
  serial: RegExp;
}

export const CLOUD_PROVIDERS: CloudProvider[] = [
  {
    link: 'dahua-p2p',
    vendor: 'dahua',
    label: t('Dahua / KBVision through P2P, by serial number'),
    via: t('Via Dahua cloud'),
    note: t('P2P must be on in the device. Video may pass through the maker\'s servers.'),
    serial: /^[A-Z0-9]{8,32}$/,
  },
];

export const cloudProvider = (link: DeviceLink | '' | undefined): CloudProvider | undefined => CLOUD_PROVIDERS.find((p) => p.link === link);

const normalSerial = (s: string) => s.replace(/\s+/g, '').toUpperCase();

/** Validates the vendor cloud tab (Dahua P2P: serial, user name). */
export function validateCloud(f: DeviceForm, provider: CloudProvider = CLOUD_PROVIDERS[0]): FormErrors {
  const e: FormErrors = {};
  const serial = normalSerial(f.serial);
  if (!serial) e.serial = t('Enter the serial number');
  else if (!provider.serial.test(serial)) e.serial = t('A serial number has 8 to 32 letters and digits');
  if (!f.username.trim()) e.username = t('Enter the user name');
  if (!f.password) e.password = t('Enter the password of the device');
  return e;
}

export function toCloudParams(f: DeviceForm, provider: CloudProvider = CLOUD_PROVIDERS[0]): AddDeviceParams {
  const p: AddDeviceParams = {
    host: '',
    link: provider.link,
    serial: normalSerial(f.serial),
    vendor: provider.vendor,
    username: f.username.trim(),
    password: f.password,
  };
  if (f.name.trim()) p.name = f.name.trim();
  return p;
}

/** Where a device is reached, for lists: its address, or which cloud (translated with tr). */
export function deviceAddress(d: Pick<Device, 'host' | 'port' | 'link'> & { info?: Pick<Device['info'], 'vendor'> }, tr: (key: string) => string): { text: string; cloud: boolean } {
  const cloud = d.link ? cloudProvider(d.link) : undefined;
  if (cloud) return { text: tr(cloud.via), cloud: true };
  if (d.link) return { text: tr(t('Via vendor cloud')), cloud: true };
  if (d.info?.vendor === 'webcam') return { text: tr(t('This computer')), cloud: true };
  if (d.info?.vendor === 'phone') return { text: tr(t('Paired phone')), cloud: true };
  return { text: `${d.host}${d.port && d.port !== 80 ? `:${d.port}` : ''}`, cloud: false };
}

// ---- Editing a device (devices.update) ----

/** Part of this computer or of a paired phone: no address, no login. */
export const isAttached = (v: Vendor): boolean => v === 'webcam' || v === 'phone';

/** How a device is reached, which decides the address fields of its edit form. */
export type DeviceKind = 'cloud' | 'rtsp' | 'attached' | 'direct';
export const deviceKind = (d: Pick<Device, 'link' | 'info'>): DeviceKind => (d.link ? 'cloud' : d.info.vendor === 'rtsp' ? 'rtsp' : isAttached(d.info.vendor) ? 'attached' : 'direct');

export interface EditForm {
  name: string;
  host: string;
  port: string;
  rtspUrl: string;
  serial: string;
  /** Empty keeps the stored user name (the core never returns it). */
  username: string;
  /** Empty keeps the stored password. */
  password: string;
  /** Password of the device's stream encryption; empty keeps the stored one. */
  videoKey: string;
  groupId: string;
}

export function editFormOf(d: Device): EditForm {
  return {
    name: d.name,
    host: d.host,
    port: d.port && d.port !== 80 ? String(d.port) : '',
    rtspUrl: d.rtspUrl ?? '',
    serial: d.cloudSerial ?? '',
    username: '',
    password: '',
    videoKey: '',
    groupId: d.groupId ?? '',
  };
}

export type EditErrors = Partial<Record<keyof EditForm, string>>;

/** English error keys per field, empty when valid. */
export function validateEdit(d: Device, f: EditForm): EditErrors {
  const e: EditErrors = {};
  if (!f.name.trim()) e.name = t('Enter a name');
  else if (f.name.trim().length > 100) e.name = t('Use at most 100 characters');
  const kind = deviceKind(d);
  if (d.remote) return validateHubEdit(kind, d, f, e);
  if (kind === 'rtsp') {
    if (!splitRtspUrl(f.rtspUrl)) e.rtspUrl = t('Enter a stream address that starts with rtsp://');
  } else if (kind === 'cloud') {
    const p = cloudProvider(d.link);
    const serial = normalSerial(f.serial);
    if (!serial) e.serial = t('Enter the serial number');
    else if (p && !p.serial.test(serial)) e.serial = t('A serial number has 8 to 32 letters and digits');
  } else if (kind === 'direct') {
    if (!f.host.trim()) e.host = t('Enter the IP address or host name');
    else if (!HOST.test(f.host.trim())) e.host = t('This is not a valid IP address or host name');
    if (f.port.trim()) {
      const n = Number(f.port);
      if (!Number.isInteger(n) || n < 1 || n > 65535) e.port = t('Use a port from 1 to 65535');
    }
  }
  return e;
}

/** Longest stream encryption password the core takes. */
export const MAX_VIDEO_KEY = 64;

/**
 * Whether the edit form asks for the stream encryption password. Dahua's own
 * encryption does not reach the video VNVR plays. A Hub that never told about
 * encryption is an older one and would ignore the password.
 */
export function hasVideoKey(d: Device): boolean {
  if (d.info.videoLock) return d.info.videoLock !== 'foreign';
  return !d.remote && ['hikvision', 'onvif', 'rtsp'].includes(d.info.vendor);
}

/**
 * A device of the Hub: its address never leaves the Hub, so an empty field
 * keeps it, and a new one needs the password (the Hub would otherwise send the
 * stored one to whatever answers there).
 */
function validateHubEdit(kind: DeviceKind, d: Device, f: EditForm, e: EditErrors): EditErrors {
  const typed = kind === 'rtsp' ? f.rtspUrl : kind === 'cloud' ? f.serial : kind === 'direct' ? f.host + f.port : '';
  if (!typed.trim()) return e;
  if (kind === 'rtsp' && !splitRtspUrl(f.rtspUrl)) e.rtspUrl = t('Enter a stream address that starts with rtsp://');
  if (kind === 'cloud' && !(cloudProvider(d.link)?.serial.test(normalSerial(f.serial)) ?? true)) e.serial = t('A serial number has 8 to 32 letters and digits');
  if (kind === 'direct') {
    if (f.host.trim() && !HOST.test(f.host.trim())) e.host = t('This is not a valid IP address or host name');
    const n = Number(f.port);
    if (f.port.trim() && (!Number.isInteger(n) || n < 1 || n > 65535)) e.port = t('Use a port from 1 to 65535');
  }
  if (!f.password && !(kind === 'rtsp' && splitRtspUrl(f.rtspUrl)?.password)) e.password = t('Enter the password again to change the address');
  return e;
}

/** One line of the confirmation: what changes, from what to what (labels are English keys). */
export interface EditChange {
  label: string;
  from: string;
  to: string;
  /** A new password: shown as such, never its value. */
  secret?: boolean;
}

export interface EditPlan {
  update: DeviceUpdate;
  changes: EditChange[];
  /** The address or login changes: live view reconnects, and a mistake stops it (the core checks first). */
  reconnects: boolean;
  /** A new stream encryption password, tried on the video before it is kept. */
  videoKey: boolean;
}

/**
 * What saving the form would change. Only changed fields are sent. Passwords
 * are never shown: the change says "New password". A login typed into a
 * stream address moves to the user name and password fields first.
 */
export function editPlan(d: Device, f: EditForm, groups: DeviceGroup[], noGroup: string): EditPlan {
  const update: DeviceUpdate = { deviceId: d.id };
  const changes: EditChange[] = [];
  let reconnects = false;
  const name = f.name.trim();
  if (name !== d.name) {
    update.name = name;
    changes.push({ label: t('Name'), from: d.name, to: name });
  }
  const kind = deviceKind(d);
  let username = f.username.trim();
  let password = f.password;
  if (kind === 'rtsp') {
    const r = splitRtspUrl(f.rtspUrl);
    if (r) {
      if (r.username && !username) username = r.username;
      if (r.password && !password) password = r.password;
      if (r.url !== (d.rtspUrl ?? '')) {
        update.rtspUrl = r.url;
        changes.push({ label: t('Stream address'), from: d.rtspUrl ?? '', to: r.url });
        reconnects = true;
      }
    }
  } else if (kind === 'cloud') {
    const serial = normalSerial(f.serial);
    if (serial && serial !== d.cloudSerial) {
      update.serial = serial;
      changes.push({ label: t('Serial number'), from: d.cloudSerial ?? '', to: serial });
      reconnects = true;
    }
  } else if (kind === 'direct' && d.remote) {
    const host = f.host.trim();
    if (host) {
      update.host = host;
      changes.push({ label: t('IP address or host name'), from: '', to: host });
      reconnects = true;
    }
    if (f.port.trim()) {
      update.port = Number(f.port);
      changes.push({ label: t('Port'), from: '', to: f.port.trim() });
      reconnects = true;
    }
  } else if (kind === 'direct') {
    const host = f.host.trim();
    const port = f.port.trim() ? Number(f.port) : 80;
    if (host !== d.host || port !== (d.port || 80)) {
      if (host !== d.host) update.host = host;
      if (port !== (d.port || 80)) update.port = port;
      changes.push({ label: t('Address'), from: deviceAddress(d, (k) => k).text, to: deviceAddress({ host, port, link: undefined }, (k) => k).text });
      reconnects = true;
    }
  }
  if (username) {
    update.username = username;
    changes.push({ label: t('User name'), from: '', to: username });
    reconnects = true;
  }
  if (password) {
    update.password = password;
    changes.push({ label: t('Password'), from: '', to: '', secret: true });
    reconnects = true;
  }
  const videoKey = !!f.videoKey;
  if (videoKey) {
    update.videoKey = f.videoKey;
    changes.push({ label: t('Stream encryption password'), from: '', to: '', secret: true });
  }
  if (f.groupId !== (d.groupId ?? '')) {
    update.groupId = f.groupId;
    const gname = (id: string) => (id ? (groups.find((g) => g.id === id)?.name ?? id) : noGroup);
    changes.push({ label: t('Camera group'), from: gname(d.groupId ?? ''), to: gname(f.groupId) });
  }
  return { update, changes, reconnects, videoKey };
}
