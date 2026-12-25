<script lang="ts">
  // The Monitoring overview: everything found on the cameras in one place —
  // vehicles in and out, counts, known people, detections, violations and the
  // cameras' own events — as sortable tables. Each section can be hidden, and
  // links to the page that manages it.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app, type AITab, type AIVehicleTab } from '../lib/app.svelte.ts';
  import { keyOf } from '../lib/wall.ts';
  import { rangeOf, RANGES, adjusted, sumClasses, VEHICLES, type RangeId } from '../lib/counting.ts';
  import { parseHidden, passes, SECTIONS, switchedOff, type Pass, type SectionId } from '../lib/dashboard.ts';
  import { classLabel, eventLabel, ruleTypeLabel } from '../lib/event-labels.ts';
  import { displayPlate } from '../lib/plates.ts';
  import type { AIStatsResult, AICounts, AIModule, AIViolation, DeviceEvent, GateInfo, PersonSeen, Visit } from '../core/index.ts';
  import DataTable, { type Column } from './DataTable.svelte';
  import CarFront from '@lucide/svelte/icons/car-front';
  import ChartColumn from '@lucide/svelte/icons/chart-column';
  import UserCheck from '@lucide/svelte/icons/user-check';
  import ScanEye from '@lucide/svelte/icons/scan-eye';
  import ShieldAlert from '@lucide/svelte/icons/shield-alert';
  import Bell from '@lucide/svelte/icons/bell';
  import ArrowRight from '@lucide/svelte/icons/arrow-right';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    /** Cameras with AI on, for the counts. */
    cameras: { deviceId: string; channel: number; name: string }[];
    /** Kinds of monitoring switched off: not shown. */
    off: AIModule[];
  }
  let { cameras, off }: Props = $props();

  const HIDDEN_KEY = 'vnvr.monitor.hidden';
  const RANGE_KEY = 'vnvr.monitor.range';
  const read = (k: string) => {
    try {
      return localStorage.getItem(k);
    } catch {
      return null;
    }
  };
  const write = (k: string, v: string) => {
    try {
      localStorage.setItem(k, v);
    } catch {
      // Private window: the choice lasts until the page is left.
    }
  };

  let hidden = $state<SectionId[]>(parseHidden(read(HIDDEN_KEY)));
  let range = $state<RangeId>(RANGES.find((r) => r === read(RANGE_KEY)) ?? 'today');
  /** Sections whose monitoring is on; camera events come from the devices. */
  const available = $derived(SECTIONS.filter((s) => !switchedOff(s, off)));
  const on = (s: SectionId) => available.includes(s) && !hidden.includes(s);
  function toggle(s: SectionId) {
    hidden = on(s) ? [...hidden, s] : hidden.filter((x) => x !== s);
    write(HIDDEN_KEY, JSON.stringify(hidden));
  }
  function setRange(r: RangeId) {
    range = r;
    write(RANGE_KEY, r);
    loaded = false;
  }

  const rangeLabel = (r: RangeId) => (r === 'today' ? t('Today') : r === 'yesterday' ? t('Yesterday') : r === '7d' ? t('7 days') : t('30 days'));
  const sectionLabel: Record<SectionId, () => string> = {
    vehicles: () => t('Vehicles in and out'),
    counting: () => t('Vehicle counting'),
    people: () => t('Known people'),
    detections: () => t('People and vehicles detected'),
    violations: () => t('Violations'),
    camera: () => t('Camera events'),
  };

  // ---- Data ----

  const LIMIT = 500;
  interface Counted { key: string; deviceId: string; channel: number; name: string; vehicles: AICounts; people: AICounts; adjust?: AIStatsResult['adjust'] }

  let gates = $state.raw<GateInfo[]>([]);
  let visits = $state.raw<Visit[]>([]);
  let counted = $state.raw<Counted[]>([]);
  let seen = $state.raw<PersonSeen[]>([]);
  let detections = $state.raw<DeviceEvent[]>([]);
  let deviceEvents = $state.raw<DeviceEvent[]>([]);
  let violations = $state.raw<AIViolation[]>([]);
  let failed = $state<SectionId[]>([]);
  let span = $state.raw({ from: 0, to: 0 });
  let loaded = $state(false);

  let seq = 0;
  async function load() {
    const core = app.core;
    if (!core) return;
    const n = ++seq;
    const r = rangeOf(range, new Date());
    const to = range === 'yesterday' ? r.to : new Date(r.to.getTime() + 60e3);
    const period = { from: r.from.toISOString(), to: to.toISOString() };
    const bad: SectionId[] = [];
    // One section failing (an older service, say) leaves the others.
    const part = async <V,>(id: SectionId, run: () => Promise<V>, none: V): Promise<V> => {
      try {
        return await run();
      } catch {
        bad.push(id);
        return none;
      }
    };
    const [g, c, s, d, e, v] = await Promise.all([
      part('vehicles', async () => {
        const gs = (await core.gates()).gates;
        const lists = await Promise.all(gs.map((x) => core.visits({ gateId: x.id, ...period, limit: LIMIT, pictures: true }).then((a) => a.visits)));
        return { gates: gs, visits: lists.flat() };
      }, { gates: [] as GateInfo[], visits: [] as Visit[] }),
      part('counting', () => Promise.all(cameras.slice(0, 64).map(async (cam) => {
        const st = await core.aiStats({ channels: [{ deviceId: cam.deviceId, channel: cam.channel }], ...period, bucket: r.bucket, utcOffsetMin: -new Date().getTimezoneOffset() });
        return { ...cam, key: keyOf(cam.deviceId, cam.channel), vehicles: sumClasses(st.totals, VEHICLES.classes), people: sumClasses(st.totals, ['person']), adjust: st.adjust };
      })), [] as Counted[]),
      part('people', async () => (await core.peopleSeen({ limit: LIMIT })).seen, [] as PersonSeen[]),
      part('detections', () => core.listEvents({ source: 'ai', ...period, limit: LIMIT }), [] as DeviceEvent[]),
      part('camera', () => core.listEvents({ source: 'device', ...period, limit: LIMIT }), [] as DeviceEvent[]),
      part('violations', async () => (await core.aiViolations({ ...period, limit: 200 })).violations, [] as AIViolation[]),
    ]);
    if (n !== seq) return;
    span = { from: r.from.getTime(), to: to.getTime() };
    gates = g.gates;
    visits = g.visits;
    counted = c
      .filter((x) => !!x.adjust || [x.vehicles, x.people].some((k) => k.in + k.out + k.pass > 0))
      .map((x) => ({ ...x, vehicles: adjusted(x.vehicles, x.adjust?.vehicle), people: adjusted(x.people, x.adjust?.person) }));
    seen = s.filter((x) => Date.parse(x.at) >= span.from && Date.parse(x.at) < span.to && x.status !== 'wrong');
    detections = d.filter((x) => x.kind !== 'violation');
    deviceEvents = e;
    violations = v;
    failed = bad;
    loaded = true;
  }

  // Again on a new range or camera set, when something happens, and every half minute.
  const cameraKeys = $derived(cameras.map((c) => keyOf(c.deviceId, c.channel)).join());
  $effect(() => {
    const core = app.core;
    void [range, cameraKeys];
    if (!core) return;
    untrack(() => void load());
    let timer: ReturnType<typeof setTimeout> | undefined;
    const soon = () => {
      timer ??= setTimeout(() => {
        timer = undefined;
        void load();
      }, 2000);
    };
    const offs = [core.onEvent(soon), core.onGates(soon), core.onPeople(soon)];
    const every = setInterval(() => {
      if (!document.hidden) soon();
    }, 30000);
    return () => {
      offs.forEach((off) => off());
      clearTimeout(timer);
      clearInterval(every);
    };
  });

  // ---- Tables ----

  const nf = $derived(new Intl.NumberFormat(currentLanguage()));
  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), range === 'today' || range === 'yesterday'
    ? { hour: '2-digit', minute: '2-digit', second: '2-digit' }
    : { day: 'numeric', month: 'numeric', hour: '2-digit', minute: '2-digit' }));
  const clock = (ms: number) => timeFmt.format(ms);
  const camera = (deviceId: string, channel: number) => app.device(deviceId)?.channels.find((c) => c.index === channel);
  const camName = (deviceId: string, channel: number) => camera(deviceId, channel)?.name ?? (deviceId ? t('Removed camera') : '—');
  const playable = (r: { deviceId: string; channel: number }) => !!camera(r.deviceId, r.channel);
  const play = (deviceId: string, channel: number, at: number) => app.openPlayback(keyOf(deviceId, channel), at - 5000);

  const shownDetections = $derived(detections.filter((e) => !(e.kind === 'person' && off.includes('person')) && !(e.kind === 'vehicle' && off.includes('vehicle'))));
  const passRows = $derived(passes(visits, (id) => gates.find((g) => g.id === id)?.name ?? id, span.from, span.to));
  const inside = $derived(gates.reduce((n, g) => n + g.status.inside, 0));

  const passColumns: Column<Pass>[] = [
    { id: 'at', label: () => t('Time'), sort: (p) => p.at, text: (p) => clock(p.at), num: false },
    { id: 'dir', label: () => t('Direction'), sort: (p) => (p.dir === 'in' ? t('Entry') : t('Exit')) },
    { id: 'picture', label: () => t('Picture'), sort: (p) => p.at, img: (p) => {
      const b = p.dir === 'in' ? p.visit.inVehicleJpeg : p.visit.outVehicleJpeg;
      return b ? `data:image/jpeg;base64,${b}` : '';
    } },
    { id: 'plate', label: () => t('Plate'), sort: (p) => (p.visit.plate ? displayPlate(p.visit.plate) : t('Unreadable')) },
    { id: 'name', label: () => t('Vehicle'), sort: (p) => p.visit.vehicleName ?? t('Not on the list') },
    { id: 'gate', label: () => t('Gate'), sort: (p) => p.gate },
    { id: 'cam', label: () => t('Camera'), sort: (p) => camName(p.deviceId, p.channel) },
  ];
  const countColumns: Column<Counted>[] = [
    { id: 'cam', label: () => t('Camera'), sort: (c) => camName(c.deviceId, c.channel) },
    { id: 'in', label: () => t('Vehicles in'), sort: (c) => c.vehicles.in, text: (c) => nf.format(c.vehicles.in), num: true },
    { id: 'out', label: () => t('Vehicles out'), sort: (c) => c.vehicles.out, text: (c) => nf.format(c.vehicles.out), num: true },
    { id: 'pass', label: () => t('Vehicles passing'), sort: (c) => c.vehicles.pass, text: (c) => nf.format(c.vehicles.pass), num: true },
    { id: 'people', label: () => t('People'), sort: (c) => c.people.in + c.people.out + c.people.pass, text: (c) => nf.format(c.people.in + c.people.out + c.people.pass), num: true },
  ];
  const seenColumns: Column<PersonSeen>[] = [
    { id: 'at', label: () => t('Time'), sort: (s) => Date.parse(s.at), text: (s) => clock(Date.parse(s.at)) },
    { id: 'name', label: () => t('Name'), sort: (s) => s.name },
    { id: 'status', label: () => t('Result'), sort: (s) => (s.status === 'review' ? t('To confirm') : t('Recognised')) },
    { id: 'cam', label: () => t('Camera'), sort: (s) => camName(s.deviceId, s.channel) },
  ];
  const what = (e: DeviceEvent) => (e.source === 'ai' && e.raw && !e.people?.length && e.kind === 'vehicle' ? classLabel(e.raw) : eventLabel(e));
  const eventColumns: Column<DeviceEvent>[] = [
    { id: 'at', label: () => t('Time'), sort: (e) => Date.parse(e.start), text: (e) => clock(Date.parse(e.start)) },
    { id: 'what', label: () => t('Event'), sort: what },
    { id: 'cam', label: () => t('Camera'), sort: (e) => camName(e.deviceId, e.channel) },
    { id: 'dev', label: () => t('Device'), sort: (e) => app.device(e.deviceId)?.name ?? t('Removed device') },
  ];
  const violationColumns: Column<AIViolation>[] = [
    { id: 'at', label: () => t('Time'), sort: (v) => Date.parse(v.at), text: (v) => clock(Date.parse(v.at)) },
    { id: 'what', label: () => t('Violation'), sort: (v) => v.ruleName || ruleTypeLabel(v.ruleType) },
    { id: 'status', label: () => t('Result'), sort: (v) => (v.status === 'new' ? t('To review') : v.status === 'confirmed' ? t('Confirmed') : t('Dismissed')) },
    { id: 'cam', label: () => t('Camera'), sort: (v) => camName(v.deviceId, v.channel) },
  ];

  const count = (n: number, capped: boolean) => (capped ? `${nf.format(n)}+` : nf.format(n));
  const capped = $derived(detections.length >= LIMIT - 1);
  const tiles = $derived(
    [
      { id: 'vehicles' as const, label: t('Vehicles entered'), value: nf.format(passRows.filter((p) => p.dir === 'in').length) },
      { id: 'vehicles' as const, label: t('Vehicles left'), value: nf.format(passRows.filter((p) => p.dir === 'out').length) },
      { id: 'vehicles' as const, label: t('Vehicles inside now'), value: nf.format(inside) },
      { id: 'detections' as const, label: t('People detected'), value: count(detections.filter((e) => e.kind === 'person').length, capped), module: 'person' as const },
      { id: 'detections' as const, label: t('Vehicles detected'), value: count(detections.filter((e) => e.kind === 'vehicle').length, capped), module: 'vehicle' as const },
      { id: 'people' as const, label: t('Known people seen'), value: nf.format(new Set(seen.filter((s) => s.status !== 'review').map((s) => s.personId)).size) },
      { id: 'violations' as const, label: t('Violations'), value: count(violations.length, violations.length >= 200) },
    ].filter((x) => on(x.id) && !failed.includes(x.id) && !('module' in x && x.module && off.includes(x.module))),
  );

  const toVehicles = (tab: AIVehicleTab) => () => app.follow(() => ((app.aiTab = 'vehicles' as AITab), (app.aiVehicleTab = tab)));
