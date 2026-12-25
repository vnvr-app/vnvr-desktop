// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.

export type DirectDevice = {
  id: string;
  name: string;
  /** How the phone reaches it. */
  link: 'p2p' | 'address';
  vendor: 'dahua' | 'hikvision' | 'onvif' | 'xmeye';
  serial?: string;
  host?: string;
  port?: number;
  /** RTSP port when the router forwards it to something other than 554. */
  rtspPort?: number;
  /** The device as last read (channels, capabilities), so it lists while offline. */
  cached?: unknown;
  user: string;
  password: string;
  addedAt: number;
  /** Received from an installer (src/handover): the site it belongs to. */
  site?: { id: string; name: string; installer: string; installerPhone?: string };
};

export type Prefs = {
  theme: 'system' | 'dark' | 'light';
  language: 'system' | string;
  /** Installer mode (src/installer): customers and projects. Off or absent: the app as usual. */
  installer?: boolean;
  /** The installer's (or shop's) name, phone and address, put on records, quotes and (name, phone) handover packages. */
  installerName?: string;
  installerPhone?: string;
  installerAddress?: string;
  /** When the installer records first changed since their last backup (ms); 0: saved. */
  unsavedSince?: number;
};
