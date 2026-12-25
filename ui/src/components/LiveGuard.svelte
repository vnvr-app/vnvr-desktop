<script lang="ts">
  // Over the maximized camera: what the AI sees right now (boxes and track
  // numbers), the drawn lines and zones, and today's count through them.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { adjusted } from '../lib/counting.ts';
  import PencilLine from '@lucide/svelte/icons/pencil-line';
  import { boxTrim, guard, guardBar, setBoxTrim, type GuardLayer } from '../lib/guard.svelte.ts';
  import { boxesAt, push, type Sample } from '../lib/box-delay.ts';
  import { linesOutside } from '../lib/zones.ts';
  import LogIn from '@lucide/svelte/icons/log-in';
  import LogOut from '@lucide/svelte/icons/log-out';
  import Settings2 from '@lucide/svelte/icons/sliders-horizontal';
  import { moduleLabel } from '../lib/modules.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import type { AIChannelState, AIModule, AISettings, AIStatus, AITrackBox } from '../core/index.ts';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';

  interface Props {
    deviceId: string;
    channel: number;
    /** The picture's width / height when it is not stretched to the tile. */
    fit?: number;
    /** The digital zoom's CSS transform, so the drawing follows it. */
    transform?: string;
    /** Seconds the picture runs behind what the player received. */
    lag?: () => number;
  }
  let { deviceId, channel, fit, transform, lag }: Props = $props();
  const trimKey = $derived(`${deviceId}/${channel}`);
  const trim = $derived(boxTrim[trimKey] ?? 0);

  let w = $state(0);
  let h = $state(0);
  let boxes = $state.raw<AITrackBox[]>([]);
  let settings = $state.raw<AISettings | null>(null);
  let status = $state.raw<AIStatus | null>(null);
  let count = $state.raw<{ in: number; out: number } | null>(null);

  const rect = $derived.by(() => {
    if (!fit || !w || !h) return { x: 0, y: 0, w, h };
    const rw = Math.min(w, h * fit);
    const rh = rw / fit;
    return { x: (w - rw) / 2, y: (h - rh) / 2, w: rw, h: rh };
  });
  const zones = $derived(settings?.config.zones ?? []);
  const lines = $derived(zones.filter((z) => z.type === 'line'));
  const outside = $derived(linesOutside(zones).length > 0);
  /** This camera's zones, lines and kinds, in Monitoring. */
  function adjust() {
    pop?.hidePopover();
    const d = app.device(deviceId);
    const name = d?.channels.find((c) => c.index === channel)?.name || d?.name || '';
    app.countAdjust = { deviceId, channel, name };
  }

  const configure = () =>
    app.follow(() => {
      app.aiTab = 'cameras';
      app.aiConfigure = { deviceId, channel };
      app.page = 'ai';
    });
  const chan = $derived<AIChannelState | undefined>(status?.channels.find((c) => c.deviceId === deviceId && c.channel === channel));
  const areas = $derived(zones.filter((z) => z.type !== 'line'));
  const VEHICLES = ['car', 'motorbike', 'motorcycle', 'bus', 'truck', 'bicycle'];
  const layerOf = (cls: string): 'person' | 'vehicle' | 'other' => (cls === 'person' ? 'person' : VEHICLES.includes(cls) ? 'vehicle' : 'other');

  interface Choice {
    id: GuardLayer;
    label: string;
    /** Why it cannot be chosen ('' : it can), and where to change that. */
    no: string;
    go?: () => void;
  }
  const toAI = (tab: 'cameras' | 'people' | 'vehicles', vehicleTab?: 'counting') => () =>
    app.follow(() => {
      app.aiTab = tab;
      if (vehicleTab) app.aiVehicleTab = vehicleTab;
      app.page = 'ai';
    });
  const choices = $derived.by((): Choice[] => {
    const cfg = settings?.config;
    const on = (...m: AIModule[]) => m.some((x) => !status?.off?.includes(x));
    const off = (m: AIModule) => t('{name} is switched off in Monitoring.', { name: moduleLabel(m) });
    const camera = !settings || !status ? { no: t('Loading…') } : !settings.enabled ? { no: t('AI is not on for this camera.'), go: toAI('cameras') } : null;
    const kinds = cfg?.kinds ?? [];
    const sees = (l: 'person' | 'vehicle') => !kinds.length || kinds.some((k) => layerOf(k) === l);
    const notSeen = { no: t('This camera does not detect this kind.'), go: toAI('cameras') };
    const make = (id: GuardLayer, label: string, why: () => { no: string; go?: () => void } | null): Choice => ({ id, label, ...(camera ?? why() ?? { no: '' }) });
    return [
      make('person', t('People'), () => (!sees('person') ? notSeen : !on('person', 'people') ? { no: off('person'), go: toAI('people') } : null)),
      make('vehicle', t('Vehicles'), () => (!sees('vehicle') ? notSeen : !on('vehicle', 'visits', 'count', 'rules') ? { no: off('vehicle'), go: toAI('vehicles') } : null)),
      ...(kinds.some((k) => layerOf(k) === 'other') ? [make('other', t('Other objects'), () => null)] : []),
      make('count', t('Counting lines and totals'), () => (!on('count') ? { no: off('count'), go: toAI('vehicles') } : !lines.length ? { no: t('No counting line drawn.'), go: toAI('cameras') } : null)),
      make('zones', t('Zones'), () => (!areas.length ? { no: t('No zone drawn.'), go: toAI('cameras') } : null)),
      make('events', t('Latest detections'), () => null),
    ];
  });
  /** The one reason all choices share ('' : they differ), said only once. */
  const allNo = $derived(choices.length && choices.every((c) => c.no && c.no === choices[0].no) ? choices[0] : undefined);
  /** Chosen and possible. */
  const shows = $derived(new Set(choices.filter((c) => !c.no && guard[c.id]).map((c) => c.id)));

  let button = $state<HTMLButtonElement>();
  let pop = $state<HTMLDivElement>();
  /** Under the button, kept inside the window. */
  function place(e: ToggleEvent) {
    if (e.newState !== 'open' || !button || !pop) return;
    const b = button.getBoundingClientRect();
    pop.style.left = `${Math.max(8, Math.min(b.left, window.innerWidth - pop.offsetWidth - 8))}px`;
    pop.style.top = `${Math.max(8, Math.min(b.bottom + 6, window.innerHeight - pop.offsetHeight - 8))}px`;
  }

  /** Why nothing is drawn, '' while the camera is analysed. */
  const why = $derived.by(() => {
    if (!settings?.enabled || !status) return '';
    if (status.paused) return t('Monitoring is paused.');
    if (!chan?.running) return chan?.error || t('This camera is not being analysed right now.');
    return '';
  });

  $effect(() => {
    const core = app.core;
    const d = deviceId;
    const c = channel;
    settings = null;
    if (!core) return;
    let gone = false;
    core.getAISettings(d, c).then((s) => { if (!gone) settings = s; }, () => {});
    core.aiStatus().then((s) => { if (!gone) status = s; }, () => {});
    const off = core.onAIStatus((s) => (status = s));
    return () => {
      gone = true;
      off();
    };
  });

  $effect(() => {
    const core = app.core;
    const d = deviceId;
    const c = channel;
    boxes = [];
    count = null;
    if (!guard.on || !core) return;
    let gone = false;
    const samples: Sample[] = [];
    let delay = -1; // ms, follows the player smoothly
    let frame = 0;
    let shown = '';
    const draw = () => {
      const want = Math.max(0, ((lag?.() ?? 0) + (boxTrim[`${d}/${c}`] ?? 0)) * 1000);
      delay = delay < 0 ? want : delay + (want - delay) * 0.05;
      const next = boxesAt(samples, performance.now() - delay);
      const key = JSON.stringify(next);
      if (key !== shown) {
        shown = key;
        boxes = next;
      }
      frame = requestAnimationFrame(draw);
    };
    frame = requestAnimationFrame(draw);
    void app.countsVersion;
    const counts = async () => {
      const day = new Date();
      day.setHours(0, 0, 0, 0);
      try {
        const r = await core.aiStats({ channels: [{ deviceId: d, channel: c }], from: day.toISOString(), to: new Date().toISOString() });
        const all = Object.values(r.totals);
        const sum = adjusted(adjusted({ in: all.reduce((n, x) => n + x.in, 0), out: all.reduce((n, x) => n + x.out, 0), pass: 0 }, r.adjust?.vehicle), r.adjust?.person);
        if (!gone) count = { in: sum.in, out: sum.out };
      } catch { /* the number stays */ }
    };
    const ask = () => {
      void core.aiWatch(d, c, true).catch(() => {});
      void counts();
    };
    const offTracks = core.onAITracks((x) => {
      if (x.deviceId !== d || x.channel !== c) return;
      push(samples, { at: performance.now(), boxes: x.boxes });
    });
    ask();
    const every = setInterval(ask, 5000);
    return () => {
      gone = true;
      clearInterval(every);
      cancelAnimationFrame(frame);
      offTracks();
      void core.aiWatch(d, c, false).catch(() => {});
    };
  });

  let bar = $state<HTMLDivElement>();
  $effect(() => {
    const el = bar;
    if (!el || !guardBar.el) return;
    guardBar.el.appendChild(el);
    return () => el.remove();
  });

  /** A click on a control is not a click on the camera. */
  const own = (e: Event) => e.stopPropagation();
