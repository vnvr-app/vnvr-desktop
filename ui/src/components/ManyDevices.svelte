<script lang="ts">
  // Adding many devices at once: a table whose lines are typed in or read from
  // a file, then added one by one. Files are read in this window only; the
  // passwords are forgotten when it closes. The dialog around it has the
  // buttons and asks status() what they should say.
  import { onDestroy, untrack } from 'svelte';
  import PasswordInput from './PasswordInput.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { hubDeviceErrorText } from '../lib/hub.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { saveDeviceList } from '../lib/export-file.ts';
  import { VENDOR_LABELS, oneCameraHint } from '../lib/device-form.ts';
  import { runQueue, type BatchState } from '../lib/device-batch.ts';
  import { ListError, MAX_LIST_BYTES, MAX_LIST_DEVICES, VENDORS, checkRows, emptyRow, importParams, isBlank, loginOf, parseDeviceList, passwordOf, sameSerial, type ImportRow } from '../lib/device-import.ts';
  import { ErrorCode, RpcError, type Device } from '../core/index.ts';
  import { isTauri, revealPath } from '../core/tauri.ts';
  import sampleXml from '../lib/device-list-sample.xml?raw';
  import sampleCsv from '../lib/device-list-sample.csv?raw';
  import FileUp from '@lucide/svelte/icons/file-up';
  import Download from '@lucide/svelte/icons/download';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Info from '@lucide/svelte/icons/info';

  interface Props {
    /** The Hub they are added to; '' for this computer. */
    hub?: string;
    disabled?: boolean;
    /** Every device was added. */
    ondone: () => void;
  }
  let { hub = '', disabled = false, ondone }: Props = $props();

  let input = $state<HTMLInputElement>();
  let error = $state('');

  let nextId = 3;
  let rows = $state<ImportRow[]>([0, 1, 2].map((id) => emptyRow(id)));
  let off = $state<Record<number, boolean>>({});
  let states = $state<Record<number, BatchState>>({});
  /** What to know about a device that was added. */
  let notes = $state<Record<number, string>>({});
  /** The logins a device refused: not sent to it again. */
  let refused = $state<Record<number, string[]>>({});
  let shared = $state('');
  let running = $state(false);
  let stopping = $state(false);
  let total = $state(0);
  let tried = $state(0);

  // The Hub does not tell its devices' addresses; it refuses one it already has.
  const checks = $derived(checkRows(rows, hub ? [] : app.devices));
  const isAdded = (r: ImportRow) => states[r.id]?.state === 'added';
  const sameLogin = (r: ImportRow) => !!refused[r.id]?.includes(loginOf(r, shared));
  const can = (r: ImportRow, i: number) => !isAdded(r) && checks[i].kind === 'ok' && !sameLogin(r);
  const tickable = $derived(rows.filter(can));
  const chosen = $derived(tickable.filter((r) => !off[r.id]));
  const allTicked = $derived(tickable.length > 0 && chosen.length === tickable.length);
  const noPassword = $derived(chosen.some((r) => !passwordOf(r, shared)));
  const addedCount = $derived(rows.filter(isAdded).length);
  const failedCount = $derived(rows.filter((r) => states[r.id]?.state === 'failed').length);
  const left = $derived(rows.filter((r) => !isAdded(r) && !isBlank(r)).length);

  /** For the dialog's buttons. left: lines that would be lost on closing. */
  export const status = () => ({ running, stopping, count: chosen.length, ready: chosen.length > 0 && !noPassword, left, added: addedCount });
  export const stop = () => void (stopping = true);
  onDestroy(stop);

  // The other target has not been asked about any of these devices yet.
  let target = untrack(() => hub);
  $effect(() => {
    if (hub === target) return;
    target = hub;
    untrack(() => {
      states = {};
      notes = {};
      refused = {};
      total = tried = 0;
    });
  });

  const nameId = (r: ImportRow) => `many-name-${r.id}`;
  const focusName = (r: ImportRow) => queueMicrotask(() => document.getElementById(nameId(r))?.focus());

  function addRow() {
    if (running || rows.length >= MAX_LIST_DEVICES) return;
    rows.push(emptyRow(nextId++, rows.at(-1)));
    focusName(rows.at(-1)!);
  }

  function removeRow(r: ImportRow) {
    rows = rows.filter((x) => x.id !== r.id);
    delete states[r.id];
    if (!rows.length) rows.push(emptyRow(nextId++));
  }

  /** Enter goes to the next line, a new one after the last; it adds nothing yet. */
  function onKey(e: KeyboardEvent, i: number) {
    if (e.key !== 'Enter' || e.isComposing || !(e.target instanceof HTMLInputElement) || e.target.type === 'checkbox') return;
    e.preventDefault();
    if (rows[i + 1]) focusName(rows[i + 1]);
    else addRow();
  }

  async function onFile(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const file = el.files?.[0];
    el.value = ''; // the same file can be chosen again
    if (!file || running) return;
    error = '';
    try {
      // A file over the limit is not read at all.
      const list = parseDeviceList(file.size > MAX_LIST_BYTES ? new Uint8Array(MAX_LIST_BYTES + 1) : new Uint8Array(await file.arrayBuffer()));
      const kept = rows.filter((r) => !isBlank(r));
      if (kept.length + list.length > MAX_LIST_DEVICES) throw new ListError(t('This list has more than 500 devices. Split it into smaller ones.'));
      rows = [...kept, ...list.map((r) => ({ ...r, id: nextId++ }))];
    } catch (err) {
      error = err instanceof ListError ? t(err.message) : t('Could not read this file.');
    }
  }

  async function saveSample(name: string, text: string) {
    error = '';
    try {
      const path = await saveDeviceList(app.core!, name, text);
      toast(t('Saved {name}', { name: path }), isTauri() ? { action: { label: t('Show in folder'), run: () => void revealPath(path).catch(() => undefined) } } : undefined);
    } catch (err) {
      error = errorText(err);
    }
  }

  const tickAll = () => {
    const to = allTicked;
    for (const r of tickable) off[r.id] = to;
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
      if (code === ErrorCode.DeviceLocked) off[r.id] = true;
      throw e;
    }
  }

  async function run(e: SubmitEvent) {
    e.preventDefault();
    if (running || !chosen.length || noPassword || disabled) return;
    const list = chosen;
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
      running = false;
      if (addedCount && !left && !Object.keys(notes).length) {
        toast(t('{count, plural, one {# device} other {# devices}} added.', { count: addedCount }));
        ondone();
      }
    }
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

