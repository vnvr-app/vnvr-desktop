<script lang="ts">
  // AI video lab: give VNVR AI a video file or a stream
  // URL and see what it detects, tracks and counts, with the same detector and
  // settings shape as a camera. Nothing here is saved with the cameras: the
  // core keeps the video and the result in a temp folder for this session.
  // Flow: pick → (record / prepare) → settings on the first frame → analyse →
  // result player with boxes and lines, totals, objects the user marks right
  // or wrong, and exports (ground truth, CSV, JSON).
  import { untrack } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText, providerLabel } from '../lib/ai-text.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { sensitivityLabel } from '../lib/alert-text.ts';
  import { AI_KINDS, kindChoices, lineArrow, linesOf } from '../lib/zones.ts';
  import {
    boxPx, contain, exportBase, fmtTime, fpsFor, frameAt, groundTruth, isStreamUrl, isVideoPath, labDefaults, lineCountsAt,
    markSummary, marksKey, objectsCsv, recentCrossing, resultJson, sameKind, totalsCsv, totalsRows,
    LAB_DEFAULT_URL_SECONDS, LAB_MAX_SECONDS, LAB_VIDEO_EXT, type LabMark, type LabMarks,
  } from '../lib/lab.ts';
  import { isTauri, revealPath } from '../core/tauri.ts';
  import type { AILabFrame, AILabObject, AILabResult, AILabSettings, AILabStatus, AISensitivity, ObjectDir, Zone } from '../core/index.ts';
  import Dialog from './Dialog.svelte';

  // The same lab serves two tabs of the AI page: Local video (files) and
  // Remote (RTSP/HLS streams and links). One analysis is open at a time.
  interface Props {
    source: 'local' | 'remote';
    /** Shows the other tab, where the open analysis belongs. */
    onswitch?: (to: 'local' | 'remote') => void;
  }
  let { source, onswitch }: Props = $props();
  import ZoneEditor from './ZoneEditor.svelte';
  import FlaskConical from '@lucide/svelte/icons/flask-conical';
  import Video from '@lucide/svelte/icons/video';
  import Upload from '@lucide/svelte/icons/upload';
  import Link from '@lucide/svelte/icons/link';
  import Play from '@lucide/svelte/icons/play';
  import Square from '@lucide/svelte/icons/square';
  import X from '@lucide/svelte/icons/x';
  import Download from '@lucide/svelte/icons/download';
  import Check from '@lucide/svelte/icons/check';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import FolderOpen from '@lucide/svelte/icons/folder-open';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import Trash from '@lucide/svelte/icons/trash-2';
  import ListChecks from '@lucide/svelte/icons/list-checks';


  const desktop = isTauri();
  const SENS: AISensitivity[] = ['low', 'medium', 'high'];
  const FPS = [1, 2, 3, 5, 8, 10, 12, 15];
  const URL_SECONDS = [15, 30, 60, 120, 300, 600];
  const DIRS: ObjectDir[] = ['in', 'out', 'pass'];

  let job = $state<AILabStatus | null>(null);
  let picture = $state('');
  let videoUrl = $state('');
  let settings = $state<AILabSettings>(labDefaults());
  let fpsChosen = $state(false);
  let classes = $state<string[]>([...AI_KINDS]);
  let result = $state<AILabResult | null>(null);
  let frames = $state<AILabFrame[]>([]);
  let editing = $state(false);
  let error = $state('');
  let busy = $state(false);
  let restored = $state(false);
  let modal = $state<'cancel' | 'new' | 'close' | 'rerun' | null>(null);

  // ---- Picking ----

  let path = $state('');
  let url = $state('');
  let urlSeconds = $state(LAB_DEFAULT_URL_SECONDS);
  let startSec = $state(0);
  let over = $state(false);
  let fileInput = $state<HTMLInputElement>();

  const phase = $derived.by(() => {
    if (!job || job.state === 'cancelled') return 'pick';
    if (job.state === 'capturing' || job.state === 'preparing') return 'opening';
    if (job.state === 'analysing') return 'analysing';
    if (job.state === 'done' && result && !editing) return 'result';
    if (job.state === 'failed' && !job.ready) return 'failed';
    return 'settings';
  });

  async function open(p: { path?: string; url?: string }) {
    const core = app.core;
    if (!core || busy) return;
    error = '';
    if (p.path && !isVideoPath(p.path)) {
      error = t('VNVR reads these videos: {list}.', { list: LAB_VIDEO_EXT.join(', ') });
      return;
    }
    if (p.url && !isStreamUrl(p.url)) {
      error = t('Use an rtsp://, rtsps://, http:// or https:// address.');
      return;
    }
    busy = true;
    try {
      const params = p.path ? { path: p.path.trim(), startSec: startSec > 0 ? startSec : undefined } : { url: p.url!.trim(), seconds: urlSeconds };
      reset();
      job = await core.labOpen(params);
      if (job.ready) await loadPreview();
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function choose() {
    if (desktop) {
      const { invoke } = await import('@tauri-apps/api/core');
      const p = await invoke<string | null>('pick_video', { title: t('Choose a video') }).catch(() => null);
      if (p) {
        path = p;
        await open({ path: p });
      }
    } else fileInput?.click();
  }

  // The browser preview cannot read a picked file's path: it opens the mock's /mock/<name>.
  function picked(e: Event) {
    const f = (e.currentTarget as HTMLInputElement).files?.[0];
    if (!f) return;
    path = `/mock/${f.name}`;
    void open({ path });
    (e.currentTarget as HTMLInputElement).value = '';
  }

  // Tauri delivers dropped files as paths (the webview never sees their content).
  $effect(() => {
    if (!desktop || phase !== 'pick') return;
    let gone = false;
    let unlisten: (() => void) | undefined;
    import('@tauri-apps/api/webview')
      .then(({ getCurrentWebview }) =>
        getCurrentWebview().onDragDropEvent((ev) => {
          const p = ev.payload;
          if (p.type === 'enter' || p.type === 'over') over = true;
          else if (p.type === 'leave') over = false;
          else if (p.type === 'drop') {
            over = false;
            if (p.paths[0]) {
              path = p.paths[0];
              void open({ path });
            }
          }
        }),
      )
      .then((u) => {
        if (gone) u();
        else unlisten = u;
      })
      .catch(() => {});
    return () => {
      gone = true;
      unlisten?.();
    };
  });

  function dropBrowser(e: DragEvent) {
    e.preventDefault();
    over = false;
    if (desktop) return;
    const f = e.dataTransfer?.files?.[0];
    if (f) {
      path = `/mock/${f.name}`;
      void open({ path });
    }
  }

  // ---- Job ----

  function reset() {
    job = null;
    picture = '';
    videoUrl = '';
    result = null;
    frames = [];
    editing = false;
    marks = {};
    selected = 0;
    thumbs = {};
    saved = null;
  }

  async function loadPreview() {
    const core = app.core;
    if (!core || !job) return;
    try {
      const p = await core.labPreview(job.id);
      picture = `data:${p.mime};base64,${p.data}`;
      videoUrl = p.videoUrl;
    } catch (e) {
      error = aiErrorText(e);
    }
  }

  async function loadResult() {
    const core = app.core;
    if (!core || !job) return;
    try {
      const [r, f] = await Promise.all([core.labResult(job.id), core.labFrames(job.id)]);
      result = r;
      frames = f;
      settings = structuredClone(r.settings);
      fpsChosen = true;
      editing = false;
      marks = readMarks(r.id, job.runs);
    } catch (e) {
      error = aiErrorText(e);
    }
  }

  function onStatus(s: AILabStatus) {
    const was = job?.state;
    job = s;
    if (s.state === was) return;
    if (s.ready && !picture) void loadPreview();
    if (s.state === 'done') void loadResult();
    if (s.state === 'failed' && s.error) error = s.error;
  }

  async function restore() {
    const core = app.core;
    if (!core) return;
    core.aiStatus().then((st) => (classes = kindChoices(st.detector.classes?.length ? st.detector.classes : [...AI_KINDS])), () => {});
    try {
      const jobs = (await core.labList()).filter((j) => j.state !== 'cancelled').sort((a, b) => b.created.localeCompare(a.created));
      if (jobs[0]) {
        job = jobs[0];
        if (job.ready) await loadPreview();
        if (job.state === 'done') await loadResult();
      }
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      restored = true;
    }
  }

  $effect(() => {
    const core = app.core;
    if (!core) return;
    untrack(() => void restore());
    const off = core.onLabProgress((s) => {
      if (job && s.id === job.id) onStatus(s);
    });
    // A fallback while busy, in case a notification is missed.
    const id = setInterval(() => {
      if (job && (phase === 'opening' || phase === 'analysing')) core.labStatus(job.id).then(onStatus, () => {});
    }, 2000);
    return () => {
      off();
      clearInterval(id);
    };
  });

  function setKind(k: string, on: boolean) {
    const all = settings.kinds.length ? settings.kinds : [...classes];
    const next = on ? [...new Set([...all, k])] : all.filter((x) => x !== k);
    if (!next.length) return; // an empty list means every kind to the core
    settings.kinds = next.length === classes.length ? [] : next;
  }
  const kindOn = (k: string) => !settings.kinds.length || settings.kinds.includes(k);

  function setZones(z: Zone[]) {
    settings.zones = z;
    settings.fps = fpsFor(z, settings.fps, fpsChosen);
  }

  const lineCount = $derived(linesOf(settings.zones).length);
  const estFrames = $derived(Math.round((job?.info?.duration ?? 0) * settings.fps));

  function askRun() {
    if (result && markCount > 0) modal = 'rerun';
    else void run();
  }

  async function run() {
    const core = app.core;
    if (!core || !job) return;
    modal = null;
    busy = true;
    error = '';
    try {
      job = await core.labStart(job.id, $state.snapshot(settings));
      result = null;
      frames = [];
      marks = {};
      thumbs = {};
      editing = false;
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function stopRun() {
    if (!app.core || !job) return;
    try {
      await app.core.labStop(job.id);
      job = await app.core.labStatus(job.id);
    } catch (e) {
      error = aiErrorText(e);
    }
  }

  /** Cancel while opening: stops and deletes what was recorded. */
  async function cancelOpen() {
    modal = null;
    if (!app.core || !job) return;
    try {
      await app.core.labCancel(job.id);
      await app.core.labClose(job.id);
    } catch {
      /* already gone */
    }
    reset();
  }

  /** Deletes the video, the result and the marks, then back to the picker. */
  async function closeJob() {
    modal = null;
    const core = app.core;
    if (!core || !job) return;
    const id = job.id;
    try {
      await core.labClose(id);
    } catch {
      /* already gone */
    }
    for (let r = 1; r <= job.runs; r++) localStorage.removeItem(marksKey(id, r));
    reset();
  }

  // ---- Result: marks ----

  let marks = $state<LabMarks>({});
  const markCount = $derived(markSummary(marks).marked);
  const summary = $derived(markSummary(marks));

  function readMarks(id: string, run: number): LabMarks {
    try {
      return JSON.parse(localStorage.getItem(marksKey(id, run)) ?? '{}') as LabMarks;
    } catch {
      return {};
    }
  }

  function mark(o: AILabObject, m: Partial<LabMark>) {
    const next: LabMark = { ...marks[o.id], ...m };
    if (next.classOk !== false) delete next.trueClass;
    if (next.dirOk !== false) delete next.trueDir;
    marks = { ...marks, [o.id]: next };
    if (result && job) localStorage.setItem(marksKey(result.id, job.runs), JSON.stringify(marks));
  }

  // ---- Result: player ----

  let video = $state<HTMLVideoElement>();
  let canvas = $state<HTMLCanvasElement>();
  let showBoxes = $state(true);
  let showLabels = $state(true);
  let showLines = $state(true);
  let now = $state(0);
  let selected = $state(0);

  const byId = $derived(new Map((result?.objects ?? []).map((o) => [o.id, o])));
  const resultLines = $derived(result ? linesOf(result.settings.zones) : []);
  const lineName = (z: Zone, i: number) => z.name || t('Line {n}', { n: i + 1 });

  const PALETTE: Record<string, string> = { person: '#22c55e', car: '#3b82f6', motorbike: '#f59e0b', motorcycle: '#f59e0b', bus: '#a855f7', truck: '#ef4444', bicycle: '#06b6d4' };
  const colorOf = (c: string) => PALETTE[c] ?? '#e5e7eb';

  function cssVar(name: string, fallback: string): string {
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback;
  }

  function draw() {
    const v = video;
    const cv = canvas;
    if (!v || !cv || !result) return;
    const dpr = window.devicePixelRatio || 1;
    const cw = cv.clientWidth;
    const ch = cv.clientHeight;
    if (cv.width !== Math.round(cw * dpr) || cv.height !== Math.round(ch * dpr)) {
      cv.width = Math.round(cw * dpr);
      cv.height = Math.round(ch * dpr);
    }
    const g = cv.getContext('2d');
    if (!g) return;
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
    g.clearRect(0, 0, cw, ch);
    const vw = v.videoWidth || result.info.width || 16;
    const vh = v.videoHeight || result.info.height || 9;
    const r = contain(vw, vh, cw, ch);
    const tm = v.currentTime;
    const f = frameAt(frames, tm, Math.max(0.25, 1.5 / (result.settings.fps || 5)));
    g.font = '600 12px system-ui, sans-serif';
    g.textBaseline = 'top';

    if (f && showBoxes) {
      for (const k of f.k) {
        const o = byId.get(k.i);
        const cls = o?.class ?? k.c;
        const p = boxPx(k, r.w, r.h);
        const x = r.x + p.x;
        const y = r.y + p.y;
        const col = colorOf(cls);
        g.strokeStyle = col;
        g.lineWidth = k.i === selected ? 4 : 2;
        g.setLineDash(k.l ? [5, 4] : []);
        g.strokeRect(x, y, p.w, p.h);
        g.setLineDash([]);
        if (showLabels) {
          const text = `#${k.i} ${classLabel(cls)} ${k.s.toFixed(2)}`;
          const w = g.measureText(text).width + 8;
          const ty = y - 18 < r.y ? y : y - 18;
          g.fillStyle = col;
          g.fillRect(x, ty, w, 18);
          g.fillStyle = '#000';
          g.fillText(text, x + 4, ty + 3);
        }
      }
    }
    if (showLines) {
      const countC = cssVar('--line-count', '#e24d8b');
      const inC = cssVar('--chart-in', '#338ced');
      const outC = cssVar('--chart-out', '#e76624');
      resultLines.forEach((z, i) => {
        const [a, b] = z.points;
        const flash = recentCrossing(result!.objects, z.id, tm);
        g.strokeStyle = flash === 'in' ? inC : flash === 'out' ? outC : countC;
        g.lineWidth = flash ? 5 : 3;
        g.beginPath();
        g.moveTo(r.x + a.x * r.w, r.y + a.y * r.h);
        g.lineTo(r.x + b.x * r.w, r.y + b.y * r.h);
        g.stroke();
        const arr = lineArrow(z, vw / vh, 0.05);
        const fx = r.x + arr.from.x * r.w;
        const fy = r.y + arr.from.y * r.h;
        const tx = r.x + arr.to.x * r.w;
        const ty = r.y + arr.to.y * r.h;
        g.strokeStyle = countC;
        g.lineWidth = 2;
        g.beginPath();
        g.moveTo(fx, fy);
        g.lineTo(tx, ty);
        const ang = Math.atan2(ty - fy, tx - fx);
        g.lineTo(tx - 8 * Math.cos(ang - 0.5), ty - 8 * Math.sin(ang - 0.5));
        g.moveTo(tx, ty);
        g.lineTo(tx - 8 * Math.cos(ang + 0.5), ty - 8 * Math.sin(ang + 0.5));
        g.stroke();
        const c = lineCountsAt(result!.objects, z.id, tm);
        const label = `${lineName(z, i)} · ${t('In')} ${c.in} · ${t('Out')} ${c.out}`;
        const lx = Math.min(r.x + r.w - g.measureText(label).width - 10, Math.max(r.x + 4, r.x + a.x * r.w));
        const ly = Math.max(r.y + 4, r.y + Math.min(a.y, b.y) * r.h - 24);
        g.fillStyle = 'rgb(0 0 0 / .65)';
        g.fillRect(lx, ly, g.measureText(label).width + 10, 20);
        g.fillStyle = '#fff';
        g.fillText(label, lx + 5, ly + 4);
        g.fillStyle = countC;
        g.fillText(t('In'), tx + 4, ty - 6);
      });
    }

    if (f?.m) {
      const text = t('Camera moved: counting paused');
      g.fillStyle = 'rgb(0 0 0 / .7)';
      g.fillRect(r.x + 8, r.y + 8, g.measureText(text).width + 12, 22);
      g.fillStyle = '#fbbf24';
      g.fillText(text, r.x + 14, r.y + 13);
    }
  }

  $effect(() => {
    if (phase !== 'result') return;
    let raf = 0;
    const loop = () => {
      draw();
      if (video) now = video.currentTime;
      raf = requestAnimationFrame(loop);
    };
    raf = requestAnimationFrame(loop);
    return () => cancelAnimationFrame(raf);
  });

  function seek(o: AILabObject) {
    selected = o.id;
    if (!video) return;
    video.pause();
    video.currentTime = Math.max(0, o.start);
  }

  // ---- Result: tables and list ----

  const totals = $derived(result ? totalsRows(result.totals) : null);
  let classFilter = $state('');
  let dirFilter = $state<ObjectDir | ''>('');
  const objClasses = $derived([...new Set((result?.objects ?? []).map((o) => o.class))].sort());
  const shownObjects = $derived((result?.objects ?? []).filter((o) => (!classFilter || sameKind(o.class, classFilter)) && (!dirFilter || o.dir === dirFilter)));
  const dirLabel = (d: ObjectDir) => (d === 'in' ? t('In') : d === 'out' ? t('Out') : t('Passed'));

  let thumbs = $state<Record<number, string>>({});
  function thumb(node: HTMLElement, o: AILabObject) {
    const io = new IntersectionObserver((es) => {
      if (!es.some((e) => e.isIntersecting) || thumbs[o.id] !== undefined || !app.core || !job || !o.pictures) return;
      io.disconnect();
      thumbs[o.id] = '';
      app.core.labPicture(job.id, o.id, o.pictures > 1 ? 1 : 0).then(
        (s) => (thumbs[o.id] = `data:${s.mime};base64,${s.data}`),
        () => {},
      );
    });
    io.observe(node);
    return { destroy: () => io.disconnect() };
  }

  // ---- Exports ----

  let saved = $state<{ path: string } | null>(null);

  async function save(kind: 'truth' | 'objects' | 'totals' | 'json') {
    const core = app.core;
    if (!core || !result) return;
    const base = exportBase(result.source);
    const [name, text, mime] =
      kind === 'truth'
        ? [`${base}-ground-truth.json`, JSON.stringify(groundTruth(result, marks), null, 2), 'application/json']
        : kind === 'objects'
          ? [`${base}-objects.csv`, objectsCsv(result, marks), 'text/csv']
          : kind === 'totals'
            ? [`${base}-totals.csv`, totalsCsv(result), 'text/csv']
            : [`${base}.json`, resultJson(result, frames), 'application/json'];
    error = '';
    try {
      if (desktop) {
        saved = { path: await core.labSave(name, text) };
      } else {
        const a = document.createElement('a');
        a.href = URL.createObjectURL(new Blob([text], { type: mime }));
        a.download = name;
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href), 1000);
        saved = { path: name };
      }
    } catch (e) {
      error = aiErrorText(e);
    }
  }

  const ms = (n: number | undefined) => (n === undefined ? '—' : `${n.toFixed(n < 10 ? 1 : 0)} ms`);
  const sourceKind = $derived(job?.isUrl ? t('the recording') : t('the copy of the video'));
</script>

<div class="lab">
    {#if job && phase !== 'pick' && (job.isUrl ? 'remote' : 'local') !== source}
      {@const other = job.isUrl ? 'remote' : 'local'}
      <div class="vn-banner" role="status"><FlaskConical />
        <div>{other === 'remote' ? t('A stream is open for analysis: {source}. One analysis is open at a time.', { source: job.source }) : t('A video file is open for analysis: {source}. One analysis is open at a time.', { source: job.source })}</div>
        <button class="vn-btn vn-btn--soft" onclick={() => onswitch?.(other)}>{other === 'remote' ? t('Go to Remote') : t('Go to Local video')}</button>
      </div>
    {:else}
    {#if job && phase !== 'pick'}<div class="lab-head"><FlaskConical /><span class="lab-source vn-mono">{job.source}</span></div>{/if}

    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div>
        <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Close')} onclick={() => (error = '')}><X /></button></div>{/if}

    {#if !restored}
      <div class="lab-wait" role="status"><LoaderCircle class="app-spin" />{t('Loading…')}</div>
    {:else if phase === 'pick'}
      <p class="lab-intro">{source === 'remote'
        ? t('Run VNVR AI on a camera stream (RTSP), an HLS playlist or a link to a video, without adding the camera. VNVR records a clip, then shows what it detects, tracks, counts and which plates it reads. The same detector and settings as your cameras are used; nothing is saved with them.')
        : t('Run VNVR AI on a video file, for example footage exported from another system or recorded on a phone, and see what it detects, tracks, counts and which plates it reads. The same detector and settings as your cameras are used; nothing is saved with them, and the video stays on this computer.')}</p>
      <div class="lab-pick">
        {#if source === 'local'}
        <div
          class="lab-drop"
          class:lab-drop--over={over}
          role="region"
          aria-label={t('Video file')}
          ondragover={(e) => {
            e.preventDefault();
            over = true;
          }}
          ondragleave={() => (over = false)}
          ondrop={dropBrowser}
        >
          <Video class="lab-drop__ico" />
          <b>{t('Drop a video here')}</b>
          <span class="lab-muted">{LAB_VIDEO_EXT.slice(0, 6).join(', ')}… · {t('H.264, H.265 or AV1 · up to {min} minutes analysed', { min: LAB_MAX_SECONDS / 60 })}</span>
          <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void choose()}><Upload />{t('Choose a video…')}</button>
          <input bind:this={fileInput} type="file" hidden accept={LAB_VIDEO_EXT.map((e) => `.${e}`).join(',')} onchange={picked} />
          <div class="lab-row">
            <input class="vn-input vn-input--mono" placeholder={t('or type the full path of a video')} bind:value={path} onkeydown={(e) => e.key === 'Enter' && void open({ path })} />
            <label class="lab-inline">{t('Start at')} <input class="vn-input lab-num" type="number" min="0" step="1" bind:value={startSec} /> s</label>
            <button class="vn-btn" disabled={busy || !path.trim()} onclick={() => void open({ path })}>{t('Open')}</button>
          </div>
        </div>
        {:else}
        <div class="lab-url vn-card">
          <div class="lab-url__head"><Link /><b>{t('Stream or link')}</b></div>
          <span class="lab-muted">{t('An RTSP camera stream, an HLS playlist (.m3u8) or a link to a video file. VNVR records it first, then analyses the recording.')}</span>
          <input class="vn-input vn-input--mono" placeholder="rtsp://… · https://…/index.m3u8" bind:value={url} onkeydown={(e) => e.key === 'Enter' && void open({ url })} />
          <div class="lab-row">
            <label class="lab-inline">{t('Record')}
              <select class="vn-input" bind:value={urlSeconds}>
                {#each URL_SECONDS as s (s)}<option value={s}>{s < 60 ? t('{n} s', { n: s }) : t('{n} min', { n: s / 60 })}</option>{/each}
              </select>
            </label>
            <button class="vn-btn vn-btn--primary" disabled={busy || !url.trim()} onclick={() => void open({ url })}>{t('Record and open')}</button>
          </div>
          <span class="lab-muted">{t('Encrypted HLS is not supported. The address is not saved.')}</span>
        </div>
        {/if}
      </div>
    {:else if phase === 'opening' && job}
      <section class="vn-card lab-progress" aria-live="polite">
        <b>{job.state === 'capturing' ? t('Recording {source}…', { source: job.source }) : t('Preparing {source}…', { source: job.source })}</b>
        <progress max="1" value={job.progress}></progress>
        <span class="lab-muted">{Math.round(job.progress * 100)}%</span>
        <div><button class="vn-btn" onclick={() => (modal = 'cancel')}><X />{t('Cancel')}</button></div>
      </section>
    {:else if phase === 'failed' && job}
      <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div><b>{t('Could not open {source}.', { source: job.source })}</b> {job.error ?? ''}</div></div>
      <div><button class="vn-btn vn-btn--primary" onclick={() => void closeJob()}><RotateCcw />{t('Choose another video')}</button></div>
    {:else if phase === 'settings' && job}
      {#if job.state === 'failed' && job.error}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div><b>{t('The analysis failed.')}</b> {job.error}</div></div>
      {/if}
      <div class="lab-settings">
        <section class="lab-col">
          <span class="lab-label">{t('Zones and counting lines')}</span>
          <ZoneEditor zones={settings.zones} {picture} onchange={setZones} />
          <span class="lab-muted">{t('Draw a counting line to count what crosses it; the arrow shows which way is "In". Zones limit detection to their area.')}</span>
        </section>
        <section class="lab-col lab-side">
          {#if job.info}
            <dl class="lab-facts">
              <div class="vn-kv"><dt>{t('Length')}</dt><dd>{fmtTime(job.info.duration)}</dd></div>
              <div class="vn-kv"><dt>{t('Size')}</dt><dd>{job.info.width ?? '?'}×{job.info.height ?? '?'}</dd></div>
              <div class="vn-kv"><dt>{t('Codec')}</dt><dd>{job.info.codec?.toUpperCase() ?? '—'}</dd></div>
            </dl>
          {/if}
          <fieldset class="lab-set">
            <legend>{t('Detect')}</legend>
            <div class="lab-checks">
              {#each classes as k (k)}
                <label class="lab-check"><input type="checkbox" checked={kindOn(k)} disabled={kindOn(k) && settings.kinds.length === 1} onchange={(e) => setKind(k, e.currentTarget.checked)} />{classLabel(k)}</label>
              {/each}
            </div>
          </fieldset>
          <div class="lab-set">
            <span class="lab-label" id="lab-sens">{t('Sensitivity')}</span>
            <div class="vn-seg" role="group" aria-labelledby="lab-sens">
              {#each SENS as s (s)}<button type="button" aria-pressed={settings.sensitivity === s} onclick={() => (settings.sensitivity = s)}>{sensitivityLabel(s)}</button>{/each}
            </div>
          </div>
          <div class="lab-set">
            <label class="lab-label" for="lab-fps">{t('Frames analysed per second')}</label>
            <select
              id="lab-fps"
              class="vn-input"
              value={settings.fps}
              onchange={(e) => {
                settings.fps = Number(e.currentTarget.value);
                fpsChosen = true;
              }}
            >
              {#each FPS as f (f)}<option value={f}>{f}</option>{/each}
            </select>
            <span class="lab-muted">
              {lineCount ? t('Counting lines need about 10 per second so fast vehicles are not missed.') : t('5 per second is enough to see what is there; cameras use the same rate.')}
            </span>
          </div>
          <p class="lab-muted">{t('{count, plural, one {# frame} other {# frames}} will be analysed.', { count: estFrames })}</p>
          <div class="lab-row">
            <button class="vn-btn vn-btn--primary" disabled={busy || !job.ready} onclick={askRun}><Play />{result ? t('Run again') : t('Run analysis')}</button>
            {#if result}<button class="vn-btn" onclick={() => (editing = false)}>{t('Back to the result')}</button>{/if}
            <button class="vn-btn vn-btn--ghost" onclick={() => (modal = 'new')}><RotateCcw />{t('Choose another video')}</button>
          </div>
        </section>
      </div>
    {:else if phase === 'analysing' && job}
      <section class="vn-card lab-progress" aria-live="polite">
        <b>{t('Analysing {source}…', { source: job.source })}</b>
        <progress max="1" value={job.progress}></progress>
        <span class="lab-muted">
          {Math.round(job.progress * 100)}% · {t('{count, plural, one {# frame} other {# frames}}', { count: job.frames })} · {t('{count, plural, one {# object} other {# objects}}', { count: job.objects })}{job.detectMs ? ` · ${ms(job.detectMs)}` : ''}
        </span>
        <div><button class="vn-btn" onclick={() => void stopRun()}><Square />{t('Stop')}</button></div>
      </section>
    {:else if phase === 'result' && job && result}
      <div class="lab-bar">
        <button class="vn-btn" onclick={() => (editing = true)}><SlidersHorizontal />{t('Change settings')}</button>
        <div class="lab-bar__exports">
          <button class="vn-btn" onclick={() => void save('truth')}><ListChecks />{t('Ground truth (JSON)')}</button>
          <button class="vn-btn" onclick={() => void save('objects')}><Download />{t('Objects (CSV)')}</button>
          <button class="vn-btn" onclick={() => void save('totals')}><Download />{t('Totals (CSV)')}</button>
          <button class="vn-btn" onclick={() => void save('json')}><Download />{t('Result (JSON)')}</button>
        </div>
        <button class="vn-btn vn-btn--ghost" onclick={() => (modal = 'new')}><RotateCcw />{t('Another video')}</button>
        <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Delete')} title={t('Delete')} onclick={() => (modal = 'close')}><Trash /></button>
      </div>
      {#if saved}
        <div class="vn-banner" role="status"><Check /><div>{t('Saved: {path}', { path: saved.path })}</div>
          {#if desktop}<button class="vn-btn vn-btn--soft" onclick={() => void revealPath(saved!.path)}><FolderOpen />{t('Show in folder')}</button>{/if}
          <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Close')} onclick={() => (saved = null)}><X /></button></div>
      {/if}

      <div class="lab-result">
        <section class="lab-player">
          <div class="vn-stage lab-stage">
            <!-- svelte-ignore a11y_media_has_caption -->
            <video bind:this={video} src={result.videoUrl || videoUrl} controls muted playsinline preload="auto"></video>
            <canvas bind:this={canvas} aria-hidden="true"></canvas>
          </div>
          <div class="lab-toggles">
            <label class="lab-check"><input type="checkbox" bind:checked={showBoxes} />{t('Boxes')}</label>
            <label class="lab-check"><input type="checkbox" bind:checked={showLabels} disabled={!showBoxes} />{t('Labels')}</label>
            {#if resultLines.length}<label class="lab-check"><input type="checkbox" bind:checked={showLines} />{t('Counting lines')}</label>{/if}
            <span class="lab-muted vn-mono">{fmtTime(now)} / {fmtTime(result.info.duration)}</span>
          </div>

          <div class="lab-cards">
            <section class="vn-card">
              <h3 class="vn-card__title">{t('Totals')}</h3>
              {#if totals && totals.rows.length}
                <table class="lab-table">
                  <thead><tr><th>{t('Class')}</th><th class="lab-in">{t('In')}</th><th class="lab-out">{t('Out')}</th><th>{t('Passed')}</th><th>{t('Total')}</th></tr></thead>
                  <tbody>
                    {#each totals.rows as r (r.cls)}
                      <tr><td>{classLabel(r.cls)}</td><td class="lab-in">{r.in}</td><td class="lab-out">{r.out}</td><td>{r.pass}</td><td><b>{r.total}</b></td></tr>
                    {/each}
                  </tbody>
                  <tfoot><tr><td>{t('All')}</td><td class="lab-in">{totals.sum.in}</td><td class="lab-out">{totals.sum.out}</td><td>{totals.sum.pass}</td><td><b>{totals.sum.total}</b></td></tr></tfoot>
                </table>
                <p class="lab-muted">{t('"In" and "Out": crossed a counting line that way. "Passed": seen but crossed no line.')}</p>
              {:else}
                <p class="lab-muted">{t('Nothing was found.')}</p>
              {/if}
              {#each result.lines as l, i (l.id)}
                <div class="lab-line">
                  <span class="lab-line__dot"></span><b>{l.name || t('Line {n}', { n: i + 1 })}</b>
                  {#each Object.entries(l.totals) as [cls, c] (cls)}
                    <span class="lab-muted">{classLabel(cls)}: <span class="lab-in">{t('In')} {c.in}</span> · <span class="lab-out">{t('Out')} {c.out}</span></span>
                  {/each}
                  {#if !Object.keys(l.totals).length}<span class="lab-muted">{t('No crossings.')}</span>{/if}
                </div>
              {/each}
            </section>
            <section class="vn-card">
              <h3 class="vn-card__title">{t('Timing')}</h3>
              <dl class="lab-facts">
                <div class="vn-kv"><dt>{t('Frames')}</dt><dd>{result.timing.frames} · {result.settings.fps}/s</dd></div>
                <div class="vn-kv"><dt>{t('Per frame')}</dt><dd>{ms(result.timing.perFrameMs)}</dd></div>
                <div class="vn-kv"><dt>{t('Detection')}</dt><dd>{ms(result.timing.detectMs)}</dd></div>
                <div class="vn-kv"><dt>{t('Analysis')}</dt><dd>{(result.timing.wallMs / 1000).toFixed(1)} s</dd></div>
                <div class="vn-kv"><dt>{t('Start of the detector')}</dt><dd>{(result.timing.startMs / 1000).toFixed(1)} s</dd></div>
                <div class="vn-kv"><dt>{t('Runs on')}</dt><dd>{result.timing.provider ? providerLabel(result.timing.provider) : '—'}{result.timing.model ? ` · ${result.timing.model}` : ''}</dd></div>
              </dl>
            </section>
          </div>
        </section>

        <section class="lab-objects vn-card">
          <div class="lab-objects__head">
            <h3 class="vn-card__title">{t('{count, plural, one {# object} other {# objects}}', { count: result.objects.length })}</h3>
            <select class="vn-input" bind:value={classFilter} aria-label={t('Class')}>
              <option value="">{t('All classes')}</option>
              {#each objClasses as c (c)}<option value={c}>{classLabel(c)}</option>{/each}
            </select>
            <select class="vn-input" bind:value={dirFilter} aria-label={t('Direction')}>
              <option value="">{t('All directions')}</option>
              {#each DIRS as d (d)}<option value={d}>{dirLabel(d)}</option>{/each}
            </select>
          </div>
          <p class="lab-muted">
            {t('Marked {marked} of {total}: class right {cr}, wrong {cw}; direction right {dr}, wrong {dw}.', { marked: summary.marked, total: result.objects.length, cr: summary.classRight, cw: summary.classWrong, dr: summary.dirRight, dw: summary.dirWrong })}
          </p>
          <ul class="lab-list">
            {#each shownObjects as o (o.id)}
              {@const m = marks[o.id] ?? {}}
              <li class="lab-obj" class:lab-obj--sel={selected === o.id} class:lab-obj--now={now >= o.start && now <= o.end}>
                <button class="lab-obj__go" onclick={() => seek(o)} title={t('Play from {time}', { time: fmtTime(o.start) })}>
                  <span class="lab-thumb" use:thumb={o}>{#if thumbs[o.id]}<img src={thumbs[o.id]} alt="" />{/if}</span>
                  <span class="lab-obj__main">
                    <b><span class="lab-swatch" style:background={colorOf(o.class)}></span>#{o.id} {classLabel(o.class)}</b>
                    <span class="lab-muted vn-mono">{fmtTime(o.start)}–{fmtTime(o.end)} · {o.score.toFixed(2)}</span>
                    <span class="lab-dir lab-dir--{o.dir}">{dirLabel(o.dir)}</span>
                  </span>
                </button>
                <div class="lab-mark">
                  <span class="lab-mark__row">
                    <span class="lab-muted">{t('Class')}</span>
                    <button class="lab-yes" aria-pressed={m.classOk === true} title={t('Correct')} onclick={() => mark(o, { classOk: m.classOk === true ? undefined : true })}>✓</button>
                    <button class="lab-no" aria-pressed={m.classOk === false} title={t('Wrong')} onclick={() => mark(o, { classOk: m.classOk === false ? undefined : false })}>✗</button>
                    {#if m.classOk === false}
                      <select class="vn-input lab-small" value={m.trueClass ?? ''} aria-label={t('Real class')} onchange={(e) => mark(o, { trueClass: e.currentTarget.value || undefined })}>
                        <option value="">{t('Real class…')}</option>
                        {#each AI_KINDS.filter((k) => !sameKind(k, o.class)) as k (k)}<option value={k}>{classLabel(k)}</option>{/each}
                        <option value="none">{t('Not an object')}</option>
                      </select>
                    {/if}
                  </span>
                  <span class="lab-mark__row">
                    <span class="lab-muted">{t('Direction')}</span>
                    <button class="lab-yes" aria-pressed={m.dirOk === true} title={t('Correct')} onclick={() => mark(o, { dirOk: m.dirOk === true ? undefined : true })}>✓</button>
                    <button class="lab-no" aria-pressed={m.dirOk === false} title={t('Wrong')} onclick={() => mark(o, { dirOk: m.dirOk === false ? undefined : false })}>✗</button>
                    {#if m.dirOk === false}
                      <select class="vn-input lab-small" value={m.trueDir ?? ''} aria-label={t('Real direction')} onchange={(e) => mark(o, { trueDir: (e.currentTarget.value || undefined) as ObjectDir | undefined })}>
                        <option value="">{t('Real direction…')}</option>
                        {#each DIRS.filter((d) => d !== o.dir) as d (d)}<option value={d}>{dirLabel(d)}</option>{/each}
                      </select>
                    {/if}
                  </span>
                </div>
              </li>
            {:else}
              <li class="lab-muted">{t('No object matches.')}</li>
            {/each}
          </ul>
        </section>
      </div>
    {/if}
    {/if}
</div>

<Dialog open={modal === 'cancel'} size="sm" title={t('Stop opening {source}?', { source: job?.source ?? '' })} onclose={() => (modal = null)}>
  <p>{job?.isUrl ? t('Recording stops and what was recorded so far is deleted.') : t('Preparing stops and the copy made so far is deleted. Your file is not touched.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (modal = null)}>{t('Keep going')}</button>
    <button class="vn-btn vn-btn--danger" onclick={() => void cancelOpen()}>{t('Stop and delete')}</button>
  {/snippet}
</Dialog>

<Dialog open={modal === 'new' || modal === 'close'} size="sm" title={modal === 'close' ? t('Delete {source} from the lab?', { source: job?.source ?? '' }) : t('Open another video?', {})} onclose={() => (modal = null)}>
  <p>{t('VNVR deletes {what} of {source} from this computer.', { what: sourceKind, source: job?.source ?? '' })}</p>
  {#if result}
    <p>{t('The result goes with it: {count, plural, one {# object} other {# objects}} and their pictures.', { count: result.objects.length })}</p>
  {/if}
  {#if markCount}
    <div class="vn-banner vn-banner--warn"><TriangleAlert /><div>{t('{count, plural, one {# mark} other {# marks}} you made are lost. Export the ground truth first to keep them.', { count: markCount })}</div></div>
  {/if}
  {#if !job?.isUrl}<p class="lab-muted">{t('Your original file is not touched.')}</p>{/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (modal = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger" onclick={() => void closeJob()}>{modal === 'close' ? t('Delete') : t('Delete and continue')}</button>
  {/snippet}
</Dialog>

<Dialog open={modal === 'rerun'} size="sm" title={t('Run the analysis again?')} onclose={() => (modal = null)}>
  <p>{t('The current result ({count, plural, one {# object} other {# objects}}) is replaced by a new one.', { count: result?.objects.length ?? 0 })}</p>
  <div class="vn-banner vn-banner--warn"><TriangleAlert /><div>{t('{count, plural, one {# mark} other {# marks}} you made do not carry over to the new result. Export the ground truth first to keep them.', { count: markCount })}</div></div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (modal = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" onclick={() => void run()}>{t('Run again')}</button>
  {/snippet}
</Dialog>

<style>
  .lab { display: flex; flex-direction: column; gap: var(--space-4); }
  .lab-head { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .lab-source { color: var(--ink-muted); font-size: 13px; word-break: break-all; }
  .lab-intro { margin: 0; color: var(--ink-muted); }
  .lab-muted { color: var(--ink-muted); font-size: 12px; }
  .lab-label { font-weight: 600; font-size: 13px; }
  .lab-wait { display: flex; gap: var(--space-2); align-items: center; color: var(--ink-muted); }
  .lab-row { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .lab-row .vn-input:first-child { flex: 1; min-width: 16ch; }
  .lab-inline { display: inline-flex; gap: var(--space-2); align-items: center; font-size: 13px; }
  .lab-num { width: 7ch; }

  .lab-pick { display: flex; flex-direction: column; gap: var(--space-4); }
  .lab-drop { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: var(--space-3); padding: var(--space-6) var(--space-5); border: 2px dashed var(--line-200); border-radius: var(--radius-lg); background: var(--bg-100); text-align: center; }
  .lab-drop--over { border-color: var(--brand); background: var(--brand-soft); }
  .lab-drop :global(.lab-drop__ico) { width: 40px; height: 40px; color: var(--ink-subtle); }
  .lab-drop .lab-row { width: 100%; }
  .lab-url { display: flex; flex-direction: column; gap: var(--space-3); }
  .lab-url__head { display: flex; gap: var(--space-2); align-items: center; }

  .lab-progress { display: flex; flex-direction: column; gap: var(--space-2); max-width: 560px; }
  .lab-progress progress { width: 100%; height: 8px; accent-color: var(--brand); }

  .lab-settings { display: grid; grid-template-columns: minmax(0, 3fr) minmax(260px, 1fr); gap: var(--space-5); align-items: start; }
  .lab-col { display: flex; flex-direction: column; gap: var(--space-3); }
  .lab-set { display: flex; flex-direction: column; gap: var(--space-2); border: 0; padding: 0; margin: 0; }
  .lab-set select { width: auto; min-width: 10ch; }
  .lab-set legend { font-weight: 600; font-size: 13px; margin-bottom: var(--space-2); }
  .lab-checks { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-4); }
  .lab-check { display: inline-flex; gap: 6px; align-items: center; font-size: 13px; }
  .lab-facts { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: var(--space-2) var(--space-4); margin: 0; }

  .lab-bar { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .lab-bar__exports { display: flex; gap: var(--space-2); flex-wrap: wrap; margin-left: auto; }
  .lab-result { display: grid; grid-template-columns: minmax(0, 2fr) minmax(320px, 1fr); gap: var(--space-4); align-items: start; }
  .lab-player { display: flex; flex-direction: column; gap: var(--space-3); min-width: 0; }
  .lab-stage { position: relative; aspect-ratio: 16 / 9; background: #000; border-radius: var(--radius-md); overflow: hidden; }
  .lab-stage video, .lab-stage canvas { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; }
  .lab-stage canvas { pointer-events: none; }
  .lab-toggles { display: flex; gap: var(--space-4); align-items: center; flex-wrap: wrap; }
  .lab-toggles .vn-mono { margin-left: auto; }
  .lab-cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: var(--space-3); }
  .lab-table { width: 100%; border-collapse: collapse; font-size: 13px; font-variant-numeric: tabular-nums; }
  .lab-table th, .lab-table td { padding: 4px 6px; text-align: right; border-bottom: 1px solid var(--line-100); }
  .lab-table th:first-child, .lab-table td:first-child { text-align: left; }
  .lab-table tfoot td { border-bottom: 0; font-weight: 600; }
  .lab-in { color: var(--chart-in); }
  .lab-out { color: var(--chart-out); }
  .lab-line { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; margin-top: var(--space-2); font-size: 13px; }
  .lab-line__dot { width: 14px; height: 3px; background: var(--line-count); border-radius: 2px; }

  .lab-objects { display: flex; flex-direction: column; gap: var(--space-2); max-height: calc(100vh - 160px); min-width: 0; }
  .lab-objects__head { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .lab-objects__head h3 { margin: 0 auto 0 0; }
  .lab-objects__head .vn-input { width: auto; }
  .lab-list { list-style: none; margin: 0; padding: 0; overflow: auto; display: flex; flex-direction: column; gap: var(--space-1); }
  .lab-obj { display: flex; flex-direction: column; gap: 4px; padding: var(--space-2); border-radius: var(--radius-sm); border: 1px solid transparent; }
  .lab-obj--now { background: var(--bg-100); }
  .lab-obj--sel { border-color: var(--brand); }
  .lab-obj__go { display: flex; gap: var(--space-2); align-items: center; background: none; border: 0; padding: 0; text-align: left; color: inherit; cursor: pointer; font: inherit; }
  .lab-thumb { flex: none; width: 56px; height: 56px; border-radius: var(--radius-sm); background: var(--bg-200); overflow: hidden; display: block; }
  .lab-thumb img { width: 100%; height: 100%; object-fit: cover; }
  .lab-obj__main { display: flex; flex-direction: column; gap: 2px; min-width: 0; font-size: 13px; }
  .lab-swatch { display: inline-block; width: 8px; height: 8px; border-radius: 2px; margin-right: 6px; }
  .lab-dir { font-size: 12px; font-weight: 600; }
  .lab-dir--in { color: var(--chart-in); }
  .lab-dir--out { color: var(--chart-out); }
  .lab-dir--pass { color: var(--ink-muted); }
  .lab-mark { display: flex; flex-wrap: wrap; gap: var(--space-1) var(--space-4); padding-left: 64px; }
  .lab-mark__row { display: inline-flex; gap: 4px; align-items: center; }
  .lab-yes, .lab-no { width: 26px; height: 24px; border-radius: var(--radius-sm); border: 1px solid var(--line-200); background: var(--bg-000); color: var(--ink-muted); cursor: pointer; font-size: 13px; }
  .lab-yes[aria-pressed='true'] { background: var(--ok); border-color: var(--ok); color: #fff; }
  .lab-no[aria-pressed='true'] { background: var(--danger); border-color: var(--danger); color: #fff; }
  .lab-small { height: 24px; font-size: 12px; padding: 0 4px; width: auto; }

  @media (max-width: 1100px) {
    .lab-pick, .lab-settings, .lab-result { grid-template-columns: 1fr; }
    .lab-objects { max-height: none; }
  }
</style>
