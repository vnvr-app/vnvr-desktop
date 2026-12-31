<script lang="ts">
  import LoadRing from './LoadRing.svelte';
  import CopyReport from './CopyReport.svelte';
  // Playback: one camera, or every camera of a recorder at once on a shared
  // timeline. Click a tile to enlarge it in place (no new stream), double-click
  // to go back to the group. Every seek or speed change opens a new replay.
  import ZoomControl from './ZoomControl.svelte';
  import { held, PictureZoom, zoomable, zoomKey } from '../lib/zoom.svelte.ts';
  import TreeFilter from './TreeFilter.svelte';
  import ColumnResizer from './ColumnResizer.svelte';
  import { side } from '../lib/side.svelte.ts';
  import { entryCount, filterTree, groupUnitId, treeEntries } from '../lib/device-tree.ts';
  import { untrack } from 'svelte';
  import VideoSurface, { type SurfaceStatus } from './VideoSurface.svelte';
  import LocalVideo from './LocalVideo.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { fitCells, keyOf, parseKey } from '../lib/wall.ts';
  import { addDays, afterStop, clampView, clock, dateOf, dayStart, DAY_MS, hhmm, seekTarget, spans, ticks, zoomView, type View } from '../lib/timeline.ts';
  import { elapsed, savePicture, startClip as startClipFor, stopClip as stopClipHandle, type ClipHandle } from '../lib/snapshot.ts';
  import type { Channel, Codec, Device, DeviceEvent, LocalRecording, Recording, StreamKind } from '../core/index.ts';
  import { kindLabel } from '../lib/event-labels.ts';
  import EventPicture from './EventPicture.svelte';
  import { KIND_TONE } from '../lib/events.ts';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import VideoOff from '@lucide/svelte/icons/video-off';
  import DayInput from './DayInput.svelte';
  import ChevronLeft from '@lucide/svelte/icons/chevron-left';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import History from '@lucide/svelte/icons/history';
  import Pause from '@lucide/svelte/icons/pause';
  import Play from '@lucide/svelte/icons/play';
  import Camera from '@lucide/svelte/icons/camera';
  import Circle from '@lucide/svelte/icons/circle';
  import Square from '@lucide/svelte/icons/square';
  import ZoomIn from '@lucide/svelte/icons/zoom-in';
  import ZoomOut from '@lucide/svelte/icons/zoom-out';
  import Maximize from '@lucide/svelte/icons/maximize-2';
  import LayoutGrid from '@lucide/svelte/icons/layout-grid';
  import Rewind from '@lucide/svelte/icons/rewind';
  import FastForward from '@lucide/svelte/icons/fast-forward';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import AISearchPanel from './AISearchPanel.svelte';
  import type { Appearance } from '../core/index.ts';

  /** Older cores send no capabilities: assume playback works. */
  const canReplay = (d: Device | undefined) => !d?.capabilities || d.capabilities.includes('playback');
  const canSpeed = (d: Device | undefined) => !!d?.capabilities?.includes('speed');
  const SPEEDS = [1, 2, 4, 8] as const;
  /** Recorders limit simultaneous replays; more tiles than this would fail. */
  const MAX_GROUP = 9;

  /** Where recordings come from: the recorder, or files recorded on this computer. */
  type Source = 'nvr' | 'local';
  let source = $state<Source>(app.playbackSource);
  /** This core records locally (recording.* answered). */
  let localAvailable = $state(false);
  $effect(() => {
    app.core?.getRecordingConfig().then(
      () => (localAvailable = true),
      () => {
        localAvailable = false;
        if (source === 'local' && !app.devices.some(hubFiles)) source = 'nvr';
      },
    );
  });
  /** This computer's files were chosen for one camera that has no other source: the next camera is back on its recorder. */
  let localOnce = $state(false);
  $effect(() => {
    if (!localOnce) app.playbackSource = source;
  });
  /** Recordings on the computer of the Hub the device is seen through. */
  const hubFiles = (d: Device | undefined) => !!d?.capabilities?.includes('computer-recordings');
  const canPick = (d: Device | undefined) => (source === 'local' ? !d?.remote || hubFiles(d) : canReplay(d));

  /** The camera on screen cannot be replayed: said on its own black picture, never swapped for another camera. */
  const unsupported = (k: string) => !canPick(app.lookup(k).device);

  const firstKey = () => {
    const sel = app.selected;
    if (sel && app.lookup(sel).channel) return sel;
    for (const d of app.devices) if (canPick(d)) for (const c of d.channels) if (c.online) return keyOf(d.id, c.index);
    return null;
  };
  const first = firstKey();
  /** The Events page asks to open at an event: once, then forgotten. */
  const openAt = app.playbackAt;
  app.playbackAt = null;

  /** Channels on screen: one, or a recorder's whole group. */
  let keys = $state<string[]>(first ? [first] : []);
  /** The recorder or camera group this view came from (device id or group unit), for the list highlight. */
  let groupOf = $state<string | null>(null);
  let groupName = $state('');
  /** Enlarged tile in a group; null shows the whole group. */
  let focus = $state<string | null>(null);
  /** Tile the snapshot and record buttons act on. */
  let active = $state<string | null>(first);
  let date = $state(dateOf(openAt ?? Date.now()));
  let pendingAt: number | null = openAt;
  /** The moment on screen when the source is switched: played from the other one too, if it has it. */
  let keepAt: number | null = null;
  /** The moment last asked for on a camera that could not play it. */
  let askedAt: number | null = null;
  let stream = $state<StreamKind>('main');
  let speed = $state(1);
  let recs = $state<Record<string, Recording[]>>({});
  /** Files recorded on this computer, per channel (source 'local'). */
  let localFiles = $state<Record<string, LocalRecording[]>>({});
  /** Events the recorders reported for the channels on screen, this day. */
  let events = $state<DeviceEvent[]>([]);
  /** The camera cannot be replayed but this computer has files of that day. */
  let hasLocal = $state(false);
  let searching = $state(false);
  let searchError = $state('');
  /** RFC 3339 instant the current replay started from; null when stopped or paused. */
  let playStart = $state<string | null>(null);
  /** Where a pause left off, so Play resumes there. */
  let pausedAt = $state<number | null>(null);
  let now = $state(Date.now());
  let playingSince = $state(0);
  let clip = $state<ClipHandle | null>(null);
  let view = $state<View>({ start: dayStart(dateOf(Date.now())), len: DAY_MS });
  // Search with AI.
  let aiOpen = $state(app.playbackSearch !== null);
  let aiResults = $state<Appearance[]>([]);
  const aiMarks = $derived(
    aiResults
      .filter((a) => timelineKeys.includes(keyOf(a.deviceId, a.channel)))
      .map((a) => ({ id: a.id, at: Date.parse(a.start), kind: a.kind }))
      .filter((m) => m.at >= view.start && m.at < view.start + view.len),
  );
  /** A search result: show its camera (alone, or focused in the group) and play from there. */
  function jumpTo(k: string, at: number) {
    if (keys.includes(k)) {
      if (group) focus = k;
      active = k;
    } else showOne(k);
    if (dateOf(at) !== date) {
      // Played once that day's recordings are loaded.
      pendingAt = at;
      date = dateOf(at);
      return;
    }
    play(at);
  }

  interface TileState {
    zoom: PictureZoom;
    status: SurfaceStatus;
    failed: boolean;
    codec: Codec;
    kbps: number;
    track: string | null;
    shown: boolean;
    report?: (() => string) | null;
    fallback?: '' | 'converted' | 'repaired' | 'sub' | 'compat' | 'none' | 'busy' | 'full';
    surface?: { frameJpeg(): string | null };
    /** The Hub's files ran out for this camera (a gap, or the last one). */
    ended?: boolean;
    /** Real position of a local file player. */
    pos?: number | null;
    /** The frame on screen when playback was paused (base64 JPEG): shown, still, while paused. */
    still?: string | null;
  }
  const blank = (): TileState => ({ zoom: new PictureZoom(), status: 'connecting', codec: '', kbps: 0, track: null, shown: false, failed: false, report: null, fallback: '' });
  let tiles = $state<Record<string, TileState>>({});

  const group = $derived(keys.length > 1);
  /** The cameras on screen belong to another Hub: its computer's files come as a video from there. */
  const viaHub = $derived(keys.length > 0 && !!app.lookup(keys[0]).device?.remote);
  const sourceChoice = $derived(viaHub ? keys.some((k) => hubFiles(app.lookup(k).device)) : localAvailable);
  const start = $derived(dayStart(date));
  const target = $derived(active ? parseKey(active) : null);
  const activeTile = $derived(active ? tiles[active] : undefined);
  const anyShown = $derived(keys.some((k) => tiles[k]?.shown));
  /** Timeline shows the enlarged/active camera alone, or all of the group merged. */
  const recordings = $derived.by(() => {
    const src = group && !focus ? keys : [focus ?? active ?? keys[0]].filter(Boolean);
    return src.flatMap((k) => recs[k!] ?? []).sort((a, b) => Date.parse(a.start) - Date.parse(b.start));
  });
  const allRecordings = $derived(keys.flatMap((k) => recs[k] ?? []).sort((a, b) => Date.parse(a.start) - Date.parse(b.start)));
  const bars = $derived(spans(recordings, view.start, view.len));
  const timelineKeys = $derived(group && !focus ? keys : [focus ?? active ?? keys[0]].filter(Boolean));
  const marks2 = $derived(
    events
      .filter((e) => timelineKeys.includes(keyOf(e.deviceId, e.channel)))
      .map((e) => ({ e, at: Date.parse(e.start) }))
      .filter((m) => m.at >= view.start && m.at < view.start + view.len),
  );
  /** Events within ~6 px of the pointer, for the hover tip and click snapping. */
  const near = (f: number, px: number) => marks2.filter((m) => Math.abs((m.at - view.start) / view.len - f) * px <= 6);
  let barW = $state(0);
  const marks = $derived(ticks(view));
  const zoomed = $derived(view.len < DAY_MS);
  const localPos = $derived(source === 'local' && !viaHub ? (tiles[focus ?? active ?? keys[0] ?? '']?.pos ?? null) : null);
  const position = $derived(playStart ? (localPos ?? Date.parse(playStart) + (anyShown && playingSince ? (now - playingSince) * speed : 0)) : pausedAt);
  const isToday = $derived(date === dateOf(now));
  const speedOk = $derived(source === 'local' || keys.every((k) => canSpeed(app.lookup(k).device)));
  const cols = $derived(focus ? 1 : Math.ceil(Math.sqrt(keys.length)));
  const rows = $derived(focus ? 1 : Math.ceil(keys.length / cols));
  // Cells are 16:9 and as big as the area allows, like the Live wall's: a
  // camera keeps its shape on both pages whatever the window size.
  const PB_GAP = 4;
  let videoW = $state(0);
  let videoH = $state(0);
  const cells = $derived(fitCells(videoW - (group ? 2 * PB_GAP : 0), videoH - (group ? 2 * PB_GAP : 0), cols, rows, PB_GAP));
  const title = $derived.by(() => {
    if (group) return `${groupName} · ${t('{count, plural, one {# camera} other {# cameras}}', { count: keys.length })}`;
    const p = app.lookup(keys[0]);
    if (!p.channel) return '';
    return p.device && p.device.name !== p.channel.name ? `${p.device.name} · ${p.channel.name}` : p.channel.name;
  });

  $effect(() => {
    const id = setInterval(() => (now = Date.now()), 500);
    return () => clearInterval(id);
  });
  $effect(() => {
    if (anyShown) untrack(() => (playingSince = Date.now()));
  });

  function pickSource(s: Source) {
    localOnce = false;
    if (s !== source) keepAt = position;
    source = s;
  }

  /** Same camera, same day (and moment), from this computer's files. */
  function useLocal() {
    pendingAt = askedAt;
    localOnce = true;
    source = 'local';
  }

  function recorderAgain() {
    if (localOnce) source = 'nvr';
    localOnce = false;
  }

  function showOne(k: string) {
    if (k !== active) recorderAgain();
    // A channel of the group on screen enlarges in place: no new search, no reload.
    if (keys.length > 1 && keys.includes(k)) {
      focus = k;
      active = k;
      return;
    }
    keys = [k];
    groupOf = null;
    focus = null;
    active = k;
  }
  function showGroup(unit: string, name: string, all: string[]) {
    const ks = all.slice(0, MAX_GROUP);
    if (!ks.length) return;
    recorderAgain();
    keys = ks;
    groupOf = unit;
    groupName = name;
    focus = null;
    active = ks[0];
    stream = 'sub';
  }

  // Search whenever the channels, the day or the source change.
  $effect(() => {
    const ks = keys;
    const from = start;
    const src = source;
    untrack(() => void stopClip());
    view = { start: from, len: DAY_MS };
    playStart = null;
    pausedAt = null;
    recs = {};
    localFiles = {};
    hasLocal = false;
    events = [];
    tiles = Object.fromEntries(ks.map((k) => [k, blank()]));
    searchError = '';
    if (!ks.length) return;
    let cancelled = false;
    searching = true;
    const wanted = new Set(ks);
    for (const dev of new Set(ks.map((k) => parseKey(k).deviceId))) {
      app
        .core!.listEvents({ deviceId: dev, from: new Date(from).toISOString(), to: new Date(from + DAY_MS).toISOString(), limit: 1000 })
        .then((evs) => {
          if (!cancelled) events = [...events, ...evs.filter((e) => wanted.has(keyOf(e.deviceId, e.channel)))];
        })
        .catch(() => undefined);
    }
    const fromIso = new Date(from).toISOString();
    const toIso = new Date(from + DAY_MS).toISOString();
    const files: Record<string, LocalRecording[]> = {};
    Promise.allSettled(
      ks.map((k) => {
        const tg = parseKey(k);
        // Not on a recorder, but this computer may have recorded it.
        const remote = !!app.lookup(k).device?.remote;
        const fromHub = () => app.core!.searchRecordings({ deviceId: tg.deviceId, channel: tg.channel, from: fromIso, to: toIso, source: 'computer' });
        const lookHere = () =>
          remote ? (hubFiles(app.lookup(k).device) ? fromHub().then((r) => { if (!cancelled && r.length) hasLocal = true; }, () => undefined) : Promise.resolve())
          : app.core!.listLocalRecordings(tg.deviceId, tg.channel, fromIso, toIso).then((fs) => {
            if (!cancelled && fs.length) hasLocal = true;
          }, () => undefined);
        if (src === 'nvr' && unsupported(k)) return lookHere().then(() => [k, [] as Recording[]] as const);
        if (src === 'local' && unsupported(k)) return Promise.resolve([k, [] as Recording[]] as const);
        if (src === 'local' && remote) return fromHub().then((r) => [k, r] as const);
        if (src === 'local') {
          return app.core!.listLocalRecordings(tg.deviceId, tg.channel, fromIso, toIso).then((fs) => {
            files[k] = fs;
            return [k, fs.map((f) => ({ start: f.start, end: f.end, event: f.trigger === 'event' }))] as const;
          });
        }
        return app.core!.searchRecordings({ deviceId: tg.deviceId, channel: tg.channel, from: fromIso, to: toIso }).then(
          async (r) => {
            if (!r.length && ks.length === 1) await lookHere();
            return [k, r] as const;
          },
          async (err) => {
            if (ks.length === 1) await lookHere();
            throw err;
          },
        );
      }),
    )
      .then((results) => {
        if (cancelled) return;
        const next: Record<string, Recording[]> = {};
        let err = '';
        for (const r of results) {
          if (r.status === 'fulfilled') next[r.value[0]] = r.value[1];
          else err ||= errorText(r.reason);
        }
        recs = next;
        localFiles = files;
        const all = Object.values(next).flat();
        if (!all.length && err) searchError = err;
        if (pendingAt !== null && pendingAt >= from && pendingAt < from + DAY_MS) {
          const at = pendingAt;
          pendingAt = null;
          askedAt = at;
          play(at);
          view = clampView({ start: at - 15 * 60e3, len: 30 * 60e3 }, from);
          return;
        }
        pendingAt = null;
        askedAt = null;
        const same = keepAt;
        keepAt = null;
        if (same !== null && same >= from && same < from + DAY_MS && seekTarget([...all].sort((a, b) => Date.parse(a.start) - Date.parse(b.start)), same) !== null) {
          play(same);
          return;
        }
        // Start near the end of what was recorded: the last minutes of the day.
        const last = all.reduce<number>((m, r) => Math.max(m, Date.parse(r.end)), 0);
        if (last) {
          const firstStart = Math.min(...all.map((r) => Date.parse(r.start)));
          play(Math.max(firstStart, last - 5 * 60e3));
        }
      })
      .finally(() => {
        if (!cancelled) searching = false;
      });
    return () => {
      cancelled = true;
    };
  });

  /** A video from the Hub's files stopped: at a gap the rest goes on after it, once no camera on screen plays. */
  function onEnded(k: string) {
    if (tiles[k]) tiles[k].ended = true;
    if (!playStart || keys.some((x) => tiles[x]?.shown && !tiles[x].ended)) return;
    const next = afterStop(allRecordings, Date.parse(playStart), position ?? 0);
    if (next !== null) play(next);
    else togglePause();
  }

  function play(at: number) {
    const s = seekTarget(allRecordings.length ? allRecordings : recordings, at);
    if (s === null) return;
    // The clip holds what was on screen: a seek ends it.
    void stopClip();
    playingSince = 0;
    pausedAt = null;
    for (const k of keys) if (tiles[k]) {
      tiles[k].shown = false;
      tiles[k].ended = false;
      tiles[k].pos = null;
      tiles[k].still = null;
    }
    playStart = new Date(Math.floor(s / 1000) * 1000).toISOString();
  }

  function togglePause() {
    if (playStart) {
      const at = position;
      void stopClip();
      // Keep each camera's last frame on screen, so a pause is for looking closer.
      for (const k of keys) {
        const ts = tiles[k];
        if (ts) ts.still = ts.shown ? (ts.surface?.frameJpeg() ?? null) : null;
      }
      playStart = null;
      pausedAt = at;
    } else if (pausedAt !== null) {
      play(pausedAt);
    }
  }

  /** HD or SD: the replay reopens where it is, not where it started. */
  function setStream(n: StreamKind) {
    if (n === stream) return;
    const at = position;
    stream = n;
    if (playStart && at !== null) play(at);
  }

  function setSpeed(n: number) {
    if (n === speed) return;
    const at = position;
    speed = n;
    if (playStart && at !== null) play(at);
  }

  function skip(ms: number) {
    const from = position ?? start;
    play(from + ms);
  }

  // Tiles: click enlarges in place, double-click returns to the group.
  function onTileClick(k: string) {
    active = k;
    if (group && !focus) focus = k;
  }
  function onTileDouble(k: string) {
    if (focus) focus = null;
    else onTileClick(k);
  }

  // Pointer: click plays from that instant, drag pans a zoomed timeline.
  let drag = $state<{ x: number; start: number; moved: boolean } | null>(null);
  let hover = $state<number | null>(null);
  const tipLeft = (f: number) => `${Math.min(0.97, Math.max(0.03, f)) * 100}%`;
  const recordedAt = (at: number) => recordings.some((r) => at >= Date.parse(r.start) && at < Date.parse(r.end));
  const fraction = (e: MouseEvent, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    return Math.min(1, Math.max(0, (e.clientX - r.left) / r.width));
  };
  function onBarDown(e: PointerEvent) {
    if (e.button !== 0) return;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    drag = { x: e.clientX, start: view.start, moved: false };
  }
  function onBarMove(e: PointerEvent) {
    hover = fraction(e, e.currentTarget as HTMLElement);
    if (!drag) return;
    const dx = e.clientX - drag.x;
    if (Math.abs(dx) > 4) drag.moved = true;
    if (drag.moved && zoomed) {
      const w = (e.currentTarget as HTMLElement).getBoundingClientRect().width;
      view = clampView({ start: drag.start - (dx / w) * view.len, len: view.len }, start);
    }
  }
  function onBarUp(e: PointerEvent) {
    const d = drag;
    drag = null;
    if (!d || d.moved) return;
    const f = fraction(e, e.currentTarget as HTMLElement);
    // A click on an event marker starts a few seconds before the event.
    const hit = near(f, barW)[0];
    play(hit ? hit.at - 3000 : view.start + f * view.len);
  }
  function onBarWheel(e: WheelEvent) {
    const sideways = !held(e) && Math.abs(e.deltaX) > Math.abs(e.deltaY);
    if (!held(e) && !(sideways && zoomed)) return; // the page scrolls
    e.preventDefault();
    const el = e.currentTarget as HTMLElement;
    if (sideways) {
      const w = el.getBoundingClientRect().width;
      view = clampView({ start: view.start + (e.deltaX / w) * view.len, len: view.len }, start);
      return;
    }
    view = zoomView(view, Math.exp(e.deltaY * 0.0025), fraction(e, el), start);
  }
  function zoomBy(factor: number) {
    const pivot = position !== null && position >= view.start && position <= view.start + view.len ? (position - view.start) / view.len : 0.5;
    view = zoomView(view, factor, pivot, start);
  }

  // Follow the play position when it leaves a zoomed window.
  $effect(() => {
    if (position === null || !zoomed || drag) return;
    if (position < view.start || position > view.start + view.len * 0.95) {
      view = clampView({ start: position - view.len * 0.1, len: view.len }, start);
    }
  });

  async function snapshot() {
    const tg = target;
    const data = playStart ? activeTile?.surface?.frameJpeg() : activeTile?.still;
    if (tg && data) await savePicture(tg.deviceId, tg.channel, data);
  }
  async function startClip() {
    if (source === 'local' && !viaHub) return; // already recorded here
    const tr = activeTile?.track;
    if (!tr || clip) return;
    clip = await startClipFor(tr);
  }
  async function stopClip() {
    const c = clip;
    if (!c) return;
    clip = null;
    await stopClipHandle(c);
  }

  // Leaving the page saves a clip that is still recording.
  $effect(() => () => untrack(() => void stopClip()));

  // Events that happen while the page is open appear on the timeline.
  $effect(() => {
    const off = app.core?.onEvent((e) => {
      const k = keyOf(e.deviceId, e.channel);
      if (!untrack(() => keys).includes(k) || Date.parse(e.start) < start || Date.parse(e.start) >= start + DAY_MS) return;
      events = [...events.filter((x) => x.id !== e.id), e];
    });
    return () => off?.();
  });

  function onBarKey(e: KeyboardEvent) {
    // Alt+Left and Cmd+[ are "Back" (TopBar), not a skip.
    if (e.altKey || e.metaKey) return;
    if (e.key === '+' || e.key === '=') return zoomBy(0.5);
    if (e.key === '-') return zoomBy(2);
    const step = e.shiftKey ? 3600e3 : 60e3;
    if (e.key === 'ArrowRight') skip(step);
    else if (e.key === 'ArrowLeft') skip(-step);
    else if (e.key === ' ') togglePause();
    else return;
    e.preventDefault();
  }

  // Filter the camera list by camera or device name (lib/treeFilter.ts).
  let listQuery = $state('');
  const listShown = $derived(filterTree(treeEntries(app.devices, app.groups), listQuery));
  // The sections of Home and Live: recorders, camera groups, and cameras on
  // their own gathered where the first of them was added.
  interface Section {
    unit: string;
    name: string;
    /** Channel numbers mean something on a recorder only. */
    numbered: boolean;
    rows: { d: Device; c: Channel }[];
  }
  const sections = $derived.by(() => {
    const out: Section[] = [];
    let alone: Section | undefined;
    for (const e of listShown) {
      if (e.kind === 'device') out.push({ unit: e.device.id, name: e.device.name, numbered: true, rows: e.channels.map((c) => ({ d: e.device, c })) });
      else if (e.kind === 'group') {
        if (e.cameras.length) out.push({ unit: groupUnitId(e.group.id), name: e.group.name, numbered: false, rows: e.cameras.map((d) => ({ d, c: d.channels[0] })) });
      } else {
        if (!alone) out.push((alone = { unit: 'alone', name: t('Cameras'), numbered: false, rows: [] }));
        alone.rows.push({ d: e.device, c: e.device.channels[0] });
      }
    }
    return out;
  });
  let collapsed = $state<Record<string, boolean>>({});
  const rate = (kbps: number) => (kbps >= 1000 ? `${(kbps / 1000).toFixed(1)} Mb/s` : kbps ? `${kbps} kb/s` : '');
