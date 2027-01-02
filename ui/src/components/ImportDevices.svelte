<script lang="ts">
  // Adding the devices of an XML file: choose the file, go through the list,
  // then add the ticked ones one by one. The file is read in this window only;
  // its passwords are forgotten when the list closes.
  import Dialog from './Dialog.svelte';
  import PasswordInput from './PasswordInput.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { hubDeviceErrorText } from '../lib/hub.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { saveDeviceList } from '../lib/export-file.ts';
  import { oneCameraHint } from '../lib/device-form.ts';
  import { runQueue, type BatchState } from '../lib/device-batch.ts';
  import { ListError, MAX_LIST_BYTES, checkRows, importParams, loginOf, parseDeviceList, passwordOf, sameSerial, type ImportList, type ImportRow } from '../lib/device-import.ts';
  import { ErrorCode, RpcError, type Device } from '../core/index.ts';
  import { isTauri, revealPath } from '../core/tauri.ts';
  import sample from '../lib/device-list-sample.xml?raw';
  import FileUp from '@lucide/svelte/icons/file-up';
  import Download from '@lucide/svelte/icons/download';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Info from '@lucide/svelte/icons/info';

  interface Props {
    /** The Hub they are added to; '' for this computer. */
    hub?: string;
    disabled?: boolean;
    /** The list was closed with nothing left to do. */
    ondone: () => void;
  }
  let { hub = '', disabled = false, ondone }: Props = $props();

  let input = $state<HTMLInputElement>();
  let error = $state('');

  let format = $state<ImportList['format']>('vnvr');
  let rows = $state<ImportRow[]>([]);
  let ticked = $state<Record<number, boolean>>({});
  let states = $state<Record<number, BatchState>>({});
  /** What to know about a device that was added. */
  let notes = $state<Record<number, string>>({});
  /** The logins a device refused: not sent to it again. */
  let refused = $state<Record<number, string[]>>({});
  let shared = $state('');
  let running = $state(false);
  let stopping = $state(false);
  let asking = $state(false);
  let total = $state(0);

  const open = $derived(rows.length > 0);
  // The Hub does not tell its devices' addresses; it refuses one it already has.
  const checks = $derived(checkRows(rows, hub ? [] : app.devices));
  const isAdded = (r: ImportRow) => states[r.id]?.state === 'added';
  const sameLogin = (r: ImportRow) => !!refused[r.id]?.includes(loginOf(r, shared));
  const can = (r: ImportRow, i: number) => !isAdded(r) && checks[i].kind === 'ok' && !sameLogin(r);
  const chosen = $derived(rows.filter((r, i) => ticked[r.id] && can(r, i)));
  const tickable = $derived(rows.filter(can));
  const allTicked = $derived(tickable.length > 0 && chosen.length === tickable.length);
  const noPassword = $derived(chosen.some((r) => !passwordOf(r, shared)));
  const addedCount = $derived(rows.filter(isAdded).length);
  const failedCount = $derived(rows.filter((r) => states[r.id]?.state === 'failed').length);
  const hereCount = $derived(rows.filter((r, i) => !isAdded(r) && checks[i].kind === 'here').length);
  let tried = $state(0);

  async function onFile(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const file = el.files?.[0];
    el.value = ''; // the same file can be chosen again
    if (!file) return;
    error = '';
    try {
      // A file over the limit is not read at all.
      const list = parseDeviceList(file.size > MAX_LIST_BYTES ? new Uint8Array(MAX_LIST_BYTES + 1) : new Uint8Array(await file.arrayBuffer()));
      format = list.format;
      states = {};
      notes = {};
      refused = {};
      shared = '';
      total = tried = 0;
      ticked = Object.fromEntries(list.rows.map((r) => [r.id, true]));
      rows = list.rows;
    } catch (err) {
      error = err instanceof ListError ? t(err.message) : t('Could not read this file.');
    }
  }

  async function saveSample() {
    error = '';
    try {
      const path = await saveDeviceList(app.core!, 'vnvr-devices.xml', sample);
      toast(t('Saved {name}', { name: path }), isTauri() ? { action: { label: t('Show in folder'), run: () => void revealPath(path).catch(() => undefined) } } : undefined);
    } catch (err) {
      error = errorText(err);
    }
  }

  const tickAll = () => {
    const on = !allTicked;
    for (const r of tickable) ticked[r.id] = on;
  };

  async function add(r: ImportRow) {
    const login = loginOf(r, shared);
    try {
      const p = importParams(r, shared);
      const d: Device = await (hub ? app.core!.remoteAddDevice(p) : app.core!.addDevice(p));
      const one = oneCameraHint(d);
      const twin = hub ? undefined : sameSerial(d, app.devices);
      if (twin) notes[r.id] = t('This looks like the same device as {name}: the serial numbers match. Remove one of them if so.', { name: twin.name });
      else if (one) notes[r.id] = t(one, { name: d.name });
      r.password = '';
    } catch (e) {
      const { code } = RpcError.from(e);
      if (code === ErrorCode.DeviceAuth) refused[r.id] = [...(refused[r.id] ?? []), login];
      // Trying a locked account again keeps it locked: only if asked for.
      if (code === ErrorCode.DeviceLocked) ticked[r.id] = false;
      throw e;
    }
  }

  async function run(e: SubmitEvent) {
    e.preventDefault();
    if (running || !chosen.length || noPassword || disabled) return;
    const list = chosen;
    for (const r of rows) if (states[r.id]?.state === 'waiting') delete states[r.id];
    running = true;
    stopping = false;
    tried = 0;
    total = list.length;
    try {
      await runQueue(list, (r) => r.id, add, (id, s) => {
        states[id] = s;
        if (s.state === 'added' || s.state === 'failed') tried++;
      }, () => stopping);
      await app.reloadDevices();
    } finally {
      for (const r of list) if (states[r.id]?.state === 'waiting') delete states[r.id];
      running = asking = false;
      if (closing) finish();
    }
  }

  /** Close was confirmed while adding: once the current device is done. */
  let closing = false;

  function finish() {
    const all = addedCount > 0 && !chosen.length && !failedCount;
    rows = [];
    shared = '';
    refused = {};
    closing = false;
    if (all) ondone();
  }

  function close() {
    if (running) asking = true;
    else finish();
  }

  function stopAndClose() {
    closing = stopping = true;
    asking = false;
  }

  function problem(r: ImportRow, i: number): string {
    if (isAdded(r)) return '';
    const c = checks[i];
    if (c.kind === 'fix') return t(c.text);
    const s = states[r.id];
    if (s?.state !== 'failed') return '';
    const text = hub ? hubDeviceErrorText(s.error, false) : errorText(s.error);
    return sameLogin(r) ? `${text} ${t('Change the login to try this device again.')}` : text;
  }