<form id="many-devices-form" class="vn-col" onsubmit={run} novalidate>
  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}
  <div class="app-imp__buttons">
    <button type="button" class="vn-btn vn-btn--soft" disabled={running || rows.length >= MAX_LIST_DEVICES} onclick={addRow}><Plus />{t('Add a line')}</button>
    <button type="button" class="vn-btn vn-btn--soft" disabled={running} onclick={() => input?.click()}><FileUp />{t('Import from a file')}</button>
    <input bind:this={input} type="file" accept=".xml,.csv,.txt,text/xml,application/xml,text/csv,text/plain" aria-label={t('Import from a file')} hidden onchange={onFile} />
    <span class="app-imp__gap"></span>
    <button type="button" class="vn-btn vn-btn--ghost" onclick={() => saveSample('vnvr-devices.csv', `\uFEFF${sampleCsv}`)}><Download />{t('CSV sample')}</button>
    <button type="button" class="vn-btn vn-btn--ghost" onclick={() => saveSample('vnvr-devices.xml', sampleXml)}><Download />{t('XML sample')}</button>
  </div>
  <details class="app-imp__rules">
    <summary>{t('Files VNVR can read')}</summary>
    <ul>
      <li>{t('CSV or TXT: one device per line, in this order: name, address, HTTP port, user name, password, type. Separate them with commas, semicolons or tabs. Only the address is required.')}</li>
      <li>{t('XML: like the VNVR sample file, or a device list from Dahua software. Passwords in a file from Dahua software are encoded, so VNVR does not read them: type them here.')}</li>
      <li>{t('Passwords in a file you write are plain text: delete the file after the import.')}</li>
    </ul>
  </details>
  {#if total}
    <div class="app-ai-dl" role="status">
      <div class="app-ai-dl__row">
        <span>{running ? t('Adding devices… {done} of {total}', { done: tried, total }) : t('{added} added, {failed} failed', { added: addedCount, failed: failedCount })}</span>
        <span class="app-ai-dl__num">{tried}/{total}</span>
      </div>
      <div class="app-ai-dl__bar"><div style:width="{(tried / total) * 100}%"></div></div>
    </div>
  {/if}
  {#if rows.some((r) => r.ownPort)}
    <div class="vn-banner" role="note"><Info /><div>{t('The port in this file is the device port, not the HTTP port that VNVR needs. Leave HTTP port empty for devices on the local network: VNVR finds it. For a device reached over the internet, enter the HTTP port opened on its router.')}</div></div>
  {/if}
  {#if hub}<p class="app-imp__note">{t('The Hub signs in to each device with this login and keeps it; it is not stored on this computer. Everyone who may see all cameras of the Hub sees the new ones. Too many wrong tries can lock the login on a device.')}</p>{/if}

  <div class="app-imp__top">
    <div class="vn-field app-imp__shared">
      <label for="many-pw">{t('Password for all')}</label>
      <PasswordInput id="many-pw" bind:value={shared} disabled={running} autocomplete="off" aria-describedby="many-pw-help" onkeydown={(e) => e.key === 'Enter' && e.preventDefault()} />
    </div>
    <button type="button" class="vn-btn vn-btn--soft vn-btn--lg" disabled={running || !tickable.length} onclick={tickAll}>{allTicked ? t('Clear selection') : t('Select all')}</button>
  </div>
  <p class="app-imp__note" id="many-pw-help">{#if noPassword}<b>{t('Enter a password to add the selected devices.')}</b>{' '}{/if}{t('Used for the devices with no password of their own in the list. Each device is asked once; a refused login is not sent to it again until you change it.')}</p>

  <div class="app-imp__scroll">
    <div class="app-imp__grid app-imp__head" aria-hidden="true">
      <span></span><span>{t('Name')}</span><span>{t('Address')}</span><span>{t('HTTP port')}</span><span>{t('User name')}</span><span>{t('Password')}</span><span>{t('Type')}</span><span></span><span></span>
    </div>
    <div role="list">
      {#each rows as r, i (r.id)}
        {@const c = checks[i]}
        {@const st = states[r.id]?.state}
        {@const locked = running || st === 'added'}
        {@const bad = problem(r, i)}
        {@const label = r.name || r.host || t('Row {n}', { n: i + 1 })}
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
        <div class="app-imp__row" role="listitem" onkeydown={(e) => onKey(e, i)}>
          <div class="app-imp__grid">
            <input type="checkbox" checked={st === 'added' || (!off[r.id] && can(r, i))} disabled={locked || !can(r, i)} onchange={(e) => (off[r.id] = !e.currentTarget.checked)} aria-label={t('Add {name} with the others', { name: label })} />
            <input id={nameId(r)} class="vn-input" bind:value={r.name} disabled={locked} maxlength="100" placeholder={t('Optional')} aria-label={`${t('Name')}, ${label}`} />
            <input class="vn-input vn-input--mono" bind:value={r.host} disabled={locked} placeholder="192.168.1.64" aria-label={`${t('Address')}, ${label}`} autocomplete="off" spellcheck="false" />
            <input class="vn-input vn-input--mono" bind:value={r.port} disabled={locked} placeholder="80" inputmode="numeric" aria-label={`${t('HTTP port')}, ${label}`} />
            <input class="vn-input" bind:value={r.username} disabled={locked} aria-label={`${t('User name')}, ${label}`} autocomplete="off" spellcheck="false" autocapitalize="off" />
            <PasswordInput bind:value={r.password} disabled={locked} placeholder={t('Same for all')} autocomplete="off" aria-label={`${t('Password')}, ${label}`} />
            <select class="vn-input" bind:value={r.vendor} disabled={locked} aria-label={`${t('Type')}, ${label}`}>
              <option value="">{t('Detect automatically')}</option>
              {#each VENDORS as v (v)}<option value={v}>{VENDOR_LABELS[v]}</option>{/each}
            </select>
            <span class="app-imp__state">
              {#if st === 'added'}<span class="vn-badge vn-badge--ok">{t('Added')}</span>
              {:else if st === 'adding'}<span class="vn-badge vn-badge--brand"><LoaderCircle class="app-spin" />{t('Adding…')}</span>
              {:else if st === 'waiting'}<span class="vn-badge">{t('Waiting')}</span>
              {:else if c.kind === 'here'}<span class="vn-badge">{t('Already in VNVR')}</span>
              {:else if c.kind === 'repeated'}<span class="vn-badge">{t('Repeated')}</span>
              {:else if st === 'failed'}<span class="vn-badge vn-badge--danger">{t('Failed')}</span>{/if}
            </span>
            <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" disabled={running} title={t('Remove this line')} aria-label={`${t('Remove this line')}, ${label}`} onclick={() => removeRow(r)}><Trash2 /></button>
          </div>
          {#if bad}<p class="app-imp__sub app-imp__sub--bad">{bad}</p>
          {:else if notes[r.id]}<p class="app-imp__sub app-imp__sub--warn">{notes[r.id]}</p>
          {:else if st === 'added'}<!-- nothing more to say -->
          {:else if c.kind === 'empty' && !isBlank(r)}<p class="app-imp__sub">{t('Enter the IP address or host name')}</p>
          {:else if c.kind === 'here'}<p class="app-imp__sub">{t('In VNVR as {name}. If this is another device at the same address, enter its HTTP port.', { name: c.name })}</p>
          {:else if c.kind === 'repeated'}<p class="app-imp__sub">{t('The same address and port as a device above.')}</p>
          {:else if r.ownPort}<p class="app-imp__sub">{t('Device port in the file: {port}', { port: r.ownPort })}</p>{/if}
        </div>
      {/each}
    </div>
  </div>
</form>

<style>
  .app-imp__note { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .app-imp__buttons { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  .app-imp__top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: var(--space-3); }
  .app-imp__shared { flex: 0 1 360px; }
  .app-imp__scroll { overflow-x: auto; }
  .app-imp__grid { display: grid; grid-template-columns: 16px minmax(112px, 1.1fr) minmax(136px, 1.2fr) 70px minmax(84px, 0.7fr) minmax(138px, 1fr) 146px 96px 32px; align-items: center; gap: var(--space-2); min-width: 900px; }
  .app-imp__grid input[type='checkbox'] { width: 16px; height: 16px; margin: 0; }
  .app-imp__head { padding-bottom: var(--space-1); font-size: 12px; color: var(--ink-muted); }
  .app-imp__row { padding: var(--space-2) 0; border-top: 1px solid var(--line-100); }
  .app-imp__state { display: flex; justify-content: flex-end; }
  .app-imp__sub { margin: 4px 0 0 24px; font-size: 12px; color: var(--ink-muted); }
  .app-imp__row .app-imp__sub--bad { color: var(--danger); }
  .app-imp__row .app-imp__sub--warn { color: var(--warn); }
  .app-imp__gap { flex: 1; }
  .app-imp__rules { font-size: 13px; color: var(--ink-muted); }
  .app-imp__rules summary { cursor: pointer; }
  .app-imp__rules ul { margin: var(--space-2) 0 0; padding-left: var(--space-5); }
</style>
