<script lang="ts">
  import Send from '@lucide/svelte/icons/send';
  // The vehicle log: for each gate or car park, the
  // vehicles inside now, today's entries and exits, the log of visits with the
  // plate and vehicle pictures from the entry and the exit camera side by
  // side, the fleet list and the roll call. Opened from the AI page; it
  // replaces the page while open, like the lab.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { displayPlate, normalizePlate } from '../lib/plates.ts';
  import { matchNote, occupancy, occupancyTone, overstayed, problemText, stayLength, VISIT_STATES, visitStateLabel, visitStateTone } from '../lib/gates.ts';
  import { saveExportFile } from '../lib/export-file.ts';
  import FileSpreadsheet from '@lucide/svelte/icons/file-spreadsheet';
  import type { AIStatus, GateInfo, Visit, VisitQuery, VisitState } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import GateDialog from './GateDialog.svelte';
  import GateFleet from './GateFleet.svelte';
  import Warehouse from '@lucide/svelte/icons/warehouse';
  import Settings from '@lucide/svelte/icons/settings';
  import Plus from '@lucide/svelte/icons/plus';
  import Download from '@lucide/svelte/icons/download';
  import Pencil from '@lucide/svelte/icons/pencil';
  import LogOut from '@lucide/svelte/icons/log-out';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import CirclePause from '@lucide/svelte/icons/circle-pause';
  import ArrowRight from '@lucide/svelte/icons/arrow-right';
  import Search from '@lucide/svelte/icons/search';

  interface Props {
    status: AIStatus | null;
    /** Opens a camera's AI settings (to draw a counting line). */
    onconfigure?: (deviceId: string, channel: number) => void;
  }
  let { status, onconfigure }: Props = $props();

  type Tab = 'inside' | 'log' | 'fleet';
  type Range = 'today' | 'yesterday' | 'week' | 'month';

  let gates = $state<GateInfo[]>([]);
  let paused = $state(false);
  let loaded = $state(false);
  let unsupported = $state(false);
  let error = $state('');
  let gateId = $state('');
  let tab = $state<Tab>('inside');
  let editing = $state<GateInfo | null | 'new'>(null);
  let deleting = $state<GateInfo | null>(null);

  const gate = $derived(gates.find((g) => g.id === gateId) ?? gates[0]);

  async function loadGates() {
    const core = app.core;
    if (!core) return;
    try {
      const r = await core.gates();
      gates = r.gates;
      paused = r.paused;
      if (!gates.some((g) => g.id === gateId)) gateId = gates[0]?.id ?? '';
      error = '';
    } catch (e) {
      if ([-32601, 1104].includes((e as { code?: number }).code ?? 0)) unsupported = true;
      else error = aiErrorText(e);
    } finally {
      loaded = true;
    }
  }

  // ---- Visits ----

  let range = $state<Range>('today');
  let plateQ = $state('');
  let states = $state<VisitState[]>([]);
  let unknownOnly = $state(false);
  let visits = $state<Visit[]>([]);
  let inside = $state<Visit[]>([]);
  let loadingVisits = $state(false);

  function rangeOf(r: Range): { from: string; to: string } {
    const d = new Date();
    d.setHours(0, 0, 0, 0);
    const day = 24 * 3600e3;
    const start = d.getTime() - (r === 'yesterday' ? day : r === 'week' ? 6 * day : r === 'month' ? 29 * day : 0);
    const end = r === 'yesterday' ? d.getTime() : Date.now() + 60e3;
    return { from: new Date(start).toISOString(), to: new Date(end).toISOString() };
  }

  const query = $derived<VisitQuery | null>(
    gate
      ? {
          gateId: gate.id,
          ...rangeOf(range),
          ...(normalizePlate(plateQ).length >= 2 ? { plate: normalizePlate(plateQ) } : {}),
          ...(states.length ? { states: [...states] } : {}),
          ...(unknownOnly ? { unknown: true } : {}),
          limit: 300,
        }
      : null,
  );

  let seq = 0;
  async function loadVisits() {
    const core = app.core;
    const g = gate;
    const q = query;
    if (!core || !g || !q) {
      visits = inside = [];
      return;
    }
    const n = ++seq;
    loadingVisits = true;
    try {
      const [a, b] = await Promise.all([core.visits({ ...q, pictures: tab === 'log' }), core.visits({ gateId: g.id, inside: true, limit: 500, pictures: tab === 'inside' })]);
      if (n !== seq) return;
      visits = a.visits;
      inside = b.visits;
    } catch (e) {
      if (n === seq) error = aiErrorText(e);
    } finally {
      if (n === seq) loadingVisits = false;
    }
  }

  $effect(() => {
    if (!app.core) return;
    untrack(() => void loadGates());
    let timer: ReturnType<typeof setTimeout> | undefined;
    const off = app.core.onGates(() => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        void loadGates();
        void loadVisits();
      }, 400);
    });
    return () => {
      off();
      clearTimeout(timer);
    };
  });

  $effect(() => {
    void query;
    void tab;
    untrack(() => void loadVisits());
  });

  // ---- Names and times ----

  const camName = (deviceId?: string, channel?: number) => {
    if (!deviceId) return '';
    const d = app.devices.find((x) => x.id === deviceId);
    return d?.channels.find((c) => c.index === channel)?.name || `CH${channel}`;
  };
  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit' }));
  const dayFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }));
  function when(iso?: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    const today = new Date();
    return d.toDateString() === today.toDateString() ? timeFmt.format(d) : dayFmt.format(d);
  }
  const plateText = (v: Visit) => (v.plate ? displayPlate(v.plate, v.class === 'motorcycle') : t('Unreadable'));
  const pic = (b64?: string) => (b64 ? `data:image/jpeg;base64,${b64}` : '');

  // ---- Fix a plate, close a visit ----

  let fixing = $state<Visit | null>(null);
  let fixText = $state('');
  let closing = $state<Visit | null>(null);
  let closeNote = $state('');
  let busy = $state(false);
  let actionError = $state('');

  async function fix() {
    if (!app.core || !fixing) return;
    busy = true;
    actionError = '';
    try {
      await app.core.updateVisit({ id: fixing.id, plate: normalizePlate(fixText) });
      fixing = null;
      void loadVisits();
      void loadGates();
    } catch (e) {
      actionError = aiErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function close() {
    if (!app.core || !closing) return;
    busy = true;
    actionError = '';
    try {
      await app.core.updateVisit({ id: closing.id, close: true, note: closeNote.trim() });
      closing = null;
      void loadVisits();
      void loadGates();
    } catch (e) {
      actionError = aiErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function removeGate() {
    if (!app.core || !deleting) return;
    busy = true;
    actionError = '';
    try {
      await app.core.deleteGate(deleting.id);
      deleting = null;
      editing = null;
      await loadGates();
    } catch (e) {
      actionError = aiErrorText(e);
    } finally {
      busy = false;
    }
  }

  // ---- Export ----

  let exported = $state('');
  let exporting = $state(false);
  /** Column headers of the Excel file, in the user's language. */
  const logLabels = () => [t('No.'), t('Plate'), t('Vehicle'), t('Group'), t('Type'), t('In'), t('Entry camera'), t('Out'), t('Exit camera'), t('Minutes inside'), t('State'), t('Match'), t('Note')];
  async function exportLog(format: 'xlsx' | 'csv') {
    const core = app.core;
    if (!core || !query) return;
    error = '';
    exporting = true;
    try {
      const { limit: _l, ...q } = query;
      const words: Record<string, string> = {};
      for (const s of VISIT_STATES) words[s] = visitStateLabel(s);
      for (const c of ['car', 'motorcycle', 'bus', 'truck', 'bicycle']) words[c] = classLabel(c);
      const xl = format === 'xlsx';
      exported = await saveExportFile(core, await core.exportVisits(q, format, xl ? logLabels() : undefined, xl ? words : undefined));
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      exporting = false;
    }
  }

  const share = $derived(gate ? occupancy(gate) : null);
  const RANGES: { id: Range; label: () => string }[] = [
    { id: 'today', label: () => t('Today') },
    { id: 'yesterday', label: () => t('Yesterday') },
    { id: 'week', label: () => t('7 days') },
    { id: 'month', label: () => t('30 days') },
  ];
  const tabLabel = (x: Tab) => (x === 'inside' ? t('Inside now') : x === 'log' ? t('In and out log') : t('Vehicle list'));
  function hostOf(u: string): string {
    try {
      return new URL(u).host;
    } catch {
      return u;
    }
  }
</script>

<div class="gt">
    <div class="gt-head">
      <span class="app-spacer"></span>
      {#if gates.length > 1}
        <select class="vn-input gt-pick" aria-label={t('Gate')} bind:value={gateId}>
          {#each gates as g (g.id)}<option value={g.id}>{g.name}</option>{/each}
        </select>
      {/if}
      {#if gate}<button class="vn-btn vn-btn--soft" onclick={() => (editing = gate)}><Settings />{t('Gate settings')}</button>{/if}
      {#if loaded && !unsupported}<button class="vn-btn vn-btn--ghost" onclick={() => (editing = 'new')}><Plus />{t('Add a gate')}</button>{/if}
    </div>

    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}

    {#if !loaded}
      <div class="gt-wait" role="status"><LoaderCircle class="app-spin" />{t('Loading…')}</div>
    {:else if unsupported}
      <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{t('This VNVR service is too old for the vehicle log. Update VNVR on this computer.')}</div></div>
    {:else if !gate}
      <div class="gt-empty vn-card">
        <Warehouse class="gt-empty__ico" />
        <b>{t('Know which vehicles are inside')}</b>
        <p>{t('Set up a gate once: the camera at the entry, the camera at the exit. From then on VNVR reads every plate as soon as it starts, links each exit to its entry, and keeps the log. Nothing to open or start each day.')}</p>
        <ul>
          <li>{t('Company vehicles: roll call of your fleet, alerts for vehicles not on the list.')}</li>
          <li>{t('Car park: places taken, how long each vehicle stayed, the entry picture to compare at the exit.')}</li>
        </ul>
        <button class="vn-btn vn-btn--primary" onclick={() => (editing = 'new')}><Plus />{t('Set up a gate or car park')}</button>
      </div>
    {:else}
      {#if paused}
        <div class="vn-banner vn-banner--warn" role="status"><CirclePause /><div><b>{t('Monitoring is paused.')}</b> {t('No vehicle is logged until monitoring is resumed.')}</div></div>
      {:else if !gate.enabled}
        <div class="vn-banner vn-banner--warn" role="status"><CirclePause /><div>{t('Logging is off for this gate.')}</div>
          <button class="vn-btn vn-btn--soft" onclick={() => (editing = gate)}>{t('Gate settings')}</button></div>
      {/if}
      {#each gate.problems as p (p.deviceId + p.channel + p.code)}
        <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{problemText(p.code, camName(p.deviceId, p.channel))}</div>
          {#if p.code === 'no_line' && onconfigure}
            <button class="vn-btn vn-btn--soft" onclick={() => onconfigure(p.deviceId, p.channel)}>{t('Draw a line')}</button>
          {:else}
            <button class="vn-btn vn-btn--soft" onclick={() => (editing = gate)}>{t('Fix')}</button>
          {/if}
        </div>
      {/each}

      <div class="gt-kpis">
        <div class="gt-kpi gt-kpi--main">
          <span class="gt-kpi__label">{t('Inside now')}</span>
          <span class="gt-kpi__num">{gate.status.inside}{#if gate.capacity}<span class="gt-kpi__of"> / {gate.capacity}</span>{/if}</span>
          {#if share !== null}
            <div class="gt-bar gt-bar--{occupancyTone(share)}" role="meter" aria-valuemin="0" aria-valuemax={gate.capacity} aria-valuenow={gate.status.inside} aria-label={t('Places taken')}>
              <div style:width={`${Math.min(100, share * 100)}%`}></div>
            </div>
            <span class="gt-kpi__sub">{gate.status.inside >= (gate.capacity ?? 0) ? t('Full') : t('{n} places free', { n: (gate.capacity ?? 0) - gate.status.inside })}</span>
          {/if}
        </div>
        <div class="gt-kpi"><span class="gt-kpi__label">{t('In today')}</span><span class="gt-kpi__num">{gate.status.inToday}</span></div>
        <div class="gt-kpi"><span class="gt-kpi__label">{t('Out today')}</span><span class="gt-kpi__num">{gate.status.outToday}</span></div>
        <button class="gt-kpi gt-kpi--btn" class:gt-kpi--warn={gate.status.unknownInside > 0} onclick={() => { tab = 'log'; unknownOnly = true; range = 'month'; }}>
          <span class="gt-kpi__label" title={t('Vehicles not on the list that are inside now')}>{t('Not on the list')}</span><span class="gt-kpi__num">{gate.status.unknownInside}</span></button>
        <div class="gt-kpi" class:gt-kpi--warn={gate.status.overstay > 0}><span class="gt-kpi__label">{t('Stayed too long')}</span><span class="gt-kpi__num">{gate.status.overstay}</span></div>
        <div class="gt-kpi" class:gt-kpi--warn={gate.status.unread > 0}><span class="gt-kpi__label" title={t('Vehicles inside now whose plate could not be read')}>{t('Plate not read')}</span><span class="gt-kpi__num">{gate.status.unread}</span></div>
      </div>
      <p class="gt-muted">
        {gate.lanes.map((l) => `${camName(l.deviceId, l.channel)} ${l.role === 'in' ? '→ ' + t('entry') : l.role === 'out' ? '→ ' + t('exit') : '⇄'}`).join(' · ')}
        {#if gate.status.lastPass} · {t('last vehicle {time}', { time: when(gate.status.lastPass) })}{/if}
      </p>
      {#if gate.webhook?.enabled}
        {@const ws = gate.webhookStatus}
        <p class="gt-hook" class:gt-hook--bad={!!ws?.lastAt && !ws.lastOk}>
          <Send />
          {#if !ws?.lastAt}{t('Sends passes to {host}; nothing sent yet.', { host: hostOf(gate.webhook.url) })}
          {:else if ws.lastOk}{t('Sends passes to {host}: {sent} delivered, last {time}.', { host: hostOf(gate.webhook.url), sent: ws.sent, time: when(ws.lastAt) })}
          {:else}{t('Could not send to {host} at {time}: {error}', { host: hostOf(gate.webhook.url), time: when(ws.lastAt), error: t(ws.lastError ?? 'The receiving program answered with an error') })}{/if}
        </p>
      {/if}

      <div class="vn-tabs" role="tablist" aria-label={t('Vehicle log')}>
        {#each ['inside', 'log', 'fleet'] as const as x (x)}
          <button role="tab" aria-selected={tab === x} tabindex={tab === x ? 0 : -1} onclick={() => (tab = x)}>
            {tabLabel(x)}{#if x === 'inside'}<span class="gt-count">{inside.length}</span>{/if}</button>
        {/each}
      </div>

      {#if tab === 'inside'}
        {#if !inside.length}
          <p class="gt-muted">{loadingVisits ? t('Loading…') : t('No vehicle inside.')}</p>
        {:else}
          <ul class="gt-cards">
            {#each inside as v (v.id)}
              <li class="gt-card vn-card" class:gt-card--warn={!v.vehicleId || overstayed(v, gate)}>
                {#if v.inVehicleJpeg}<img data-zoom class="gt-card__pic" src={pic(v.inVehicleJpeg)} alt="" />{:else}<div class="gt-card__pic gt-card__pic--none"></div>{/if}
                <div class="gt-card__body">
                  <div class="gt-plate-row">
                    {#if v.inPlateJpeg}<img data-zoom class="gt-plate" src={pic(v.inPlateJpeg)} alt={plateText(v)} />{/if}
                    <b class="vn-mono">{plateText(v)}</b>
                  </div>
                  <span>{v.vehicleName ?? ''}{#if v.group} <span class="gt-muted">· {v.group}</span>{/if}
                    {#if v.plate && !v.vehicleId}<span class="vn-badge vn-badge--warn">{t('Not on the list')}</span>{/if}
                    {#if overstayed(v, gate)}<span class="vn-badge vn-badge--danger">{t('Stayed too long')}</span>{/if}</span>
                  <span class="gt-muted">{t('In {time}', { time: when(v.inAt) })} · {stayLength(v.inAt, undefined)}</span>
                  <div class="gt-card__tools">
                    <button class="vn-btn vn-btn--ghost" onclick={() => { fixing = v; fixText = v.plate; actionError = ''; }}><Pencil />{t('Fix plate')}</button>
                    <button class="vn-btn vn-btn--ghost" onclick={() => { closing = v; closeNote = ''; actionError = ''; }}><LogOut />{t('Mark as left')}</button>
                  </div>
                </div>
              </li>
            {/each}
          </ul>
        {/if}
      {:else if tab === 'log'}
        <div class="gt-filters">
          <div class="vn-seg" role="group" aria-label={t('Period')}>
            {#each RANGES as r (r.id)}<button aria-pressed={range === r.id} onclick={() => (range = r.id)}>{r.label()}</button>{/each}
          </div>
          <label class="gt-search"><Search /><input class="vn-input vn-input--mono" placeholder={t('Plate')} aria-label={t('Plate')} bind:value={plateQ} /></label>
          <select class="vn-input gt-state" aria-label={t('State')} value={states[0] ?? ''} onchange={(e) => (states = e.currentTarget.value ? [e.currentTarget.value as VisitState] : [])}>
            <option value="">{t('Every state')}</option>
            {#each VISIT_STATES as s (s)}<option value={s}>{visitStateLabel(s)}</option>{/each}
          </select>
          <label class="gt-check"><input type="checkbox" bind:checked={unknownOnly} />{t('Not on the list only')}</label>
          <span class="app-spacer"></span>
          <div class="gt-export" role="group" aria-label={t('Export')}>
            <button class="vn-btn vn-btn--soft" disabled={!visits.length || exporting} onclick={() => void exportLog('xlsx')}><FileSpreadsheet />{t('Export Excel')}</button>
            <button class="vn-btn vn-btn--ghost" disabled={!visits.length || exporting} onclick={() => void exportLog('csv')}><Download />CSV</button>
          </div>
        </div>
        {#if exported}<p class="gt-muted" role="status">{t('Saved {name}', { name: exported })}</p>{/if}
        {#if !visits.length}
          <p class="gt-muted">{loadingVisits ? t('Loading…') : t('No visit in this period.')}</p>
        {:else}
          <div class="gt-table-wrap">
            <table class="gt-table">
              <thead><tr><th>{t('Plate')}</th><th>{t('Vehicle')}</th><th>{t('In')}</th><th></th><th>{t('Out')}</th><th>{t('Stay')}</th><th>{t('State')}</th></tr></thead>
              <tbody>
                {#each visits as v (v.id)}
                  <tr>
                    <td>
                      <div class="gt-plate-row">
                        <b class="vn-mono">{plateText(v)}</b>
                        <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Fix plate {plate}', { plate: plateText(v) })} onclick={() => { fixing = v; fixText = v.plate; actionError = ''; }}><Pencil /></button>
                      </div>
                      {#if v.class}<span class="gt-muted">{classLabel(v.class)}</span>{/if}
                    </td>
                    <td>{v.vehicleName ?? ''}{#if v.plate && !v.vehicleId}<span class="vn-badge vn-badge--warn">{t('Not on the list')}</span>{/if}
                      {#if v.group}<div class="gt-muted">{v.group}</div>{/if}</td>
                    <td><div class="gt-pass">
                      {#if v.inAt}
                        {#if v.inVehicleJpeg}<img data-zoom class="gt-thumb" src={pic(v.inVehicleJpeg)} alt="" />{/if}
                        <div><span>{when(v.inAt)}</span><span class="gt-muted">{camName(v.inDevice, v.inChannel)}</span>
                          {#if v.inPlateJpeg}<img data-zoom class="gt-plate" src={pic(v.inPlateJpeg)} alt="" />{/if}</div>
                      {:else}<span class="gt-muted">{t('Not seen')}</span>{/if}
                    </div></td>
                    <td class="gt-arrow"><ArrowRight /></td>
                    <td><div class="gt-pass">
                      {#if v.outAt}
                        {#if v.outVehicleJpeg}<img data-zoom class="gt-thumb" src={pic(v.outVehicleJpeg)} alt="" />{/if}
                        <div><span>{when(v.outAt)}</span><span class="gt-muted">{v.state === 'closed' ? t('by {who}', { who: v.closedBy === 'local' ? t('this computer') : (v.closedBy ?? '') }) : camName(v.outDevice, v.outChannel)}</span>
                          {#if v.outPlateJpeg}<img data-zoom class="gt-plate" src={pic(v.outPlateJpeg)} alt="" />{/if}</div>
                      {:else}<span class="gt-muted">{v.state === 'inside' ? t('Still inside') : t('Not seen')}</span>{/if}
                    </div></td>
                    <td>{stayLength(v.inAt, v.outAt)}</td>
                    <td>
                      <span class="vn-badge {visitStateTone[v.state] ? `vn-badge--${visitStateTone[v.state]}` : ''}">{visitStateLabel(v.state)}</span>
                      {#if matchNote(v)}<div class="gt-muted" title={t('Plate distance {d}', { d: v.match ?? 0 })}>{matchNote(v)}</div>{/if}
                      {#if v.note}<div class="gt-muted">{v.note}</div>{/if}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
          {#if visits.length >= 300}<p class="gt-muted">{t('The 300 most recent are shown. Export CSV for all of them.')}</p>{/if}
        {/if}
      {:else}
        <GateFleet {gate} />
      {/if}
    {/if}
</div>

<GateDialog open={editing !== null} gate={editing === 'new' ? null : editing} {gates} {status} onclose={() => (editing = null)}
  onsaved={(g) => { editing = null; gateId = g.id; void loadGates(); }} ondelete={(g) => (deleting = g)} />

<Dialog open={!!deleting} size="sm" title={t('Delete {name}?', { name: deleting?.name ?? '' })} onclose={() => (deleting = null)}>
  <div class="gt-dlg">
    <p>{t('The gate and its whole log of visits are deleted. This cannot be undone. Export the log first if you need it.')}</p>
    <p class="gt-muted">{t('The cameras keep reading plates; turn plate reading off in their AI settings if no longer needed. The vehicle list is kept.')}</p>
    {#if actionError}<div class="vn-banner vn-banner--danger" role="alert"><div>{actionError}</div></div>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (deleting = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => void removeGate()}>{t('Delete gate and log')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!fixing} size="sm" title={t('Fix the plate')} onclose={() => (fixing = null)}>
  <div class="gt-dlg">
    {#if fixing?.inPlateJpeg || fixing?.outPlateJpeg}
      <div class="gt-plate-row">
        {#if fixing.inPlateJpeg}<img data-zoom class="gt-plate gt-plate--lg" src={pic(fixing.inPlateJpeg)} alt={t('Entry')} />{/if}
        {#if fixing.outPlateJpeg}<img data-zoom class="gt-plate gt-plate--lg" src={pic(fixing.outPlateJpeg)} alt={t('Exit')} />{/if}
      </div>
    {/if}
    <div class="vn-field">
      <label for="gt-fix">{t('Plate')}</label>
      <input id="gt-fix" class="vn-input vn-input--mono" maxlength="16" bind:value={fixText} />
      <span class="vn-field__help">{t('Read as {plate}. The visit is linked to the vehicle list again with the new plate.', { plate: fixing ? plateText(fixing) : '' })}</span>
    </div>
    {#if actionError}<div class="vn-banner vn-banner--danger" role="alert"><div>{actionError}</div></div>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (fixing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy || normalizePlate(fixText).length < 4 || normalizePlate(fixText) === fixing?.plate} onclick={() => void fix()}>
      {t('Save {plate}', { plate: normalizePlate(fixText) ? displayPlate(normalizePlate(fixText)) : '' })}</button>
  {/snippet}
</Dialog>

<Dialog open={!!closing} size="sm" title={t('Mark {plate} as left?', { plate: closing ? plateText(closing) : '' })} onclose={() => (closing = null)}>
  <div class="gt-dlg">
    <p>{t('Use this when the exit camera missed the vehicle. The visit ends now, is marked "closed by hand", and no longer counts as inside.')}</p>
    <div class="vn-field">
      <label for="gt-note">{t('Note')}</label>
      <input id="gt-note" class="vn-input" maxlength="200" placeholder={t('e.g. left by the back gate')} bind:value={closeNote} />
    </div>
    <p class="gt-muted">{t('The change is written to the audit log.')}</p>
    {#if actionError}<div class="vn-banner vn-banner--danger" role="alert"><div>{actionError}</div></div>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (closing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void close()}>{t('Mark as left')}</button>
  {/snippet}
</Dialog>

<style>
  .gt-hook { display: flex; align-items: center; gap: var(--space-2); margin: 0; font-size: 13px; color: var(--ink-muted); }
  .gt-hook :global(svg) { width: 14px; height: 14px; flex: none; }
  .gt-hook--bad { color: var(--danger); }
  .gt { display: flex; flex-direction: column; gap: var(--space-4); }
  .gt-head { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .gt-pick { width: auto; min-width: 16ch; }
  .gt-wait { display: flex; gap: var(--space-2); align-items: center; color: var(--ink-muted); }
  .gt-muted { color: var(--ink-muted); font-size: 12px; margin: 0; }
  .gt-empty { display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-3); }
  .gt-empty p, .gt-empty ul { margin: 0; color: var(--ink-muted); }
  .gt-empty :global(.gt-empty__ico) { width: 40px; height: 40px; color: var(--brand); }

  .gt-kpis { display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); gap: var(--space-3); }
  .gt-kpi { display: flex; flex-direction: column; gap: 4px; padding: var(--space-3) var(--space-4); border-radius: var(--radius-lg); background: var(--bg-100); box-shadow: inset 0 0 0 1px var(--line-100); text-align: left; font: inherit; color: inherit; }
  .gt-kpi--btn { cursor: pointer; border: 0; }
  .gt-kpi--btn:hover { box-shadow: inset 0 0 0 1px var(--brand); }
  .gt-kpi--warn .gt-kpi__num { color: var(--warn); }
  .gt-kpi__label { font-size: 12px; color: var(--ink-muted); }
  .gt-kpi__num { font-size: 26px; font-weight: 700; line-height: 32px; font-variant-numeric: tabular-nums; }
  .gt-kpi__of { font-size: 16px; color: var(--ink-muted); font-weight: 500; }
  .gt-kpi__sub { font-size: 12px; color: var(--ink-muted); }
  .gt-bar { height: 6px; border-radius: 3px; background: var(--bg-200); overflow: hidden; }
  .gt-bar > div { height: 100%; border-radius: 3px; background: var(--brand); }
  .gt-bar--ok > div { background: var(--ok); }
  .gt-bar--warn > div { background: var(--warn); }
  .gt-bar--danger > div { background: var(--danger); }
  .gt-count { display: inline-block; min-width: 16px; padding: 0 4px; margin-left: 5px; box-sizing: border-box; border-radius: 8px; background: var(--brand-fill); color: var(--on-brand-fill); font-size: 11px; font-weight: 700; line-height: 16px; text-align: center; vertical-align: 1px; font-variant-numeric: tabular-nums; }

  .gt-cards { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); gap: var(--space-3); }
  .gt-card { display: flex; gap: var(--space-3); padding: var(--space-3); }
  .gt-card--warn { box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--warn) 50%, transparent); }
  .gt-card__pic { width: 120px; height: 90px; object-fit: cover; border-radius: var(--radius-md); flex: none; background: var(--bg-200); }
  .gt-card__body { display: flex; flex-direction: column; gap: 4px; min-width: 0; font-size: 13px; }
  .gt-card__tools { display: flex; gap: var(--space-1); flex-wrap: wrap; margin-top: auto; }
  .gt-plate-row { display: flex; align-items: center; gap: var(--space-2); flex-wrap: wrap; }
  .gt-plate { height: 20px; border-radius: 3px; display: block; }
  .gt-plate--lg { height: 48px; }

  .gt-filters { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .gt-export { display: inline-flex; gap: var(--space-1); }
  .gt-search { display: inline-flex; align-items: center; gap: 6px; }
  .gt-search .vn-input { width: 16ch; }
  .gt-state { width: auto; }
  .gt-check { display: inline-flex; gap: 6px; align-items: center; font-size: 13px; }
  .gt-table-wrap { overflow-x: auto; }
  .gt-table { width: 100%; border-collapse: collapse; font-size: 13px; }
  .gt-table th { text-align: left; font-size: 12px; font-weight: 600; color: var(--ink-muted); padding: 6px 8px; border-bottom: 1px solid var(--line-100); white-space: nowrap; }
  .gt-table td:first-child .gt-plate-row { flex-wrap: nowrap; white-space: nowrap; }
  .gt-table td:last-child { min-width: 120px; }
  .gt-table td { padding: 8px 6px; border-bottom: 1px solid var(--line-100); vertical-align: top; }
  .gt-table td > .gt-muted, .gt-table td div.gt-muted { display: block; }
  .gt-pass { display: flex; gap: var(--space-2); }
  .gt-pass > div { display: flex; flex-direction: column; gap: 2px; }
  .gt-thumb { width: 56px; height: 42px; object-fit: cover; border-radius: var(--radius-sm); flex: none; }
  .gt-arrow { color: var(--ink-subtle); width: 20px; padding-top: 22px !important; }
  .gt-arrow :global(svg) { width: 16px; height: 16px; }
  .gt-dlg { display: flex; flex-direction: column; gap: var(--space-3); }
  .gt-dlg p { margin: 0; }
  @media (max-width: 1100px) { .gt-kpis { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
</style>
