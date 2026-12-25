<script lang="ts" module>
  /** Adding a device into a project ('' is none), or editing one by id. */
  export type DeviceTarget = { id?: string; projectId: string };
</script>

<script lang="ts">
  // A device of the site book: typed by hand (address or P2P serial) or taken
  // from a scan of this network. Saving here does not contact the device.
  import { untrack } from 'svelte';
  import Dialog from '../../Dialog.svelte';
  import PasswordInput from '../../PasswordInput.svelte';
  import { siteErrorText } from '../../../lib/site/records-text.ts';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { app } from '../../../lib/app.svelte.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { site, type SiteDevice } from '../../../lib/site/store.svelte.ts';
  import { openProject } from '../../../lib/site/nav.svelte.ts';
  import { recordedAs, whereText } from '../../../lib/site/records.ts';
  import { VENDOR_LABELS } from '../../../lib/device-form.ts';
  import type { Found } from '../../../core/index.ts';
  import type { Ask } from './Confirm.svelte';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { target = $bindable(), ask = $bindable() }: { target: DeviceTarget | null; ask: Ask | null } = $props();

  const VENDORS: { id: SiteDevice['vendor']; label: string }[] = [
    { id: 'hikvision', label: VENDOR_LABELS.hikvision },
    { id: 'dahua', label: VENDOR_LABELS.dahua },
    { id: 'onvif', label: VENDOR_LABELS.onvif },
    { id: 'xmeye', label: 'XMEye' },
  ];

  let editId = $state('');
  let tab = $state<'manual' | 'scan'>('manual');
  let link = $state<'address' | 'p2p'>('address');
  let vendor = $state<SiteDevice['vendor']>('hikvision');
  let host = $state('');
  let port = $state('');
  let serial = $state('');
  let mac = $state('');
  let model = $state('');
  let user = $state('admin');
  let password = $state('');
  let clearPassword = $state(false);
  let name = $state('');
  let projectId = $state('');
  let busy = $state(false);
  let error = $state('');
  let scanning = $state(false);
  let scanned = $state(false);
  let found = $state<Found[]>([]);

  const old = $derived(site.data.devices.find((d) => d.id === editId));

  function load(d: SiteDevice | undefined, into: string) {
    editId = d?.id ?? '';
    tab = 'manual';
    link = d?.link === 'p2p' ? 'p2p' : 'address';
    vendor = d?.vendor ?? 'hikvision';
    host = d?.host ?? '';
    port = d?.port && d.port !== 80 ? String(d.port) : '';
    serial = d?.serial ?? '';
    mac = d?.mac ?? '';
    model = d?.model ?? '';
    user = d?.user ?? 'admin';
    password = '';
    clearPassword = false;
    name = d?.name ?? '';
    projectId = d ? (d.projectId ?? '') : into;
    busy = false;
    error = '';
    scanned = false;
    found = [];
  }

  $effect(() => {
    const to = target;
    untrack(() => {
      if (to) load(site.data.devices.find((d) => d.id === to.id), to.projectId);
    });
  });

  /** What would be saved. */
  const draft = $derived({
    ...old,
    id: editId || undefined,
    link,
    vendor: link === 'p2p' ? ('dahua' as const) : vendor,
    host: link === 'address' ? host.trim() : '',
    port: link === 'address' ? Number(port.trim() || 80) : 0,
    serial: serial.replace(/\s+/g, '').toUpperCase() || undefined,
    mac: mac || undefined,
    model: model || undefined,
    user: user.trim(),
    name: name.trim() || model || (link === 'p2p' ? serial.trim() : host.trim()),
    projectId: projectId || undefined,
    mine: projectId ? false : old?.mine,
  });
  const portOk = $derived(!port.trim() || (/^\d{1,5}$/.test(port.trim()) && Number(port) > 0 && Number(port) <= 65535));
  const complete = $derived(link === 'p2p' ? !!draft.serial : !!draft.host && portOk);
  const duplicate = $derived(complete ? recordedAs(site.data.devices, draft, old) : undefined);
  const nameOf = (id?: string) => site.data.projects.find((p) => p.id === id)?.name ?? t('Not in a project');

  async function scan() {
    scanning = true;
    error = '';
    try {
      found = (await app.core!.scan(3000)).filter((f) => !f.hub);
    } catch (e) {
      error = siteErrorText(e);
    } finally {
      scanning = false;
      scanned = true;
    }
  }

  function selectTab(next: 'manual' | 'scan') {
    tab = next;
    if (next === 'scan' && !scanned && !scanning) void scan();
  }

  function choose(f: Found) {
    link = 'address';
    vendor = f.vendor === 'hikvision' || f.vendor === 'dahua' ? f.vendor : f.brand === 'xmeye' ? 'xmeye' : 'onvif';
    host = f.host;
    port = f.port && f.port !== 80 ? String(f.port) : '';
    serial = f.serial ?? '';
    mac = f.mac ?? '';
    model = f.model ?? '';
    name = name || f.model || '';
    tab = 'manual';
  }

  /** A typed address no longer is the box the scan saw. */
  function forgetSeen() {
    serial = '';
    mac = '';
  }

  const recorded = (f: Found) => site.data.devices.find((d) => !d.removedAt && ((!!f.mac && d.mac === f.mac) || (!!f.serial && d.serial === f.serial.toUpperCase()) || d.host === f.host));

  async function save(e: SubmitEvent) {
    e.preventDefault();
    if (!complete || duplicate || busy) return;
    busy = true;
    error = '';
    try {
      const r = await site.call<{ duplicate?: { id: string } }>('device.save', { ...draft, password, clearPassword: clearPassword && !password });
      if (r.duplicate) {
        const hit = site.data.devices.find((d) => d.id === r.duplicate!.id);
        error = t('This device is already recorded as {name}.', { name: hit?.name ?? '' });
        return;
      }
      toast(t('Saved to {name}.', { name: nameOf(draft.projectId) }));
      target = null;
    } catch (err) {
      error = siteErrorText(err);
    } finally {
      busy = false;
    }
  }

  function moveHere(d: SiteDevice) {
    const to = projectId;
    ask = {
      title: t('Move device?'),
      lines: [`${d.name} (${whereText(d)})`, `${nameOf(d.projectId)} → ${nameOf(to)}`],
      risk: t('The old project no longer includes this device in its next handover or update.'),
      ok: t('Move'),
      run: async () => {
        await site.call('device.assign', { ids: [d.id], projectId: to });
        target = null;
        toast(t('Saved to {name}.', { name: nameOf(to) }));
      },
    };
  }

  function openRecorded(d: SiteDevice) {
    if (d.projectId) openProject(d.projectId);
    load(d, d.projectId ?? '');
  }