</script>

<div class="vn-col">
  <p class="app-imp__note">{t('Add many devices at once from an XML file: a device list from Dahua software, or a list you write from the VNVR sample file.')}</p>
  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}
  <div class="app-imp__buttons">
    <button type="button" class="vn-btn vn-btn--primary vn-btn--lg" {disabled} onclick={() => input?.click()}><FileUp />{t('Choose XML file')}</button>
    <button type="button" class="vn-btn vn-btn--soft vn-btn--lg" onclick={saveSample}><Download />{t('Save sample file')}</button>
    <input bind:this={input} type="file" accept=".xml,text/xml,application/xml" aria-label={t('Choose XML file')} hidden onchange={onFile} />
  </div>
  <p class="app-imp__note">{t('You check the list before anything is added. Passwords in a file from Dahua software are encoded, so VNVR does not read them: you type one password for all, or one for each device. In the VNVR sample file, passwords are plain text: delete the file after the import.')}</p>
</div>

<Dialog {open} size="lg" title={hub ? t('Devices in the file, to add to the Hub {hub}', { hub }) : t('Devices in the file')} persistent onclose={close}>
  <form id="import-devices-form" class="vn-col" onsubmit={run} novalidate>
    {#if total}
      <div class="app-ai-dl" role="status">
        <div class="app-ai-dl__row">
          <span>{running ? t('Adding devices… {done} of {total}', { done: tried, total }) : t('{added} added, {failed} failed', { added: addedCount, failed: failedCount })}</span>
          <span class="app-ai-dl__num">{tried}/{total}</span>
        </div>
        <div class="app-ai-dl__bar"><div style:width="{(tried / total) * 100}%"></div></div>
      </div>
    {/if}
    {#if format === 'dahua'}
      <div class="vn-banner" role="note"><Info /><div>{t('The port in this file is the device port, not the HTTP port that VNVR needs. Leave HTTP port empty for devices on the local network: VNVR finds it. For a device reached over the internet, enter the HTTP port opened on its router.')}</div></div>
    {/if}
    {#if hub}<p class="app-imp__note">{t('The Hub signs in to each device with this login and keeps it; it is not stored on this computer. Everyone who may see all cameras of the Hub sees the new ones. Too many wrong tries can lock the login on a device.')}</p>{/if}

    <div class="app-imp__top">
      <div class="vn-field app-imp__shared">
        <label for="import-pw">{t('Password for all')}</label>
        <PasswordInput id="import-pw" bind:value={shared} disabled={running} autocomplete="off" aria-describedby="import-pw-help" />
      </div>
      <button type="button" class="vn-btn vn-btn--soft vn-btn--lg" disabled={running || !tickable.length} onclick={tickAll}>{allTicked ? t('Clear selection') : t('Select all')}</button>
    </div>
    <p class="app-imp__note" id="import-pw-help">{t('Used for the devices with no password of their own in the list. Each device is asked once; a refused login is not sent to it again until you change it.')}</p>

    <div class="app-imp__scroll">
      <div class="app-imp__grid app-imp__head" aria-hidden="true">
        <span></span><span>{t('Name')}</span><span>{t('Address')}</span><span>{t('HTTP port')}</span><span>{t('User name')}</span><span>{t('Password')}</span><span></span>
      </div>
      <div role="list">
        {#each rows as r, i (r.id)}
          {@const c = checks[i]}
          {@const st = states[r.id]?.state}
          {@const locked = running || st === 'added'}
          {@const bad = problem(r, i)}
          {@const label = r.name || r.host}
          <div class="app-imp__row" role="listitem">
            <div class="app-imp__grid">
              <input type="checkbox" checked={st === 'added' || (ticked[r.id] && can(r, i))} disabled={locked || !can(r, i)} onchange={(e) => (ticked[r.id] = e.currentTarget.checked)} aria-label={t('Add {name} with the others', { name: label })} />
              <input class="vn-input" bind:value={r.name} disabled={locked} maxlength="100" aria-label={`${t('Name')}, ${label}`} />
              <input class="vn-input vn-input--mono" bind:value={r.host} disabled={locked} aria-label={`${t('Address')}, ${label}`} autocomplete="off" spellcheck="false" />
              <input class="vn-input vn-input--mono" bind:value={r.port} disabled={locked} placeholder="80" inputmode="numeric" aria-label={`${t('HTTP port')}, ${label}`} />
              <input class="vn-input" bind:value={r.username} disabled={locked} aria-label={`${t('User name')}, ${label}`} autocomplete="off" spellcheck="false" autocapitalize="off" />
              <PasswordInput bind:value={r.password} disabled={locked} placeholder={t('Same for all')} autocomplete="off" aria-label={`${t('Password')}, ${label}`} />
              <span class="app-imp__state">
                {#if st === 'added'}<span class="vn-badge vn-badge--ok">{t('Added')}</span>
                {:else if st === 'adding'}<span class="vn-badge vn-badge--brand"><LoaderCircle class="app-spin" />{t('Adding…')}</span>
                {:else if st === 'waiting'}<span class="vn-badge">{t('Waiting')}</span>
                {:else if c.kind === 'here'}<span class="vn-badge">{t('Already in VNVR')}</span>
                {:else if c.kind === 'repeated'}<span class="vn-badge">{t('Repeated')}</span>
                {:else if st === 'failed'}<span class="vn-badge vn-badge--danger">{t('Failed')}</span>{/if}
              </span>
            </div>
            {#if bad}<p class="app-imp__sub app-imp__sub--bad">{bad}</p>
            {:else if notes[r.id]}<p class="app-imp__sub app-imp__sub--warn">{notes[r.id]}</p>
            {:else if c.kind === 'here' && st !== 'added'}<p class="app-imp__sub">{t('In VNVR as {name}. If this is another device at the same address, enter its HTTP port.', { name: c.name })}</p>
            {:else if c.kind === 'repeated'}<p class="app-imp__sub">{t('The same address and port as a device above.')}</p>
            {:else if r.ownPort && st !== 'added'}<p class="app-imp__sub">{t('Device port in the file: {port}', { port: r.ownPort })}</p>{/if}
          </div>
        {/each}
      </div>
    </div>
  </form>

  {#snippet footer()}
    <span class="app-imp__count" role="status">
      {#if !running && noPassword}{t('Enter a password to add the selected devices.')}
      {:else}{t('{count, plural, one {# device} other {# devices}} in the file, {here} already in VNVR', { count: rows.length, here: hereCount })}{/if}
    </span>
    {#if running}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={stopping} onclick={() => (stopping = true)}>{t('Stop')}</button>
    {:else}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{addedCount ? t('Close') : t('Cancel')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="import-devices-form" disabled={!chosen.length || noPassword || disabled}>{t('{count, plural, one {Add # device} other {Add # devices}}', { count: chosen.length })}</button>
    {/if}
  {/snippet}
</Dialog>

<Dialog open={open && asking} size="sm" title={t('Stop adding and close?')} onclose={() => (asking = false)}>
  <p>{t('The device being added now is finished first. The ones still waiting are not added. Devices already added stay.')}</p>
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (asking = false)}>{t('Keep adding')}</button>
    <button class="vn-btn vn-btn--primary" onclick={stopAndClose}>{t('Stop and close')}</button>
  {/snippet}
</Dialog>

<style>
  .app-imp__note { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .app-imp__buttons { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .app-imp__top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-3); }
  .app-imp__shared { flex: 0 1 360px; }
  .app-imp__scroll { overflow-x: auto; }
  .app-imp__grid { display: grid; grid-template-columns: 16px minmax(130px, 1.2fr) minmax(140px, 1.3fr) 76px minmax(90px, 0.8fr) minmax(130px, 1.1fr) 124px; align-items: center; gap: var(--space-2); min-width: 800px; }
  .app-imp__grid input[type='checkbox'] { width: 16px; height: 16px; margin: 0; }
  .app-imp__head { padding-bottom: var(--space-1); font-size: 12px; color: var(--ink-muted); }
  .app-imp__row { padding: var(--space-2) 0; border-top: 1px solid var(--line-100); }
  .app-imp__state { display: flex; justify-content: flex-end; }
  .app-imp__sub { margin: 4px 0 0 24px; font-size: 12px; color: var(--ink-muted); }
  .app-imp__row .app-imp__sub--bad { color: var(--danger); }
  .app-imp__row .app-imp__sub--warn { color: var(--warn); }
  .app-imp__count { margin-right: auto; align-self: center; font-size: 13px; color: var(--ink-muted); }
</style>
