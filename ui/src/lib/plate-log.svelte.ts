// The plate log's filters: what is typed and picked, kept while VNVR is open so
// coming back from a video finds the same list, and what the core is asked.

import { addDays, dayStart } from './timeline.ts';
import type { PlateLogFilter } from '../core/index.ts';

export interface PlateLogView {
  text: string;
  near: boolean;
  status: '' | 'read' | 'unread';
  /** '' all, a device id, or "deviceId:channel" (keyOf). */
  camera: string;
  class: string;
  /** '' all, 'yes', 'no', or "g:<group>". */
  list: string;
  fromDay: string;
  toDay: string;
  fromTime: string;
  toTime: string;
}

export const emptyView = (): PlateLogView => ({ text: '', near: false, status: '', camera: '', class: '', list: '', fromDay: '', toDay: '', fromTime: '', toTime: '' });

export const plateLog = $state<{ view: PlateLogView; auto: boolean }>({ view: emptyView(), auto: true });

/** How many filters narrow the list. */
export const filterCount = (v: PlateLogView): number =>
  [v.text.trim(), v.status, v.camera, v.class, v.list, v.fromDay, v.toDay, v.fromTime, v.toTime].filter(Boolean).length;

/** What the core is asked. Days are whole, the last one included. */
export function toFilter(v: PlateLogView): PlateLogFilter {
  const out: PlateLogFilter = {};
  // A dash or a dot alone asks for nothing.
  if (/[\p{L}\p{N}]/u.test(v.text)) {
    out.text = v.text.trim();
    if (v.near) out.near = true;
  }
  if (v.status) out.status = v.status;
  const cut = v.camera.lastIndexOf(':');
  if (cut > 0) {
    out.deviceId = v.camera.slice(0, cut);
    out.channel = Number(v.camera.slice(cut + 1));
  } else if (v.camera) out.deviceId = v.camera;
  if (v.class) out.class = v.class;
  if (v.list.startsWith('g:')) out.group = v.list.slice(2);
  else if (v.list) out.list = v.list as 'yes' | 'no';
  // Picked the wrong way round: the same days.
  const [a, b] = v.fromDay && v.toDay && v.fromDay > v.toDay ? [v.toDay, v.fromDay] : [v.fromDay, v.toDay];
  if (a) out.from = new Date(dayStart(a)).toISOString();
  if (b) out.to = new Date(dayStart(addDays(b, 1))).toISOString();
  if (v.fromTime) out.fromTime = v.fromTime;
  if (v.toTime) out.toTime = v.toTime;
  return out;
}