</script>

<Dialog open={!!target} title={editId ? t('Edit device') : t('Add device')} onclose={() => (target = null)}>
  {#snippet tabs()}
    {#if !editId}
      <div class="vn-tabs" role="tablist" aria-label={t('How to add')}>
        <button role="tab" aria-selected={tab === 'manual'} onclick={() => selectTab('manual')}>{t('Enter manually')}</button>
        <button role="tab" aria-selected={tab === 'scan'} onclick={() => selectTab('scan')}>{t('Scan network')}</button>
      </div>
    {/if}
  {/snippet}

  {#if tab === 'scan'}
    <div class="vn-col">
      <div class="scanhead">
        <p>{t('Looks for recorders and cameras on the networks this computer is connected to. Nothing is sent outside your network.')}</p>
        <button class="vn-btn" onclick={scan} disabled={scanning}>
          {#if scanning}<LoaderCircle class="app-spin" />{t('Scanning…')}{:else}<ScanSearch />{t('Scan again')}{/if}
        </button>
      </div>
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
      {#if found.length}
        <div class="vn-card">
          {#each found as f (f.host + (f.mac ?? ''))}
            {@const has = recorded(f)}
            <div class="vn-row">
              <div class="vn-row__main">
                <b>{f.model ?? t('Unknown model')}{f.vendor ? ` · ${VENDOR_LABELS[f.vendor]}` : ''}</b>
                <span>{f.host}{f.port && f.port !== 80 ? `:${f.port}` : ''}{f.mac ? ` · ${f.mac}` : ''}</span>
                {#if has}<span>{t('Recorded as {name} in {project}', { name: has.name, project: nameOf(has.projectId) })}</span>{/if}
              </div>
              <button class="vn-btn vn-btn--soft" onclick={() => choose(f)}>{t('Select')}</button>
            </div>
          {/each}
        </div>
      {:else if scanned && !scanning && !error}
        <p>{t('No devices found. Check that this computer is on the same network, or enter the device by hand.')}</p>
      {/if}
    </div>
  {:else}
    <form id="site-device-form" class="vn-col" onsubmit={save} novalidate>
      {#if duplicate}
        <div class="vn-banner vn-banner--warn" role="alert">
          <TriangleAlert />
          <div>
            <b>{t('This device is already recorded as {name}.', { name: duplicate.name })}</b>
            <div>{t('It is in: {project}', { project: nameOf(duplicate.projectId) })}</div>
            <div class="app-actions">
              <button type="button" class="vn-btn" onclick={() => openRecorded(duplicate)}>{t('Open device')}</button>
              {#if !editId && (duplicate.projectId ?? '') !== projectId}
                <button type="button" class="vn-btn vn-btn--primary" onclick={() => moveHere(duplicate)}>{t('Move here')}</button>
              {/if}
            </div>
          </div>
        </div>
      {:else if error}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
      {/if}
      <div class="vn-seg mode" role="group" aria-label={t('How it is reached')}>
        <button type="button" aria-pressed={link === 'address'} onclick={() => (link = 'address')}>{t('By address')}</button>
        <button type="button" aria-pressed={link === 'p2p'} onclick={() => (link = 'p2p')}>{t('P2P serial number')}</button>
      </div>
      <div class="two">
        {#if link === 'address'}
          <div class="vn-field">
            <label for="sd-vendor">{t('Type')}</label>
            <select id="sd-vendor" class="vn-input" bind:value={vendor}>
              {#each VENDORS as v (v.id)}<option value={v.id}>{v.label}</option>{/each}
            </select>
          </div>
          <div class="vn-field">
            <label for="sd-host">{t('IP address or host name')}</label>
            <input id="sd-host" class="vn-input vn-input--mono" maxlength="253" placeholder="192.168.1.64" bind:value={host} oninput={forgetSeen} autocomplete="off" spellcheck="false" />
          </div>
          <div class="vn-field" class:vn-field--error={!portOk}>
            <label for="sd-port">{t('Port')}</label>
            <input id="sd-port" class="vn-input vn-input--mono" placeholder="80" inputmode="numeric" bind:value={port} aria-invalid={!portOk} />
            <span class="vn-field__help">{portOk ? t('Leave empty for the default.') : t('Enter a port from 1 to 65535')}</span>
          </div>
        {:else}
          <div class="vn-field">
            <label for="sd-serial">{t('Serial number')}</label>
            <input id="sd-serial" class="vn-input vn-input--mono" maxlength="64" bind:value={serial} autocomplete="off" spellcheck="false" />
            <span class="vn-field__help">{t('On the label of the device, or in its menu under System info.')}</span>
          </div>
        {/if}
        <div class="vn-field">
          <label for="sd-user">{t('User name')}</label>
          <input id="sd-user" class="vn-input" maxlength="128" bind:value={user} autocomplete="off" spellcheck="false" />
        </div>
        <div class="vn-field">
          <label for="sd-password">{t('Password')}</label>
          <PasswordInput id="sd-password" maxlength={256} bind:value={password} autocomplete="new-password" />
          <span class="vn-field__help">{old?.hasPassword ? t('A password is saved. Leave empty to keep it.') : t('Stored encrypted by the VNVR service on this computer.')}</span>
          {#if old?.hasPassword && !password}<label class="tick"><input type="checkbox" bind:checked={clearPassword} />{t('Remove the saved password')}</label>{/if}
        </div>
        <div class="vn-field">
          <label for="sd-name">{t('Name')}</label>
          <input placeholder={t('Optional')} id="sd-name" class="vn-input" maxlength="100" bind:value={name} autocomplete="off" />
        </div>
        {#if !editId}
          <div class="vn-field">
            <label for="sd-project">{t('Project')}</label>
            <select id="sd-project" class="vn-input" bind:value={projectId}>
              <option value="">{t('Not in a project')}</option>
              {#each site.data.projects as p (p.id)}
                <option value={p.id}>{p.name} · {site.data.customers.find((c) => c.id === p.customerId)?.name ?? ''}</option>
              {/each}
            </select>
          </div>
        {/if}
      </div>
    </form>
  {/if}

  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (target = null)}>{t('Cancel')}</button>
    {#if tab === 'manual'}
      <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="site-device-form" disabled={!complete || !!duplicate || busy}>{t('Save')}</button>
    {/if}
  {/snippet}
</Dialog>

<style>
  .mode { align-self: flex-start; }
  .two { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: var(--space-4); align-items: start; }
  .scanhead { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  .scanhead p { flex: 1 1 260px; margin: 0; }
  .tick { display: flex; gap: var(--space-2); align-items: center; font-weight: 400; }
</style>
