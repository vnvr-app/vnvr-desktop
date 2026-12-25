<script lang="ts">
  // Settings > Customer setup: for someone setting VNVR up for a customer.
  // One shared login for many devices (kept only in the service's memory),
  // bulk add from a scan, a site checklist, and the handover to the owner.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { mine } from '../lib/site/papers.svelte.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { bulkStateLabel, bulkStateTone, driftText, patternName } from '../lib/installer.ts';
  import { VENDOR_LABELS } from '../lib/device-form.ts';
  import { RpcError } from '../core/client.ts';
  import type { BulkJob, Checklist, ChecklistDevice, Found, InstallerStatus } from '../core/index.ts';
  import HandoverDialog from './HandoverDialog.svelte';
  import HardHat from '@lucide/svelte/icons/hard-hat';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import ListChecks from '@lucide/svelte/icons/list-checks';
  import Handshake from '@lucide/svelte/icons/handshake';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';

  let st = $state<InstallerStatus | null>(null);
  let unavailable = $state(false);
  let busy = $state(false);
  let error = $state('');
  let name = $state('');

  $effect(() => {
    if (!app.core) return;
    let gone = false;
    app.core.installerStatus().then(
      (s) => {
        if (gone) return;
        st = s;
        name = s.name ?? '';
        // Not asked twice: the name kept under Installer, until another is typed here.
        if (!name) void mine.load().then(() => { if (!gone && !name) name = mine.profile.name; }, () => undefined);
        if (s.bulk) job = s.bulk;
      },
      () => { if (!gone) unavailable = true; },
    );
    const off1 = app.core.onInstaller((s) => (st = s));
    const off2 = app.core.onBulk((j) => {
      job = j;
      if (!j.running) void app.reloadDevices();
    });
    return () => { gone = true; off1(); off2(); };
  });

  async function setMode(enabled: boolean) {
    busy = true;
    error = '';
    try {
      st = await app.core!.setInstaller(enabled, name.trim());
      if (!enabled) {
        username = '';
        password = '';
      }
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  async function saveName() {
    if (!st || name.trim() === (st.name ?? '')) return;
    try {
      st = await app.core!.setInstaller(st.enabled, name.trim());
    } catch (e) {
      error = errorText(e);
    }
  }

  // ---- Shared login ----
  let username = $state('admin');
  let password = $state('');
  let showPw = $state(false);
  async function saveLogin(clear = false) {
    busy = true;
    error = '';
    try {
      st = await app.core!.setInstallerCredentials(clear ? '' : username.trim(), clear ? '' : password);
      password = '';
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  // ---- Bulk add ----
  let found = $state<Found[]>([]);
  let scanning = $state(false);
  let scanned = $state(false);
  let picked = $state<Set<string>>(new Set());
  let pattern = $state('Cam {nn}');
  let startNumber = $state(1);
  let job = $state<BulkJob | null>(null);
  const keyOf = (f: Found) => `${f.host}:${f.port ?? 80}`;
  const added = (f: Found) => app.devices.some((d) => !d.remote && d.host === f.host && d.port === (f.port ?? 80));
  const choices = $derived(found.filter((f) => !added(f)));

  async function scan() {
    scanning = true;
    error = '';
    try {
      found = (await app.core!.scan(4000)).filter((f) => !f.hub);
      picked = new Set(found.filter((f) => !added(f) && f.activated !== false).map(keyOf));
    } catch (e) {
      error = errorText(e);
    } finally {
      scanning = false;
      scanned = true;
    }
  }

  function toggle(f: Found, on: boolean) {
    const next = new Set(picked);
    if (on) next.add(keyOf(f));
    else next.delete(keyOf(f));
    picked = next;
  }

  async function addPicked() {
    const items = choices.filter((f) => picked.has(keyOf(f))).map((f) => ({ host: f.host, port: f.port, vendor: f.vendor }));
    if (!items.length) return;
    busy = true;
    error = '';
    try {
      job = await app.core!.bulkAdd({ devices: items, namePattern: pattern.trim() || undefined, startNumber });
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  const resultError = (code?: number, message?: string) => errorText(new RpcError(code ?? 0, message ?? ''));

  // ---- Checklist ----
  let checklist = $state<Checklist | null>(null);
  let checking = $state(false);
  let syncing = $state<string | null>(null);
  async function runChecklist() {
    checking = true;
    error = '';
    try {
      checklist = await app.core!.checklist();
    } catch (e) {
      error = errorText(e);
    } finally {
      checking = false;
    }
  }

  async function syncTime(d: ChecklistDevice) {
    syncing = d.deviceId;
    try {
      const t2 = await app.core!.syncDeviceTime(d.deviceId);
      if (checklist) checklist = { ...checklist, devices: checklist.devices.map((x) => (x.deviceId === d.deviceId ? { ...x, time: t2 } : x)) };
      toast(t('Time set on {name}.', { name: d.name }));
    } catch (e) {
      toast(errorText(e), { kind: 'danger' });
    } finally {
      syncing = null;
    }
  }

  const deviceOk = (d: ChecklistDevice) =>
    d.reachable && d.channelsOnline === d.channelsTotal && (!d.time || d.time.ok) && (d.recordingOnComputer > 0 || d.deviceFootage > 0 || d.deviceChecked === 0);

  let handover = $state(false);
  const isHub = $derived(app.hub?.role === 'hub');
</script>

<section class="vn-section">
  <div class="vn-section__head"><HardHat class="vn-ico--lg" /><h2>{t('Customer setup')}</h2></div>
  <div class="vn-card">
    {#if unavailable}
      <p class="app-settings__note">{t('Customer setup is not available with this VNVR service.')}</p>
    {:else if st}
      <div class="app-setting app-setting--first">
        <div class="app-setting__label" id="inst-mode">
          <b>{t("I'm installing this for someone else")}</b>
          <span>{t('Adds many devices with one login, checks the site and hands this computer over to the owner. Leaving customer setup forgets the shared password.')}</span>
        </div>
        <label class="vn-switch">
          <input type="checkbox" aria-labelledby="inst-mode" checked={st.enabled} disabled={busy} onchange={(e) => void setMode(e.currentTarget.checked)} />
          <span class="vn-switch__track"></span>
        </label>
      </div>
      {#if st.handedOver}
        <p class="app-settings__note">{t('Handed over to {owner}.', { owner: st.handedOver.owner })}</p>
      {/if}
      {#if st.enabled}
        <div class="app-setting">
          <label class="app-setting__label" for="inst-name"><b>{t('Your name or company')}</b><span>{t('Shown to the owner at handover and in the audit log.')}</span></label>
          <input id="inst-name" class="vn-input app-inst__name" maxlength="64" bind:value={name} onblur={saveName} />
        </div>
      {/if}
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
    {:else}
      <p class="app-settings__note">{t('Loading…')}</p>
    {/if}
  </div>
</section>

{#if st?.enabled}
  <section class="vn-section">
    <div class="vn-section__head"><KeyRound class="vn-ico--lg" /><h2>{t('Shared login')}</h2></div>
    <div class="vn-card">
      <p class="app-settings__note" style:margin-top="0">{t('One user name and password for the devices you add next. Each device still gets its own saved copy; the shared password stays only in memory until you leave customer setup.')}</p>
      {#if st.hasSharedPassword}
        <div class="app-inline">
          <span class="vn-badge vn-badge--ok">{t('Set for {user}', { user: st.sharedUsername ?? '' })}</span>
          <span class="app-spacer"></span>
          <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={() => saveLogin(true)}>{t('Forget')}</button>
        </div>
      {:else}
        <div class="vn-grid">
          <div class="vn-field">
            <label for="inst-user">{t('User name')}</label>
            <input id="inst-user" class="vn-input" autocomplete="off" bind:value={username} />
          </div>
          <div class="vn-field">
            <label for="inst-pass">{t('Password')}</label>
            <input id="inst-pass" class="vn-input" type={showPw ? 'text' : 'password'} autocomplete="new-password" bind:value={password} />
          </div>
          <div class="vn-field" style:justify-content="flex-end">
            <div class="app-inline">
              <button class="vn-btn vn-btn--ghost" onclick={() => (showPw = !showPw)}>{showPw ? t('Hide') : t('Show')}</button>
              <button class="vn-btn vn-btn--primary" disabled={busy || !username.trim() || !password} onclick={() => saveLogin()}>{t('Use this login')}</button>
            </div>
          </div>
        </div>
      {/if}
    </div>
  </section>

  <section class="vn-section">
    <div class="vn-section__head"><ScanSearch class="vn-ico--lg" /><h2>{t('Add many devices')}</h2></div>
    <div class="vn-card">
      <div class="vn-card__title">
        <span class="app-spacer">{scanned ? t('{count, plural, one {# new device found} other {# new devices found}}', { count: choices.length }) : t('Scan this network for recorders and cameras.')}</span>
        <button class="vn-btn vn-btn--soft" disabled={scanning} onclick={scan}>
          {#if scanning}<LoaderCircle class="app-spin" />{t('Scanning…')}{:else}<ScanSearch />{scanned ? t('Scan again') : t('Scan network')}{/if}
        </button>
      </div>
      {#if choices.length}
        <div role="list">
          {#each choices as f, i (keyOf(f))}
            <label class="vn-row" role="listitem">
              <input type="checkbox" checked={picked.has(keyOf(f))} onchange={(e) => toggle(f, e.currentTarget.checked)} />
              <div class="vn-row__main">
                <b>{f.model ?? (f.vendor ? VENDOR_LABELS[f.vendor] : t('Device'))}</b>
                <span><span class="vn-mono">{f.host}{f.port && f.port !== 80 ? `:${f.port}` : ''}</span>{f.vendor ? ` · ${VENDOR_LABELS[f.vendor]}` : ''}</span>
              </div>
              {#if f.activated === false}<span class="vn-badge vn-badge--warn">{t('Not activated')}</span>{/if}
              {#if pattern.trim() && picked.has(keyOf(f))}<span class="vn-mono">{patternName(pattern, startNumber + choices.filter((x, j) => j < i && picked.has(keyOf(x))).length, f.host)}</span>{/if}
            </label>
          {/each}
        </div>
        <div class="vn-grid">
          <div class="vn-field">
            <label for="inst-pattern">{t('Name pattern')}</label>
            <input id="inst-pattern" class="vn-input vn-input--mono" bind:value={pattern} placeholder="Cam {'{nn}'}" />
            <span class="vn-field__help">{t('{n} is the number, {nn} the number with two digits, {host} the address. Empty: keep the device name.')}</span>
          </div>
          <div class="vn-field">
            <label for="inst-start">{t('First number')}</label>
            <input id="inst-start" class="vn-input" type="number" min="1" max="9999" bind:value={startNumber} />
          </div>
        </div>
        {#if !st.hasSharedPassword}<p class="app-settings__note">{t('Set the shared login first.')}</p>{/if}
        <div class="app-actions app-actions--end">
          <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy || job?.running || !st.hasSharedPassword || !choices.some((f) => picked.has(keyOf(f)))} onclick={addPicked}>
            {t('{count, plural, one {Add # device} other {Add # devices}}', { count: choices.filter((f) => picked.has(keyOf(f))).length })}
          </button>
        </div>
      {/if}
      {#if job}
        <div class="app-ai-dl" role="status">
          <div class="app-ai-dl__row">
            <span>{job.running ? t('Adding devices… {done} of {total}', { done: job.done, total: job.total }) : t('{added} added, {failed} failed', { added: job.added, failed: job.failed })}</span>
          </div>
          <div class="app-ai-dl__bar"><div style:width="{job.total ? (job.done / job.total) * 100 : 0}%"></div></div>
        </div>
        <div role="list">
          {#each job.results as r (r.host + ':' + (r.port ?? 80))}
            <div class="vn-row" role="listitem">
              <div class="vn-row__main">
                <b>{r.name || r.host}</b>
                <span><span class="vn-mono">{r.host}</span>{r.state === 'failed' ? ` · ${resultError(r.code, r.error)}` : ''}</span>
              </div>
              <span class="vn-badge" class:vn-badge--ok={bulkStateTone(r.state) === 'ok'} class:vn-badge--warn={bulkStateTone(r.state) === 'warn'} class:vn-badge--danger={bulkStateTone(r.state) === 'danger'}>{bulkStateLabel(r.state)}</span>
            </div>
          {/each}
        </div>
      {/if}
    </div>
  </section>

  <section class="vn-section">
    <div class="vn-section__head"><ListChecks class="vn-ico--lg" /><h2>{t('Site checklist')}</h2></div>
    <div class="vn-card">
      <div class="vn-card__title">
        <span class="app-spacer">{t('Channels online, recording and device clocks, before you leave the site.')}</span>
        <button class="vn-btn vn-btn--soft" disabled={checking} onclick={runChecklist}>
          {#if checking}<LoaderCircle class="app-spin" />{t('Checking…')}{:else}<RefreshCw />{checklist ? t('Check again') : t('Run checks')}{/if}
        </button>
      </div>
      {#if checklist}
        {#each checklist.devices as d (d.deviceId)}
          <div class="vn-row app-check">
            <div class="vn-row__main">
              <b>{d.name}</b>
              {#if !d.reachable}
                <span>{d.code ? resultError(d.code, d.error) : t('Cannot connect to the device.')}</span>
              {:else}
                <span>
                  {t('{online} of {total} channels online', { online: d.channelsOnline, total: d.channelsTotal })}{d.offline?.length ? ` (${d.offline.join(', ')})` : ''}
                </span>
                <span>
                  {d.recordingOnComputer ? t('{count, plural, one {# channel records on this computer} other {# channels record on this computer}}', { count: d.recordingOnComputer }) : t('Not recording on this computer')}
                  {#if d.deviceChecked} · {t('Recorder has footage from the last hour on {count} of {total} channels', { count: d.deviceFootage, total: d.deviceChecked })}{/if}
                </span>
                {#if d.time}<span>{t('Clock')}: {driftText(d.time)}</span>{/if}
              {/if}
            </div>
            {#if d.time && d.time.supported && !d.time.ok}
              <button class="vn-btn" disabled={syncing === d.deviceId} onclick={() => syncTime(d)}>{t('Sync time')}</button>
            {/if}
            <button class="vn-btn vn-btn--ghost" onclick={() => app.openConfig(d.deviceId)}>{t('Configure')}</button>
            <span class="vn-badge" class:vn-badge--ok={deviceOk(d)} class:vn-badge--warn={!deviceOk(d)}>{deviceOk(d) ? t('Ready') : t('Check')}</span>
          </div>
        {:else}
          <p class="app-settings__note">{t('No devices yet.')}</p>
        {/each}
        <div class="vn-row app-check">
          <div class="vn-row__main">
            <b>{t('Remote access')}</b>
            <span>
              {checklist.hub.role !== 'hub'
                ? t('This computer is not a Hub. Turn on Hub to hand it over.')
                : checklist.hub.ready
                  ? t('Hub is on and reachable.')
                  : t('Hub is on but the relay is not connected yet.')}
              {#if checklist.hub.installer} · {t('{count, plural, one {# device paired during customer setup} other {# devices paired during customer setup}}', { count: checklist.hub.installer })}{/if}
            </span>
          </div>
          <span class="vn-badge" class:vn-badge--ok={checklist.hub.ready} class:vn-badge--warn={!checklist.hub.ready}>{checklist.hub.ready ? t('Ready') : t('Check')}</span>
        </div>
        {#if checklist.security}
          <div class="vn-row app-check">
            <div class="vn-row__main">
              <b>{t('Security')}</b>
              <span>{t('Run the security check of each device before handover.')}</span>
            </div>
          </div>
        {/if}
      {/if}
    </div>
  </section>

  <section class="vn-section">
    <div class="vn-section__head"><Handshake class="vn-ico--lg" /><h2>{t('Hand over to the owner')}</h2></div>
    <div class="vn-card">
      <p class="app-settings__note" style:margin-top="0">{t("The owner's computer scans a code and becomes the owner of this Hub. You can ask to keep maintenance access for a while; the owner decides and can remove it at any time.")}</p>
      {#if !isHub}
        <p class="app-settings__note">{t('Turn on Hub first, in Remote access.')}</p>
      {/if}
      <div class="app-actions app-actions--end">
        {#if !isHub}<button class="vn-btn" onclick={() => app.openHub()}>{t('Open remote access')}</button>{/if}
        <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={!isHub} onclick={() => (handover = true)}>{t('Start handover')}</button>
      </div>
    </div>
  </section>
{/if}

<HandoverDialog open={handover} installer={name} onclose={() => (handover = false)} />

<style>
  .app-inst__name {
    width: 260px;
    flex: none;
  }
  .app-check .vn-row__main {
    gap: 2px;
  }
</style>