</script>

{#snippet head(id: SectionId, Icon: typeof Bell, link: string, go: () => void)}
  <div class="vn-section__head">
    <Icon class="vn-ico--lg" />
    <h2>{sectionLabel[id]()}</h2>
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={go}>{link}<ArrowRight /></button>
  </div>
  {#if failed.includes(id)}
    <div class="vn-banner vn-banner--warn" role="alert"><TriangleAlert /><div>{t('This part could not be read.')}</div></div>
  {/if}
{/snippet}

<div class="db-bar">
  <div class="db-show" role="group" aria-label={t('Sections shown')}>
    {#each available as s (s)}
      <button class="vn-btn vn-btn--sm" class:vn-btn--soft={on(s)} class:vn-btn--ghost={!on(s)} aria-pressed={on(s)} onclick={() => toggle(s)}>{sectionLabel[s]()}</button>
    {/each}
  </div>
  <div class="vn-seg" role="group" aria-label={t('Period')}>
    {#each RANGES as r (r)}<button aria-pressed={range === r} onclick={() => setRange(r)}>{rangeLabel(r)}</button>{/each}
  </div>
</div>

{#if !loaded}
  <div class="db-loading" role="status"><LoaderCircle class="app-spin" />{t('Loading…')}</div>
{:else}
  {#if tiles.length}
    <dl class="db-tiles">
      {#each tiles as x (x.label)}<div class="vn-card"><dt>{x.label}</dt><dd>{x.value}</dd></div>{/each}
    </dl>
  {/if}

  <div class="db-grid">
    {#if on('vehicles')}
      <section class="vn-card db-wide">
        {@render head('vehicles', CarFront, t('Open the vehicle log'), toVehicles('history'))}
        <DataTable label={sectionLabel.vehicles()} rows={passRows} columns={passColumns} rowKey={(p) => p.key} by="at"
          empty={gates.length ? t('No vehicle went in or out in this period.') : t('No gate or car park is set up yet. Add one in the vehicle log to record vehicles in and out.')}
          canOpen={playable} onopen={(p) => play(p.deviceId, p.channel, p.at)} />
      </section>
    {/if}
    {#if on('detections')}
      <section class="vn-card">
        {@render head('detections', ScanEye, t('Open Events'), () => app.follow(() => (app.page = 'events')))}
        <DataTable label={sectionLabel.detections()} rows={shownDetections} columns={eventColumns.slice(0, 3)} rowKey={(e) => e.id} by="at"
          empty={t('Nothing was detected in this period.')} canOpen={playable} onopen={(e) => play(e.deviceId, e.channel, Date.parse(e.start))} />
      </section>
    {/if}
    {#if on('people')}
      <section class="vn-card">
        {@render head('people', UserCheck, t('Open history'), () => app.openPeople())}
        <DataTable label={sectionLabel.people()} rows={seen} columns={seenColumns} rowKey={(s) => s.id} by="at"
          empty={t('No known person was seen in this period.')} canOpen={playable} onopen={(s) => play(s.deviceId, s.channel, Date.parse(s.at))} />
      </section>
    {/if}
    {#if on('counting')}
      <section class="vn-card">
        {@render head('counting', ChartColumn, t('Details'), toVehicles('counting'))}
        <DataTable label={sectionLabel.counting()} rows={counted} columns={countColumns} rowKey={(c) => c.key} by="in"
          empty={t('Nothing was counted in this period.')} />
      </section>
    {/if}
    {#if on('violations')}
      <section class="vn-card">
        {@render head('violations', ShieldAlert, t('Details'), toVehicles('rules'))}
        <DataTable label={sectionLabel.violations()} rows={violations} columns={violationColumns} rowKey={(v) => v.id} by="at"
          empty={t('No violation in this period.')} canOpen={playable} onopen={(v) => play(v.deviceId, v.channel, Date.parse(v.at))} />
      </section>
    {/if}
    {#if on('camera')}
      <section class="vn-card db-wide">
        {@render head('camera', Bell, t('Open Events'), () => app.follow(() => (app.page = 'events')))}
        <DataTable label={sectionLabel.camera()} rows={deviceEvents} columns={eventColumns} rowKey={(e) => e.id} by="at"
          empty={t('No camera sent an event in this period.')} canOpen={playable} onopen={(e) => play(e.deviceId, e.channel, Date.parse(e.start))} />
      </section>
    {/if}
  </div>
{/if}

<style>
  .db-bar { display: flex; flex-wrap: wrap; gap: var(--space-3); align-items: center; justify-content: space-between; }
  .db-show { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .db-loading { display: flex; align-items: center; gap: var(--space-2); color: var(--ink-muted); font-size: 13px; }
  .db-tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(112px, 1fr)); gap: var(--space-2); margin: 0; }
  .db-tiles > div { gap: 2px; padding: var(--space-3); }
  .db-tiles dt { font-size: 12px; color: var(--ink-muted); }
  .db-tiles dd { margin: 0; font-size: 20px; font-weight: 700; font-variant-numeric: tabular-nums; }
  .db-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(460px, 100%), 1fr)); gap: var(--space-4); align-items: start; }
  .db-grid > section { min-width: 0; gap: var(--space-3); }
  .db-wide { grid-column: 1 / -1; }
</style>