</script>

{#snippet row(d: Device, c: Channel, numbered: boolean)}
  {@const k = keyOf(d.id, c.index)}
  <button class="app-pb__chan" aria-current={(group ? focus === k || (!focus && keys.includes(k)) : keys[0] === k) ? 'true' : undefined} title={c.online ? t('{name}: online', { name: c.name }) : t('{name}: signal lost', { name: c.name })} onclick={() => showOne(k)}>
    <span class="app-pb__dot" class:app-pb__dot--off={!c.online}></span><span class="app-pb__name">{c.name}</span>
    {#if numbered}<span class="app-pb__ch">CH{String(c.index).padStart(2, '0')}</span>{/if}
  </button>
{/snippet}

{#snippet unsupportedNote(k: string)}
  <VideoOff /><span>{t('{name}: playback is not supported yet', { name: app.lookup(k).channel?.name ?? '' })}</span>
{/snippet}

{#snippet playLocal()}
  <button class="vn-btn vn-btn--sm app-pb__uselocal" onclick={() => useLocal()}><Play size={14} />{t('Play the recordings on this computer')}</button>
{/snippet}

<div class="app-pb" class:app-pb--ai={aiOpen} style:--side-col="{side.width}px">
  <aside class="app-pb__list" aria-label={t('Cameras')}>
    <div class="app-pb__col">
    {#if app.devices.length}<TreeFilter bind:value={listQuery} found={listShown.reduce((n, e) => n + entryCount(e), 0)} />{/if}
    <div class="app-pb__cams">
    {#each sections as sec (sec.unit)}
      {@const all = sec.rows.filter(({ d, c }) => c.online && canPick(d)).map(({ d, c }) => keyOf(d.id, c.index))}
      {@const open = !!listQuery.trim() || !collapsed[sec.unit]}
      <div class="app-pb__device">
        <button class="app-pb__fold" aria-expanded={open} onclick={() => (collapsed[sec.unit] = open)}><ChevronDown size={14} /><span>{sec.name}</span></button>
        {#if all.length > 1}
          <button class="app-pb__all" aria-pressed={group && groupOf === sec.unit} onclick={() => showGroup(sec.unit, sec.name, all)} title={t('Play all these cameras together')}><LayoutGrid size={13} />{t('All')}</button>
        {/if}
      </div>
      {#if open}
        {#each sec.rows as { d, c } (keyOf(d.id, c.index))}{@render row(d, c, sec.numbered)}{/each}
      {/if}
    {:else}
      {#if listQuery.trim()}<p class="app-pb__note">{t('No camera or device matches “{query}”.', { query: listQuery.trim() })}</p>{/if}
    {/each}
    </div>
    </div>
    <ColumnResizer />
  </aside>

  <section class="app-pb__main">
    <div class="app-pb__toolbar">
      <span class="app-pb__title">{title}</span>
      {#if focus}<button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={() => (focus = null)}><LayoutGrid size={14} />{t('Back to the group')}</button>{/if}
      <span class="app-spacer"></span>
      <button class="vn-btn vn-btn--sm" class:vn-btn--primary={aiOpen} aria-pressed={aiOpen} onclick={() => (aiOpen = !aiOpen)} title={t('Find people and vehicles in the recordings')}><ScanSearch size={14} />{t('Search with AI')}</button>
      {#if position !== null}<span class="app-pb__clock">{clock(position)}{#if speed > 1}<em> ×{speed}</em>{/if}</span>{/if}
      {#if sourceChoice}
        <div class="vn-seg" role="group" aria-label={t('Recordings from')}>
          <button aria-pressed={source === 'nvr'} onclick={() => pickSource('nvr')} title={t('Recordings kept by the recorder')}>{t('Recorder')}</button>
          <button aria-pressed={source === 'local'} onclick={() => pickSource('local')} title={viaHub ? t('Recordings kept on the computer of the Hub') : t('Recordings kept on this computer')}>{t('This computer')}</button>
        </div>
      {/if}
      {#if source === 'nvr'}
        <div class="vn-seg" role="group" aria-label={t('Stream')}>
          <button aria-pressed={stream === 'main'} onclick={() => setStream('main')} title={t('Main stream, full resolution')}>{t('HD')}</button>
          <button aria-pressed={stream === 'sub'} onclick={() => setStream('sub')} title={t('Sub stream, lower resolution')}>{t('SD')}</button>
        </div>
      {/if}
    </div>

    <div class="app-pb__video" class:app-pb__video--group={group} bind:clientWidth={videoW} bind:clientHeight={videoH}>
      {#if keys.length && (playStart || (pausedAt !== null && keys.some((k) => tiles[k]?.still)))}
        <div class="app-pb__grid" style:width="{cells.width}px" style:height="{cells.height}px" style:grid-template-columns="repeat({cols}, {cells.cellW}px)" style:grid-template-rows="repeat({rows}, {cells.cellH}px)">
          {#each keys as k (k)}
            {@const tg = parseKey(k)}
            {@const ts = tiles[k]}
            {@const ch = app.lookup(k).channel}
            {#if ts}
              <div
                class="vn-tile app-tile app-pb__cell"
                class:app-pb__cell--hidden={!!focus && focus !== k}
                class:vn-tile--selected={group && !focus && active === k}
                class:app-zoom={ts.zoom.on}
                use:zoomable={{ zoom: ts.zoom, free: true }}
                role="button"
                tabindex="0"
                aria-label={ch?.name ?? k}
                onclick={() => onTileClick(k)}
                ondblclick={() => onTileDouble(k)}
                onkeydown={(e) => e.key === 'Enter' && onTileClick(k)}
              >
                {#if !playStart}
                  {#if ts.still}<img class="app-pb__still" style:transform={ts.zoom.css} src="data:image/jpeg;base64,{ts.still}" alt="" />{/if}
                {:else if source === 'local' && !viaHub}
                  {#key playStart}
                    <LocalVideo zoom={ts.zoom} bind:this={ts.surface} files={localFiles[k] ?? []} startAt={playStart} {speed} bind:status={ts.status} bind:shown={ts.shown} bind:position={ts.pos} />
                  {/key}
                {:else if unsupported(k)}
                  <div data-theme="dark" class="vn-tile__state">{@render unsupportedNote(k)}</div>
                {:else}
                  {#key `${playStart}|${stream}|${speed}`}
                    <VideoSurface zoom={ts.zoom} bind:this={ts.surface} deviceId={tg.deviceId} channel={tg.channel} {stream} {speed} playbackStart={playStart} from={source === 'local' ? 'computer' : undefined} onended={() => onEnded(k)} bind:status={ts.status} bind:codec={ts.codec} bind:kbps={ts.kbps} bind:track={ts.track} bind:shown={ts.shown} bind:failed={ts.failed} bind:report={ts.report} bind:fallback={ts.fallback} />
                  {/key}
                {/if}
                {#if playStart && !ts.shown && !ts.failed && !unsupported(k)}
                  <div data-theme="dark" class="vn-tile__state app-tile__state--busy">{#if (recs[k] ?? []).length}<LoadRing label={t('Connecting…')} />{:else}<span>{t('No recordings on this day.')}</span>{/if}</div>
                {/if}
                {#if group || ts.report}
                  <div class="vn-tile__top">{#if group}<span class="vn-chip">{ch?.name}</span>{/if}<span class="app-spacer"></span>{#if ts.report}<CopyReport report={ts.report} />{/if}</div>
                {/if}
                {#if (playStart && ts.shown) || ts.still}
                  <div class="vn-tile__bottom"><span class="vn-chip vn-chip--data">{source === 'local' ? t('This computer') : [stream === 'main' && ts.fallback !== 'sub' ? t('HD') : t('SD'), ts.fallback === 'sub' ? t('No H.265') : ts.fallback === 'converted' ? 'H265c' : ts.fallback === 'repaired' ? 'H264c' : ts.fallback === 'compat' ? t('Compatibility') : '', rate(ts.kbps)].filter(Boolean).join(' · ')}</span><span class="app-spacer"></span><ZoomControl zoom={ts.zoom} /></div>
                {/if}
              </div>
            {/if}
          {/each}
        </div>
        {#if !playStart && pausedAt !== null}
          <button data-theme="dark" class="app-pb__paused" onclick={togglePause} title={t('Play (Space)')}>
            <Pause size={14} /><span>{t('Paused at {time}', { time: clock(pausedAt) })}</span><Play size={14} />
          </button>
        {/if}
      {:else}
        <div data-theme="dark" class="vn-tile__state">
          {#if searching}<LoaderCircle class="app-spin" /><span>{t('Searching recordings…')}</span>
          {:else if keys.length === 1 && unsupported(keys[0])}
            {@render unsupportedNote(keys[0])}
            {#if hasLocal}{@render playLocal()}
            {:else if localAvailable}<small>{t('VNVR cannot read recordings from this device. To watch this camera again later, turn on recording on this computer.')}</small>{/if}
          {:else if searchError}<History /><span>{searchError}</span>{#if hasLocal && keys.length === 1}{@render playLocal()}{/if}
          {:else if !keys.length}<History /><span>{t('Pick a camera on the left.')}</span>
          {:else if !allRecordings.length}<History /><span>{t('No recordings on this day.')}</span>{#if hasLocal && keys.length === 1}{@render playLocal()}{/if}
          {:else if pausedAt !== null}<Pause /><span>{t('Paused at {time}', { time: clock(pausedAt) })}</span>
          {:else}<History /><span>{t('Click the timeline to play.')}</span>{/if}
        </div>
      {/if}
    </div>

    <div class="app-pb__controls">
      <div class="app-pb__controls-side">
        <div class="vn-seg app-pb__tools app-pb__day" role="group" aria-label={t('Day')}>
          <button onclick={() => (date = addDays(date, -1))} aria-label={t('Previous day')} title={t('Previous day')}><ChevronLeft /></button>
          <DayInput value={date} onchange={(d) => (date = d)} />
          <button onclick={() => (date = addDays(date, 1))} disabled={isToday} aria-label={t('Next day')} title={t('Next day')}><ChevronRight /></button>
        </div>
        <span class="app-pb__range">{hhmm(view.start)} – {view.start + view.len >= start + DAY_MS ? '24:00' : hhmm(view.start + view.len)}</span>
      </div>

      <div class="app-pb__transport" role="group" aria-label={t('Playback')}>
        <button onclick={() => skip(-30e3)} disabled={position === null} title={t('Back 30 seconds')} aria-label={t('Back 30 seconds')}><Rewind /></button>
        <button class="app-pb__play" onclick={togglePause} disabled={!playStart && pausedAt === null} title={playStart ? t('Pause (Space)') : t('Play (Space)')} aria-label={playStart ? t('Pause') : t('Play')}>
          {#if playStart}<Pause />{:else}<Play />{/if}
        </button>
        <button onclick={() => skip(30e3)} disabled={position === null} title={t('Forward 30 seconds')} aria-label={t('Forward 30 seconds')}><FastForward /></button>
        <span class="app-pb__sep"></span>
        {#each SPEEDS as n (n)}
          <button class="app-pb__speed" aria-pressed={speed === n} disabled={n > 1 && !speedOk} onclick={() => setSpeed(n)} title={n > 1 && !speedOk ? t('This recorder cannot play faster yet.') : t('Play at {speed}×', { speed: n })}><span>{n}</span><span class="app-pb__x" aria-hidden="true">×</span></button>
        {/each}
        <span class="app-pb__sep"></span>
        <button onclick={snapshot} disabled={playStart ? !activeTile?.shown : !activeTile?.still} title={t('Save picture')} aria-label={t('Save picture')}><Camera /></button>
        {#if clip}
          <button class="app-pb__btn--rec" onclick={stopClip} title={t('Stop recording')} aria-label={t('Stop recording')}><Square /></button>
        {:else}
          <button class="app-pb__btn--record" onclick={startClip} disabled={(source === 'local' && !viaHub) || !activeTile?.track || !activeTile?.shown} title={source === 'local' && !viaHub ? t('Already recorded on this computer') : t('Record from here')} aria-label={t('Record from here')}><Circle /></button>
        {/if}
        {#if clip}<span class="app-pb__rec-chip"><span class="app-pb__rec-dot"></span>{elapsed(now - clip.at)}</span>{/if}
      </div>

      <div class="app-pb__controls-side app-pb__controls-side--end">
        <div class="vn-seg app-pb__tools" role="group" aria-label={t('Zoom')}>
          <button onclick={() => zoomBy(2)} disabled={!zoomed} title={t('Zoom out')} aria-label={t('Zoom out')}><ZoomOut /></button>
          <button onclick={() => zoomBy(0.5)} disabled={view.len <= 5 * 60e3} title={`${t('Zoom in')}. ${t('Hold {key} and scroll on the timeline to zoom', { key: zoomKey })}`} aria-label={t('Zoom in')}><ZoomIn /></button>
          <button onclick={() => (view = { start, len: DAY_MS })} disabled={!zoomed} title={t('Whole day')} aria-label={t('Whole day')}><Maximize /></button>
        </div>
      </div>
    </div>

    <div class="app-pb__timeline">
      <div class="app-pb__track">
      {#if position !== null && position >= view.start && position < view.start + view.len}
        <span class="app-pb__tip app-pb__tip--play" style:left={tipLeft((position - view.start) / view.len)}>{clock(position)}</span>
      {/if}
      {#if hover !== null && !drag?.moved}
        {@const at = view.start + hover * view.len}
        {@const hits = near(hover, barW)}
        <span class="app-pb__tip app-pb__tip--hover" class:app-pb__tip--pic={hits.length > 0 && !!hits[0].e.snapshot} style:left={tipLeft(hover)}>
          {#if hits.length && hits[0].e.snapshot}<EventPicture event={hits[0].e} size="md" />{/if}
          {#if hits.length}<span>{clock(hits[0].at)}<em>{kindLabel(hits[0].e.kind)}{hits.length > 1 ? ` +${hits.length - 1}` : ''}</em></span>
          {:else}{clock(at)}{#if !recordedAt(at)}<em>{t('No recording')}</em>{/if}{/if}
        </span>
      {/if}
      <div
        bind:clientWidth={barW}
        class="app-pb__bar"
        class:app-pb__bar--zoomed={zoomed}
        role="slider"
        tabindex="0"
        aria-label={t('Timeline')}
        aria-valuemin={0}
        aria-valuemax={24 * 60}
        aria-valuenow={position !== null ? Math.round((position - start) / 60e3) : 0}
        aria-valuetext={position !== null ? clock(position) : ''}
        onpointerdown={onBarDown}
        onpointermove={onBarMove}
        onpointerup={onBarUp}
        onpointercancel={() => (drag = null)}
        onpointerleave={() => (hover = null)}
        onwheel={onBarWheel}
        onkeydown={onBarKey}
      >
        {#each bars as b, i (i)}
          <span class="app-pb__rec" class:app-pb__rec--event={b.event} style:left="{b.left * 100}%" style:width="max({b.width * 100}%, 2px)"></span>
        {/each}
        {#if isToday && now < view.start + view.len}<span class="app-pb__future" style:left="{Math.max(0, (now - view.start) / view.len) * 100}%"></span>{/if}
        {#if position !== null && position >= view.start && position < view.start + view.len}
          <span class="app-pb__cursor" style:left="{((position - view.start) / view.len) * 100}%"></span>
        {/if}
        {#each aiMarks as m (m.id)}
          <span class="app-pb__ai app-pb__ai--{m.kind}" style:left="{((m.at - view.start) / view.len) * 100}%"></span>
        {/each}
        {#each marks2 as m (m.e.id)}
          <span class="app-pb__ev app-pb__ev--{KIND_TONE[m.e.kind] || 'plain'}" style:left="{((m.at - view.start) / view.len) * 100}%"></span>
        {/each}
        {#if hover !== null}<span class="app-pb__hover" style:left="{hover * 100}%"></span>{/if}
      </div>
      </div>
      <div class="app-pb__hours" aria-hidden="true">
        {#each marks as m (m)}{@const f = (m - view.start) / view.len}<span style:left="{f * 100}%" class:app-pb__tick--first={f < 0.02} class:app-pb__tick--last={f > 0.98}>{m - start >= DAY_MS ? '24:00' : hhmm(m)}</span>{/each}
      </div>
      <div class="app-pb__legend">
        <span><i class="app-pb__rec-key"></i>{t('Recording')}</span>
        <span><i class="app-pb__rec-key app-pb__rec-key--event"></i>{t('Event recording')}</span>
        <span><i class="app-pb__ev-key"></i>{t('Event marker')}</span>
        {#if aiResults.length}<span><i class="app-pb__ai-key"></i>{t('Found by AI search')}</span>{/if}
      </div>
    </div>
  </section>
  {#if aiOpen}
    <AISearchPanel {keys} day={start} {view} onjump={jumpTo} onclose={() => (aiOpen = false)} bind:results={aiResults} />
  {/if}
</div>
