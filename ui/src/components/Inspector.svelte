<script lang="ts" module>
  export type InspectorSection = 'properties' | 'actions' | 'record' | 'ai' | 'alerts' | 'security' | 'ptz';
</script>

<script lang="ts">
  import { modelName } from '../lib/ai-text.ts';
  // Right panel: properties, actions and PTZ of the selected channel.
  // It stays open when the selection changes; only its toggles close it.
  // Embedded (the camera detail tabs under a maximized camera) it shows only
  // the sections asked for, of the camera given, without its own header.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { saveSnapshot } from '../lib/snapshot.ts';
  import { VENDOR_LABELS, cloudProvider, deviceAddress } from '../lib/device-form.ts';
  import type { StreamInfo, StreamKind } from '../core/index.ts';
  import DecodingChoice from './DecodingChoice.svelte';
  import { reportOf } from '../lib/video/reports.ts';
  import { copyText } from '../lib/clipboard.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import ClipboardCopy from '@lucide/svelte/icons/clipboard-copy';
  import PtzControl from './PtzControl.svelte';
  import SecuritySection from './SecuritySection.svelte';
  import PanelRightClose from '@lucide/svelte/icons/panel-right-close';
  import Info from '@lucide/svelte/icons/info';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import MousePointerClick from '@lucide/svelte/icons/mouse-pointer-click';
  import Camera from '@lucide/svelte/icons/camera';
  import Maximize2 from '@lucide/svelte/icons/maximize-2';
  import Minimize2 from '@lucide/svelte/icons/minimize-2';
  import Move from '@lucide/svelte/icons/move';
  import Zap from '@lucide/svelte/icons/zap';
  import User from '@lucide/svelte/icons/user';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ScanEye from '@lucide/svelte/icons/scan-eye';
  import type { AISettings, LocalRecordingMode, LocalRecordingPatch, LocalRecordingSettings } from '../core/index.ts';
  import HardDriveDownload from '@lucide/svelte/icons/hard-drive-download';
  import CalendarClock from '@lucide/svelte/icons/calendar-clock';
  import EventsOffNote from './EventsOffNote.svelte';
  import ScheduleDialog from './ScheduleDialog.svelte';
  import { counts, usesEvents } from '../lib/schedule.ts';
  import { kindLabel } from '../lib/event-labels.ts';
  import AIChannelDialog from './AIChannelDialog.svelte';
  import AlertRuleDialog from './AlertRuleDialog.svelte';
  import BellRing from '@lucide/svelte/icons/bell-ring';
  import NotifyMissing from './NotifyMissing.svelte';
  import { alertsAny, DEVICE_CHANNEL, partFor } from '../lib/alert-rules.ts';
  import { partSummary } from '../lib/alert-text.ts';
  import type { AlertPart, AlertScope, StoredAlertRule } from '../core/index.ts';
  import type { ChannelKey } from '../lib/wall.ts';

  let { channelKey, only, embedded = false }: { channelKey?: ChannelKey; only?: InspectorSection[]; embedded?: boolean } = $props();
  const show = (s: InspectorSection) => !only || only.includes(s);

  const key = $derived(channelKey ?? app.selected);
  const target = $derived(app.lookup(key));
  const device = $derived(target.device);
  const channel = $derived(target.channel);
  /** Devices watching this camera through this Hub right now. */
  const viewers = $derived(device && channel ? app.remoteViewers(device.id, channel.index) : []);
  const stream = $derived<StreamKind>(key ? app.streamOf(key) : 'sub');
  const status = $derived(key ? app.liveStatus[key] : undefined);

  // Per-camera alert rule and the dialogs: camera
  // alerts sit in their own section, AI alerts in the AI section.
  let rules = $state<StoredAlertRule[] | null>(null);
  let aiDialog = $state(false);
  let ruleDialog = $state<{ channel: number; scope: AlertScope } | null>(null);
  function loadRules() {
    app.core?.alertRules().then((r) => (rules = r), () => (rules = null)); // an older core: no section
  }
  $effect(() => {
    void key;
    if (app.core) loadRules();
  });
  const camRule = $derived(rules && target.device && target.channel ? partFor(rules, target.device.id, target.channel.index, 'camera') : null);
  const aiRule = $derived(rules && target.device && target.channel ? partFor(rules, target.device.id, target.channel.index, 'ai') : null);
  const alerting = $derived(!!rules && !!target.device && !!target.channel && alertsAny(rules, target.device.id, target.channel.index));
  /** "No alerts" / "Same as the recorder: …" / the camera's own summary. */
  function ruleLine(r: { part: AlertPart | null; from: 'channel' | 'device' | 'none' }, zoneName?: (id: string) => string): string {
    if (r.from === 'none') return t('No alerts for this camera.');
    if (r.from === 'device') return t('Same as the recorder: {summary}', { summary: partSummary(r.part) });
    return partSummary(r.part, zoneName);
  }

  let actionError = $state('');
  let saving = $state(false);
  $effect(() => {
    void key;
    actionError = '';
  });

  // VNVR's own person/vehicle detection for the selected channel.
  let ai = $state<AISettings | null>(null);
  let aiBusy = $state(false);
  let aiError = $state('');
  $effect(() => {
    const d = device?.id;
    const ch = channel?.index;
    ai = null;
    aiError = '';
    if (!d || !ch || !app.core) return;
    let gone = false;
    const load = () =>
      app.core!.getAISettings(d, ch).then(
        (r) => { if (!gone) ai = r; },
        () => { if (!gone) ai = null; }, // an older core without AI: hide the switch
      );
    void load();
    // The first time AI is turned on, the core fetches its files: follow it.
    const off = app.core.onAIDownload((p) => {
      if (gone || !ai) return;
      if (p.state === 'done') void load();
      else ai = { ...ai, download: p };
    });
    return () => { gone = true; off(); };
  });

  // Recording on this computer, in parallel with the recorder.
  let rec = $state<LocalRecordingSettings | null>(null);
  let recBusy = $state(false);
  let recError = $state('');
  $effect(() => {
    const d = device?.id;
    const ch = channel?.index;
    rec = null;
    recError = '';
    if (!d || !ch || !app.core) return;
    let gone = false;
    const load = () =>
      app.core!.getLocalRecording(d, ch).then(
        (r) => { if (!gone) rec = r; },
        () => { if (!gone) rec = null; }, // a core without recording: hide the section
      );
    void load();
    // The state (recording, reconnecting, bitrate) changes on its own.
    const id = setInterval(() => { if (rec?.enabled) void load(); }, 5000);
    return () => { gone = true; clearInterval(id); };
  });

  async function setRec(on: boolean, change?: StreamKind | LocalRecordingPatch): Promise<boolean> {
    if (!device || !channel || !app.core) return false;
    recBusy = true;
    recError = '';
    try {
      rec = await app.core.setLocalRecording(device.id, channel.index, on, change);
      void app.loadRecording();
      return true;
    } catch (e) {
      recError = errorText(e);
      return false;
    } finally {
      recBusy = false;
    }
  }

  // Schedule and event settings open in a dialog; Schedule is chosen when
  // the dialog is saved, so a cancelled dialog leaves the mode as it was.
  let schedOpen = $state<'schedule' | 'events' | null>(null);
  function pickMode(m: LocalRecordingMode) {
    if (m === 'schedule') schedOpen = 'schedule';
    else void setRec(true, { mode: m });
  }
  async function saveSchedule(patch: LocalRecordingPatch) {
    if (await setRec(true, patch)) schedOpen = null;
  }
  const schedSummary = (r: LocalRecordingSettings) => {
    const c = counts(r.schedule);
    return t('{continuous} h continuous and {events} h events only a week.', { continuous: c.c, events: c.e });
  };
  const eventSummary = (r: LocalRecordingSettings) =>
    r.eventKinds.length
      ? t('{kinds}: from {pre} s before to {post} s after.', { kinds: r.eventKinds.map(kindLabel).join(', '), pre: r.preSeconds, post: r.postSeconds })
      : t('No event chosen: nothing is recorded in event hours.');

  const recState = (r: LocalRecordingSettings) => {
    const mbps = r.bitrate ? (r.bitrate / 1e6).toFixed(1) : '';
    switch (r.state) {
      case 'recording': return mbps ? t('Recording · {rate} Mb/s', { rate: mbps }) : t('Recording now');
      case 'starting': return t('Starting…');
      case 'retrying': return r.error ? t('Reconnecting: {error}', { error: t(r.error) }) : t('Reconnecting…');
      case 'paused': return t('Paused: the disk is almost full.');
      case 'waiting': return t('Waiting for an event');
      case 'idle': return t('Off this hour by the schedule');
      default: return '';
    }
  };

  async function retryDownload() {
    if (!app.core || !ai) return;
    aiError = '';
    try {
      const p = await app.core.downloadAI();
      ai = { ...ai, download: p };
    } catch (e) {
      aiError = errorText(e);
    }
  }

  const mb = (n: number) => (n / 1e6).toFixed(n >= 1e7 ? 0 : 1);

  async function setAI(on: boolean) {
    if (!device || !channel || !app.core) return;
    aiBusy = true;
    aiError = '';
    try {
      ai = await app.core.setAISettings(device.id, channel.index, on);
    } catch (e) {
      aiError = errorText(e);
    } finally {
      aiBusy = false;
    }
  }

  const streamText = (s: StreamInfo) =>
    [s.codec === 'h265' ? 'H.265' : s.codec === 'h264' ? 'H.264' : '', s.width && s.height ? `${s.width}×${s.height}` : ''].filter(Boolean).join(' · ') || '—';

  async function snapshot() {
    if (!device || !channel) return;
    saving = true;
    actionError = '';
    try {
      await saveSnapshot(device.id, channel.index);
    } catch (e) {
      actionError = errorText(e);
    } finally {
      saving = false;
    }
  }

  async function copyReport(of: ChannelKey) {
    const text = reportOf(of);
    if (!text) return toast(t('This camera has no video to report on right now.'), { kind: 'danger' });
    await copyText(text);
    toast(t('Report copied. Send it to the VNVR team by Zalo or email.'));
  }