</script>

<div class="lg" bind:clientWidth={w} bind:clientHeight={h}>
  {#if guard.on}
    <div class="lg-draw" style:transform={transform}>
      <div class="lg-pic" style:left="{rect.x}px" style:top="{rect.y}px" style:width="{rect.w}px" style:height="{rect.h}px">
        <svg viewBox="0 0 1 1" preserveAspectRatio="none" aria-hidden="true">
          {#each zones as z (z.id)}
            {#if z.type === 'line'}
              {#if shows.has('count')}<polyline class="lg-line" points={z.points.map((p) => `${p.x},${p.y}`).join(' ')} />{/if}
            {:else if shows.has('zones')}
              <polygon class="lg-zone" points={z.points.map((p) => `${p.x},${p.y}`).join(' ')} />
            {/if}
          {/each}
        </svg>
        {#each boxes as b (b.id)}
          {#if shows.has(layerOf(b.class))}
            <div class="lg-box" class:lg-box--person={b.class === 'person'} style:left="{b.box[0] * 100}%" style:top="{b.box[1] * 100}%" style:width="{(b.box[2] - b.box[0]) * 100}%" style:height="{(b.box[3] - b.box[1]) * 100}%">
              <span>{classLabel(b.class)} #{b.id}</span>
            </div>
          {/if}
        {/each}
      </div>
    </div>
  {/if}
  {#if guard.on && (why || (shows.has('count') && count))}
    <div class="lg-tags" class:lg-tags--below={app.tileInfo} data-theme="dark">
      {#if shows.has('count') && count}
        <span class="vn-chip vn-chip--data lg-count">
          <span>{t('Today')}</span>
          <span class="lg-count__n"><LogIn size={13} aria-hidden="true" />{t('{count} in', { count: count.in })}</span>
          <span class="lg-count__n"><LogOut size={13} aria-hidden="true" />{t('{count} out', { count: count.out })}</span>
        </span>
      {/if}
      {#if why}<span class="vn-chip">{why}</span>{/if}
    </div>
  {/if}
  <!-- Shown in the wall's top bar (guardBar), so nothing covers the picture. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="lg-bar" bind:this={bar} onclick={own} ondblclick={own} onkeydown={own}>
    <!-- The switch turns it on and off; the name beside it opens what to show. -->
    <label class="vn-switch">
      <input type="checkbox" role="switch" bind:checked={guard.on} aria-label={t('Monitoring')} />
      <span class="vn-switch__track"></span>
    </label>
    <button bind:this={button} class="vn-btn vn-btn--sm vn-btn--ghost lg-more" popovertarget="lg-pop" aria-haspopup="dialog" title={t('What to show')}>{t('Monitoring')}<ChevronDown /></button>
    <div id="lg-pop" bind:this={pop} class="lg-pop" popover="auto" role="dialog" aria-label={t('What to show')} ontoggle={place}>
      <b>{t('What to show')}</b>
      <ul>
        {#each choices as c (c.id)}
          <li>
            <label class="lg-row" class:lg-row--no={!!c.no}>
              <input type="checkbox" checked={!c.no && guard[c.id]} disabled={!!c.no} onchange={(e) => (guard[c.id] = e.currentTarget.checked)} />
              <span>{c.label}</span>
            </label>
            {#if c.id === 'count' && !c.no && outside}<p class="lg-note lg-note--warn">{t('A counting line is partly outside the zone: crossings there are not counted.')}</p>{/if}
            {#if c.no && !allNo}<p class="lg-note">{c.no}{#if c.go}{' '}<button class="lg-link" onclick={c.go}>{t('Set up')}</button>{/if}</p>{/if}
          </li>
        {/each}
      </ul>
      <label class="lg-trim">
        <span>{t('Box timing')}: <b>{trim > 0 ? '+' : ''}{trim.toFixed(1)} s</b></span>
        <input type="range" min="-1" max="2" step="0.1" value={trim} oninput={(e) => setBoxTrim(trimKey, Number(e.currentTarget.value))} />
        <span class="lg-note lg-note--trim">{t('Boxes ahead of the object: move right. Behind: move left.')}</span>
      </label>
      {#if allNo}<p class="lg-note lg-note--all">{allNo.no}{#if allNo.go}{' '}<button class="lg-link" onclick={allNo.go}>{t('Set up')}</button>{/if}</p>{/if}
      {#if choices.some((c) => c.id === 'count' && !c.no)}
        <button type="button" class="vn-btn vn-btn--sm lg-setup" onclick={adjust}><PencilLine />{t('Correct the count')}</button>
      {/if}
      <button type="button" class="vn-btn vn-btn--sm lg-setup" onclick={configure}><Settings2 />{t('Monitoring settings')}</button>
    </div>
  </div>
</div>

<style>
  .lg { position: absolute; inset: 0; overflow: hidden; pointer-events: none; }
  .lg-draw { position: absolute; inset: 0; transform-origin: 0 0; }
  .lg-pic { position: absolute; }
  .lg-pic svg { position: absolute; inset: 0; width: 100%; height: 100%; }
  .lg-line, .lg-zone { fill: none; stroke-width: 2px; vector-effect: non-scaling-stroke; }
  .lg-line { stroke: #f59e0b; }
  .lg-zone { stroke: #a78bfa; stroke-dasharray: 8 6; }
  .lg-box { position: absolute; border: 2px solid #34d399; border-radius: 4px; box-sizing: border-box; }
  .lg-box--person { border-color: #60a5fa; }
  .lg-box span { position: absolute; left: -2px; bottom: 100%; padding: 0 4px; background: #34d399; color: #052e1c; font: 600 11px/16px var(--font-mono, monospace); white-space: nowrap; border-radius: 3px 3px 0 0; }
  .lg-box--person span { background: #60a5fa; color: #0b1f3a; }
  .lg-pop { position: fixed; margin: 0; width: 260px; max-height: calc(100vh - 16px); overflow-y: auto; padding: var(--space-3); border: 1px solid var(--line-100); border-radius: var(--radius-md); background: var(--bg-100); color: var(--ink); font-size: 13px; box-shadow: 0 8px 24px rgb(0 0 0 / 0.35); }
  .lg-pop ul { list-style: none; margin: var(--space-2) 0 0; padding: var(--space-2) 0 0; border-top: 1px solid var(--line-100); display: flex; flex-direction: column; gap: var(--space-2); }
  .lg-row { display: flex; align-items: center; gap: var(--space-2); cursor: pointer; }
  .lg-row--no { color: var(--ink-muted); cursor: default; }
  .lg-note { margin: 2px 0 0 22px; font-size: 11px; color: var(--ink-muted); }
  .lg-trim { display: flex; flex-direction: column; gap: 4px; margin-top: var(--space-3); padding-top: var(--space-2); border-top: 1px solid var(--line-100); }
  .lg-trim input { width: 100%; }
  .lg-note--trim { margin: 0; }
  .lg-note--all { margin: var(--space-2) 0 0; }
  .lg-link { padding: 0; border: 0; background: none; color: var(--brand); font: inherit; text-decoration: underline; cursor: pointer; }
  .lg-bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); pointer-events: auto; }
  .lg-more { padding-inline: 4px; gap: 4px; margin-left: calc(-1 * var(--space-1)); }
  .lg-tags { position: absolute; left: var(--space-2); top: var(--space-2); max-width: calc(100% - 2 * var(--space-2)); display: flex; flex-wrap: wrap; gap: 4px; }
  /* Under the camera's name. */
  .lg-tags--below { top: 36px; }
  .lg-count { display: inline-flex; align-items: center; gap: 10px; }
  .lg-count__n { display: inline-flex; align-items: center; gap: 4px; }
  .lg-note--warn { color: var(--warn, #d97706); }
  .lg-setup { width: 100%; justify-content: center; margin-top: var(--space-3); }
</style>