</script>

<div class="app-inspector" class:app-inspector--embedded={embedded}>
  {#if !embedded}
  <div class="app-inspector__head">
    <span class="vn-text-heading">{t('Details')}</span>
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Hide details')} title={t('Hide details')} onclick={() => app.setInspectorOpen(false)}>
      <PanelRightClose />
    </button>
  </div>
  {/if}

  {#if device && channel && key}
    <div class="app-inspector__body">
      {#if show('properties') && (embedded || !(app.page === 'live' && app.infoBelow))}
      <section class="vn-section">
        <div class="vn-section__head"><Info class="vn-ico--lg" /><h2>{t('Properties')}</h2></div>
        <div class="vn-card">
          <div class="vn-card__title app-inspector__title">
            <span class="app-inspector__name" title={channel.name}>{channel.name}</span>
            {#if !channel.online || status === 'offline'}
              <span class="vn-badge vn-badge--warn"><span class="vn-badge__dot"></span>{t('Signal lost')}</span>
            {:else if status === 'reconnecting'}
              <span class="vn-badge vn-badge--warn"><LoaderCircle class="app-spin app-badge__spin" />{t('Reconnecting…')}</span>
            {:else if status === 'playing'}
              <span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('Online')}</span>
            {:else}
              <span class="vn-badge vn-badge--brand"><LoaderCircle class="app-spin app-badge__spin" />{t('Connecting…')}</span>
            {/if}
          </div>
          <dl class="vn-grid" style:margin="0">
            <div class="vn-kv"><dt>{t('Channel')}</dt><dd class="vn-mono">CH{String(channel.index).padStart(2, '0')}</dd></div>
            <div class="vn-kv"><dt>{t('Device')}</dt><dd title={device.name}>{device.name}</dd></div>
            <div class="vn-kv"><dt>{t('Vendor')}</dt><dd>{t(VENDOR_LABELS[device.info.vendor])}</dd></div>
            <div class="vn-kv"><dt>{t('Model')}</dt><dd>{device.info.model ?? '—'}</dd></div>
            {#if device.remote}
              <div class="vn-kv"><dt>{t('Hub')}</dt><dd>{device.remote.hubName}</dd></div>
            {:else}
              <div class="vn-kv app-kv--wide"><dt>{t('Address')}</dt><dd class:vn-mono={!deviceAddress(device, t).cloud}>{deviceAddress(device, t).text}</dd></div>
            {/if}
            <div class="vn-kv"><dt>{t('Showing')}</dt><dd>{stream === 'main' ? t('Main stream') : t('Sub stream')}</dd></div>
            <div class="vn-kv app-kv--wide"><dt>{t('Main stream')}</dt><dd class="vn-mono">{streamText(channel.main)}</dd></div>
            <div class="vn-kv app-kv--wide"><dt>{t('Sub stream')}</dt><dd class="vn-mono">{streamText(channel.sub)}</dd></div>
            {#if viewers.length}
              <div class="vn-kv"><dt>{t('Watching')}</dt><dd class="app-viewers" title={viewers.map((v) => v.name).join(', ')}>{viewers.length}<User size={14} aria-hidden="true" /></dd></div>
            {/if}
          </dl>
          {#if !device.remote && cloudProvider(device.link)}
            <p class="app-cloud-note"><Info size={14} />{t('Reached through the maker’s P2P service.')}</p>
          {/if}
        </div>
      </section>
      {/if}

      {#if show('actions')}
      <section class="vn-section">
        <div class="vn-section__head"><Zap class="vn-ico--lg" /><h2>{t('Actions')}</h2></div>
        <div class="vn-card">
          <div class="app-setting">
            <div class="app-setting__label" id="insp-stream"><b>{t('Stream')}</b><span>{t('Sub uses less bandwidth; main has full resolution.')}</span></div>
            <div class="vn-seg" role="group" aria-labelledby="insp-stream">
              <button aria-pressed={stream === 'main'} onclick={() => app.setStream(key, 'main')} title={t('Main stream, full resolution')}>{t('HD')}</button>
              <button aria-pressed={stream === 'sub'} onclick={() => app.setStream(key, 'sub')} title={t('Sub stream, lower resolution')}>{t('SD')}</button>
            </div>
          </div>
          <DecodingChoice channelKey={key} />
          <div class="app-setting">
            <div class="app-setting__label"><b>{t('Video report')}</b><span>{t('If the video misbehaves, copy this and send it to the VNVR team.')}</span></div>
            <button class="vn-btn vn-btn--sm" onclick={() => void copyReport(key)}><ClipboardCopy size={14} />{t('Copy report')}</button>
          </div>
          <div class="app-actions">
            <!-- Maximized, the detail's tab row has it. -->
            {#if !embedded}<button class="vn-btn" disabled={saving || !channel.online} onclick={snapshot}><Camera />{t('Snapshot')}</button>{/if}
            <button class="vn-btn" onclick={() => app.toggleMaximize(key)}>
              {#if app.maximized}<Minimize2 />{t('Back to the grid')}{:else}<Maximize2 />{t('Single view')}{/if}
            </button>
            {#if !device.remote && !device.link && device.info.vendor !== 'rtsp'}
              <button class="vn-btn" onclick={() => app.openConfig(device.id, channel.index)} title={t('Network, time, video and password of the device')}><SlidersHorizontal />{t('Configure device')}</button>
            {/if}
          </div>
          {#if actionError}<div class="vn-banner vn-banner--danger" role="alert"><div>{actionError}</div></div>{/if}
        </div>
      </section>
      {/if}

      {#if rec && show('record')}
        <section class="vn-section">
          <div class="vn-section__head"><HardDriveDownload class="vn-ico--lg" /><h2>{t('Record on this computer')}</h2></div>
          <div class="vn-card">
            <div class="app-setting">
              <div class="app-setting__label" id="insp-rec"><b>{t('Record this camera')}</b><span>{t('Keeps its own copy, in parallel with the recorder.')}</span></div>
              <label class="vn-switch">
                <input type="checkbox" aria-labelledby="insp-rec" checked={rec.enabled} disabled={recBusy} onchange={(e) => void setRec(e.currentTarget.checked)} />
                <span class="vn-switch__track"></span>
              </label>
            </div>
            {#if rec.enabled}
              <div class="app-setting">
                <div class="app-setting__label" id="insp-rec-stream"><b>{t('Quality')}</b><span>{t('HD keeps full detail; SD takes about a fifth of the space.')}</span></div>
                <div class="vn-seg" role="group" aria-labelledby="insp-rec-stream">
                  <button aria-pressed={rec.stream === 'main'} disabled={recBusy} onclick={() => void setRec(true, 'main')}>{t('HD')}</button>
                  <button aria-pressed={rec.stream === 'sub'} disabled={recBusy} onclick={() => void setRec(true, 'sub')}>{t('SD')}</button>
                </div>
              </div>
              <div class="app-setting app-setting--stack">
                <div class="app-setting__label" id="insp-rec-mode"><b>{t('When')}</b></div>
                <div class="vn-seg app-rec-modes" role="group" aria-labelledby="insp-rec-mode">
                  <button aria-pressed={rec.mode === 'continuous'} disabled={recBusy} onclick={() => pickMode('continuous')}>{t('Always')}</button>
                  <button aria-pressed={rec.mode === 'schedule'} disabled={recBusy} onclick={() => pickMode('schedule')}>{t('Schedule')}</button>
                  <button aria-pressed={rec.mode === 'events'} disabled={recBusy} onclick={() => pickMode('events')}>{t('Events')}</button>
                </div>
              </div>
              {#if rec.mode !== 'continuous'}
                <div class="app-rec-mode">
                  <p class="app-inspector__note">
                    {rec.mode === 'schedule' ? schedSummary(rec) : eventSummary(rec)}
                    {#if rec.mode === 'schedule' && rec.schedule.includes('e')}{' '}{eventSummary(rec)}{/if}
                  </p>
                  <button class="vn-btn vn-btn--soft" disabled={recBusy} onclick={() => (schedOpen = rec!.mode === 'schedule' ? 'schedule' : 'events')}>
                    <CalendarClock />{rec.mode === 'schedule' ? t('Edit schedule') : t('Event settings')}
                  </button>
                </div>
              {/if}
              {#if usesEvents(rec)}
                <EventsOffNote compact deviceIds={[device.id]} text={t('Only what VNVR’s AI sees starts a recording.')} />
              {/if}
              {#if app.recording && !app.recording.enabled}
                <p class="app-inspector__note">{t('Recording on this computer is off.')} <button class="app-link" onclick={() => app.openSettings('recording')}>{t('Turn it on in Settings')}</button></p>
              {/if}
              {#if recState(rec)}
                <p class="app-inspector__note app-rec-state app-rec-state--{rec.state}"><span class="app-rec-state__dot"></span>{recState(rec)}</p>
              {/if}
            {/if}
            {#if recError && !schedOpen}<div class="vn-banner vn-banner--danger" role="alert"><div>{recError}</div></div>{/if}
          </div>
        </section>
        <ScheduleDialog
          open={schedOpen !== null}
          mode={schedOpen ?? 'schedule'}
          settings={rec}
          busy={recBusy}
          error={schedOpen ? recError : ''}
          onclose={() => { schedOpen = null; recError = ''; }}
          onsave={(p) => void saveSchedule(p)}
        />
      {/if}

      {#if ai && show('ai')}
        <section class="vn-section">
          <div class="vn-section__head"><ScanEye class="vn-ico--lg" /><h2>{t('AI detection')}</h2></div>
          <div class="vn-card">
            <div class="app-setting">
              <div class="app-setting__label" id="insp-ai"><b>{t('Detect people and vehicles')}</b><span>{t('Runs on this computer. Saves a picture of each event.')}</span></div>
              <label class="vn-switch">
                <input type="checkbox" aria-labelledby="insp-ai" checked={ai.enabled} disabled={aiBusy} onchange={(e) => void setAI(e.currentTarget.checked)} />
                <span class="vn-switch__track"></span>
              </label>
            </div>
            {#if ai.detector}
              <div class="vn-kv"><dt>{t('AI model')}</dt><dd>{(ai.detectors ?? [ai.detector]).map((d) => modelName(d, ai?.model)).join(', ')}</dd></div>
            {/if}
            {#if ai.download && ai.download.state === 'downloading'}
              {@const d = ai.download}
              <div class="app-ai-dl" role="status">
                <div class="app-ai-dl__row">
                  <span>{t('Downloading AI files…')}</span>
                  <span class="app-ai-dl__num">{d.total ? t('{done} of {total} MB', { done: mb(d.received), total: mb(d.total) }) : ''}</span>
                </div>
                <div class="app-ai-dl__bar"><div style:width={`${d.total ? Math.min(100, (d.received / d.total) * 100) : 4}%`}></div></div>
              </div>
            {:else if ai.download && ai.download.state === 'failed'}
              <div class="vn-banner vn-banner--danger" role="alert">
                <div>{t('The AI files could not be downloaded. Check the internet connection.')}</div>
                <button class="vn-btn vn-btn--soft" onclick={retryDownload}>{t('Try again')}</button>
              </div>
            {:else if ai.download && !ai.enabled}
              <p class="app-inspector__note">{t('The first time, about 75 MB of AI files are downloaded.')}</p>
            {:else if ai.enabled && !ai.available}
              <p class="app-inspector__note">{t('AI detection is not available on this computer.')}</p>
            {:else if ai.enabled && ai.error}
              <p class="app-inspector__note">{t('AI detection stopped: {error}', { error: ai.error })}</p>
            {/if}
            {#if aiError}<div class="vn-banner vn-banner--danger" role="alert"><div>{aiError}</div></div>{/if}
            {#if !device.remote}
              <button class="vn-btn app-inspector__more" onclick={() => (aiDialog = true)}><SlidersHorizontal />{t('AI settings…')}</button>
              {#if ai.config?.zones?.length || ai.config?.kinds?.length}
                <p class="app-inspector__note">
                  {t('{zones, plural, =0 {Whole picture} one {# zone} other {# zones}} · {kinds}', {
                    zones: ai.config.zones.length,
                    kinds: ai.config.kinds.length ? t('{count, plural, one {# kind} other {# kinds}}', { count: ai.config.kinds.length }) : t('every kind'),
                  })}
                </p>
              {/if}
              {#if aiRule}
                <div class="app-inspector__alert">
                  <div><b>{t('AI alerts')}</b><span>{ruleLine(aiRule, (id) => ai?.config?.zones.find((z) => z.id === id)?.name || id)}</span></div>
                  <button class="vn-btn vn-btn--ghost" onclick={() => (ruleDialog = { channel: channel.index, scope: 'ai' })}><BellRing />{t('Edit…')}</button>
                </div>
              {/if}
            {/if}
          </div>
        </section>
      {/if}

      {#if !device.remote && (show('alerts') || show('ai'))}
        <AIChannelDialog open={aiDialog} deviceId={device.id} channel={channel.index} onclose={() => (aiDialog = false)} onsaved={() => { loadRules(); app.core?.getAISettings(device.id, channel.index).then((r) => (ai = r), () => {}); }} />
        {#if ruleDialog !== null}
          <AlertRuleDialog open deviceId={device.id} channel={ruleDialog.channel} scope={ruleDialog.scope} onclose={() => (ruleDialog = null)} onsaved={loadRules} />
        {/if}
      {/if}

      {#if rules && camRule && !device.remote && show('alerts')}
        <section class="vn-section">
          <div class="vn-section__head"><BellRing class="vn-ico--lg" /><h2>{t('Camera alerts')}</h2></div>
          <div class="vn-card">
            <p class="app-inspector__note">{t('When the camera is covered or moved, loses video, or the recorder reports motion or line crossing.')}</p>
            <p class="app-inspector__note">{ruleLine(camRule)}</p>
            <div class="app-inline">
              <button class="vn-btn" onclick={() => (ruleDialog = { channel: channel.index, scope: 'camera' })}>{t('Edit alerts…')}</button>
              {#if device.channels.length > 1}
                <button class="vn-btn vn-btn--ghost" onclick={() => (ruleDialog = { channel: DEVICE_CHANNEL, scope: 'camera' })}>{t('Recorder default…')}</button>
              {/if}
            </div>
            {#if camRule.part?.enabled}<EventsOffNote compact deviceIds={[device.id]} text={t('These alerts are not sent.')} />{/if}
            {#if alerting}<NotifyMissing compact />{/if}
          </div>
        </section>
      {/if}

      {#if !device.remote && show('security')}
        <SecuritySection {device} />
      {/if}

      {#if channel.hasPtz && show('ptz')}
        <section class="vn-section">
          <div class="vn-section__head"><Move class="vn-ico--lg" /><h2>{t('Control (PTZ)')}</h2></div>
          <div class="vn-card">
            {#if app.ptzUnavailable[key]}
              <p class="app-inspector__note">{t('PTZ control is not available for this device yet. It comes with a later version of the VNVR service.')}</p>
            {:else if !channel.online}
              <p class="app-inspector__note">{t('PTZ control returns when the camera is back online.')}</p>
            {:else}
              {#key key}<PtzControl {device} {channel} channelKey={key} />{/key}
              <p class="app-inspector__note">{t('Hold a button to move. On the wall, arrow keys pan and tilt and + / - zoom the selected camera.')}</p>
            {/if}
          </div>
        </section>
      {/if}
    </div>
  {:else if !embedded}
    <div class="app-inspector__empty">
      <MousePointerClick class="vn-ico--lg" />
      <p>{t('Select a camera to see its details')}</p>
    </div>
  {/if}
</div>

<style>
  .app-cloud-note { display: flex; gap: var(--space-2); align-items: flex-start; margin: var(--space-3) 0 0; font-size: 12px; line-height: 16px; color: var(--ink-muted); }
  .app-cloud-note :global(svg) { flex: none; margin-top: 1px; }
  .app-inspector__more { margin-top: var(--space-3); }
  .app-inspector__alert { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); margin-top: var(--space-3); padding-top: var(--space-3); border-top: 1px solid var(--line-100); }
  .app-inspector__alert div { display: flex; flex-direction: column; gap: 2px; min-width: 0; font-size: 13px; color: var(--ink-muted); }
  .app-inspector__alert b { font-size: 14px; font-weight: 500; color: var(--ink); }
</style>
