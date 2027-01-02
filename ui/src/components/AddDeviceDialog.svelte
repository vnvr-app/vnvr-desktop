<script lang="ts">
  import BulkAddress from './BulkAddress.svelte';
  import WebcamPicker from './WebcamPicker.svelte';
  import ManyDevices from './ManyDevices.svelte';
  import { isWeb } from '../core/platform.ts';
  import DeviceBatch from './DeviceBatch.svelte';
  import { batchable, foundKey, type BatchState } from '../lib/device-batch.ts';
  // Add a recorder or camera: pick one found by discovery.scan, enter it by
  // hand, or reach it through the vendor's cloud by serial number. On a
  // computer that views a Hub it first asks where to add: here or on the Hub.
  import { untrack } from 'svelte';
  import Dialog from './Dialog.svelte';
  import PasswordInput from './PasswordInput.svelte';
  import VideoKeyHelp from './VideoKeyHelp.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { deviceErrorText, errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { hubDeviceErrorText, hubManageBlock, viewedHub } from '../lib/hub.ts';
  import { MAX_VIDEO_KEY, CLOUD_PROVIDERS, LAN_BRANDS, VENDOR_LABELS, applyBrand, brandRtsp, emptyForm, lanBrand, fromFound, scanBrand, splitRtspUrl, toCloudParams, toParams, oneCameraHint, unreachableHint, validate, validateCloud, type DeviceForm, type FormErrors } from '../lib/device-form.ts';
  import type { Found, Vendor } from '../core/index.ts';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Info from '@lucide/svelte/icons/info';
  import ImageUp from '@lucide/svelte/icons/image-up';
  import ClipboardList from '@lucide/svelte/icons/clipboard-list';
  import { ErrorCode, RpcError } from '../core/index.ts';
  import PackageOpen from '@lucide/svelte/icons/package-open';
  import ClipboardPaste from '@lucide/svelte/icons/clipboard-paste';
  import { deviceFromQr, qrFromImage, type QrDevice } from '../lib/qr.ts';

  type Tab = 'scan' | 'manual' | 'cloud' | 'webcam' | 'many';
  // A browser elsewhere may not turn on the cameras of the computer VNVR runs on.
  // The Hub's own cameras are added on the Hub, too.
  const TABS = $derived<Tab[]>(isWeb || app.addDeviceTo === 'hub' ? ['scan', 'manual', 'cloud', 'many'] : ['scan', 'manual', 'cloud', 'webcam', 'many']);

  // ---- where to add: this computer, or the Hub it views ----
  const hub = $derived(viewedHub(app.hub));
  const toHub = $derived(app.addDeviceTo === 'hub');
  const hubName = $derived(hub?.name ?? '');
  /** Why the Hub cannot be added to now; '' when it can. */
  const hubBlock = $derived(hubManageBlock(app.hub));
  const blocked = $derived(toHub && !!hubBlock);

  function setTarget(to: 'here' | 'hub') {
    if (to === app.addDeviceTo || busy || many?.running) return;
    app.addDeviceTo = to;
    // Nothing found or picked for one network is meant for the other.
    form = { ...emptyForm(), name: form.name, groupId: to === 'here' ? app.addDeviceGroupId : '' };
    errors = {};
    submitError = '';
    reportable = false;
    source = 'manual';
    found = [];
    states = {};
    ticked = [];
    scanned = bulk = false;
    scanError = '';
    qrError = '';
    qrDone = '';
    if (!TABS.includes(tab)) tab = 'scan';
    if (tab === 'scan') void scan();
  }
  let tab = $state<Tab>('scan');

  // ---- many devices: kept while another tab is open ----
  let manyList = $state<ReturnType<typeof ManyDevices>>();
  let manySeen = $state(false);
  const many = $derived(manyList?.status());
  /** Closing would lose lines, or stop adding: ask first. */
  let leaving = $state(false);
  function close() {
    if (many?.running || many?.left) leaving = true;
    else app.addDeviceOpen = false;
  }
  $effect(() => {
    if (tab === 'many') manySeen = true;
  });

  let form = $state<DeviceForm>(emptyForm());
  let errors = $state<FormErrors>({});
  let submitError = $state('');
  /** The last add reached the core and failed there: it has a report. */
  let reportable = $state(false);
  /** How the form was filled, for that report. */
  let source: 'scan' | 'manual' | 'qr' = 'manual';
  let busy = $state(false);
  /** The camera of this computer picked on the last tab. */
  let webcam = $state('');

  let scanning = $state(false);
  let scanned = $state(false);
  let found = $state<Found[]>([]);
  let scanError = $state('');
  let bulk = $state(false);

  // The Hub does not tell its devices' addresses; it refuses one it already has.
  const added = $derived(new Set(toHub ? [] : app.devices.filter((d) => !d.remote).map((d) => d.host)));
  // VNVR Hubs answer the scan too; they are listed apart and connected to on the Hub page.
  const devicesFound = $derived(found.filter((f) => !f.hub));
  const hubsFound = $derived(found.filter((f) => f.hub));

  // Ticked in the scan, to be added with one login.
  let ticked = $state<string[]>([]);
  let states = $state<Record<string, BatchState>>({});
  let batchOpen = $state(false);
  const tickable = $derived(devicesFound.filter((f) => !added.has(f.host) && batchable(f)));
  const chosen = $derived(tickable.filter((f) => ticked.includes(foundKey(f))));
  const allTicked = $derived(tickable.length > 0 && chosen.length === tickable.length);
  const tickAll = () => (ticked = allTicked ? [] : tickable.map(foundKey));

  /** The batch dialog is closed; all: every device it was given is dealt with. */
  function batchDone(all: boolean) {
    batchOpen = false;
    ticked = [];
    if (all) app.addDeviceOpen = false;
  }

  function connectHub() {
    app.addDeviceOpen = false;
    app.openHub('connect');
  }
  const vendors: Vendor[] = ['hikvision', 'dahua', 'onvif', 'rtsp'];

  // Reset each time the dialog opens; scan right away, it only takes a few seconds.
  $effect(() => {
    if (!app.addDeviceOpen) return;
    untrack(() => {
      tab = app.addDeviceTab;
      form = { ...emptyForm(), groupId: app.addDeviceGroupId };
      errors = {};
      submitError = '';
      source = 'manual';
      found = [];
      scanned = false;
      bulk = false;
      ticked = [];
      states = {};
      batchOpen = false;
      confirming = false;
      leaving = false;
      manySeen = tab === 'many';
      closeSealed();
      webcam = '';
      qrError = '';
      qrDone = '';
      const pick = app.addDevicePick;
      app.addDevicePick = null;
      if (pick) choose(pick);
      else if (tab === 'scan') void scan();
    });
  });

  let scanRun = 0;
  async function scan() {
    const run = ++scanRun;
    if (blocked) {
      scanning = false;
      return;
    }
    scanning = true;
    scanError = '';
    states = {};
    ticked = [];
    try {
      const list = await (toHub ? app.core!.remoteScan(3000) : app.core!.scan(3000));
      if (run === scanRun) found = list;
    } catch (e) {
      if (run === scanRun) scanError = toHub ? hubDeviceErrorText(e, false) : errorText(e);
    } finally {
      // A scan of the other network, or an older one, does not end this one.
      if (run === scanRun) {
        scanning = false;
        scanned = true;
      }
    }
  }

  function choose(f: Found) {
    form = fromFound(f, form);
    source = 'scan';
    errors = {};
    submitError = '';
    tab = 'manual';
    queueMicrotask(() => document.getElementById('dev-password')?.focus());
  }

  function onRtspInput() {
    // Move pasted credentials out of the URL into the user name and password fields.
    const r = splitRtspUrl(form.rtspUrl);
    if (r && (r.username || r.password)) {
      form.rtspUrl = r.url;
      if (r.username) form.username = r.username;
      if (r.password) form.password = r.password;
    }
  }

  /** Adding to the Hub asks first: where it goes, and who sees it. */
  let confirming = $state(false);

  function submit(e: SubmitEvent) {
    e.preventDefault();
    closeSealed();
    if (!toHub) return void add();
    if (blocked) return;
    errors = tab === 'cloud' ? validateCloud(form, provider) : validate(form);
    submitError = '';
    if (!Object.keys(errors).length) confirming = true;
  }

  // The device signs in, but encrypts its video: asked before it is added.
  let sealed = $state(false);
  let videoKey = $state('');
  let videoKeyError = $state('');
  /** 'later' adds the device without the password; its video stays shut. */
  let videoKeyMode: 'ask' | 'later' = 'ask';
  const encryption = () => (videoKeyMode === 'later' ? {} : { askVideoKey: true, ...(sealed && videoKey ? { videoKey } : {}) });

  function askVideoKey(err: unknown): boolean {
    if (RpcError.from(err).code !== ErrorCode.VideoKey) return false;
    videoKeyError = sealed && videoKey ? errorText(err) : '';
    if (!sealed) videoKey = '';
    sealed = true;
    queueMicrotask(() => document.getElementById('dev-video-key')?.focus());
    return true;
  }

  function addSealed(mode: 'ask' | 'later') {
    if (mode === 'ask' && !videoKey) {
      videoKeyError = t('Enter the password, or choose Enter later.');
      return;
    }
    videoKeyMode = mode;
    void (toHub ? addToHub() : add());
  }

  function closeSealed() {
    if (busy) return;
    sealed = false;
    videoKey = videoKeyError = '';
    videoKeyMode = 'ask';
  }

  async function addToHub() {
    busy = true;
    reportable = false;
    const rtsp = tab !== 'cloud' && form.vendor === 'rtsp';
    try {
      const { groupId: _, ...p } = tab === 'cloud' ? toCloudParams(form, provider) : toParams(form);
      const d = await app.core!.remoteAddDevice({ ...p, source, ...encryption() });
      await app.reloadDevices();
      app.addDeviceOpen = false;
      toast(t('{name} added to the Hub {hub}: {count, plural, one {# camera} other {# cameras}}.', { name: d.name, hub: hubName, count: d.channels.length }));
      const one = oneCameraHint(d);
      if (one) toast(t(one, { name: d.name }), { kind: 'danger', ms: 0 });
    } catch (err) {
      if (askVideoKey(err)) return;
      sealed = false;
      submitError = hubDeviceErrorText(err, rtsp);
    } finally {
      busy = false;
      confirming = false;
    }
  }

  async function add() {
    const cloud = tab === 'cloud';
    const local = tab === 'webcam';
    if (local && !webcam) return;
    errors = local ? {} : cloud ? validateCloud(form, provider) : validate(form);
    submitError = '';
    if (Object.keys(errors).length || (cloud && duplicate)) return;
    busy = true;
    try {
      reportable = false;
      const added = await app.core!.addDevice(local
        ? { vendor: 'webcam', serial: webcam, host: '', username: '', password: '', name: form.name.trim(), groupId: form.groupId }
        : { ...(cloud ? toCloudParams(form, provider) : toParams(form)), source, ...encryption() });
      await app.reloadDevices();
      app.addDeviceOpen = false;
      toast(t('{name} added: {count, plural, one {# camera} other {# cameras}}.', { name: added.name, count: added.channels.length }));
      const one = oneCameraHint(added);
      if (one) toast(t(one, { name: added.name }), { kind: 'danger', ms: 0 });
    } catch (err) {
      if (askVideoKey(err)) return;
      sealed = false;
      submitError = deviceErrorText(err, !cloud && form.vendor === 'rtsp');
      // Refused before the device was asked (bad details, already added): nothing to report.
      const { code } = RpcError.from(err);
      const hint = !cloud && !local && code === ErrorCode.Unreachable ? unreachableHint(form) : undefined;
      if (hint) submitError = t(hint);
      reportable = !local && code !== ErrorCode.Invalid && code !== ErrorCode.CoreUnavailable;
    } finally {
      busy = false;
    }
  }

  function selectTab(next: Tab) {
    if (next !== tab) {
      errors = {};
      submitError = '';
    }
    tab = next;
    if (next === 'scan' && !scanned && !scanning) void scan();
  }

  function onTabKey(e: KeyboardEvent) {
    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      e.preventDefault();
      const i = TABS.indexOf(tab) + (e.key === 'ArrowRight' ? 1 : -1);
      selectTab(TABS[(i + TABS.length) % TABS.length]);
      document.getElementById(`tab-${tab}`)?.focus();
    }
  }

  const brand = $derived(form.brand ? lanBrand(form.brand) : undefined);
  function onBrand(e: Event) {
    form = applyBrand(form, lanBrand((e.currentTarget as HTMLSelectElement).value));
    errors = {};
  }

  // Back on the brand's own type: its stream address is filled in again.
  function onVendor() {
    if (form.vendor === 'rtsp' && brand?.rtsp && !form.rtspUrl && form.host.trim()) form.rtspUrl = brandRtsp(brand, form.host);
  }

  let providerIndex = $state(0);
  const provider = $derived(CLOUD_PROVIDERS[providerIndex]);

  // ---- the serial from a picture of the P2P QR code ----
  let qrFile = $state<HTMLInputElement>();
  let reading = $state(false);
  let qrError = $state('');
  let qrDone = $state('');

  /** The device already in the list with this serial number, if any. */
  function addedAs(serial: string) {
    const s = serial.replace(/\s+/g, '').toUpperCase();
    return s ? app.devices.find((d) => !d.remote && (d.cloudSerial ?? '').toUpperCase() === s) : undefined;
  }
  const duplicate = $derived(tab === 'cloud' && !toHub ? addedAs(form.serial) : undefined);

  /** Puts what a code holds into the form, and says what is left to do. */
  function fill(d: QrDevice) {
    if (d.username) form.username = d.username;
    if (d.password) form.password = d.password;
    if (d.name) form.name = d.name;
    errors = {};
    submitError = '';
    source = 'qr';
    if (d.serial) form.serial = d.serial;
    else if (d.host) {
      form.host = d.host;
      tab = 'manual';
    }
    const done = d.safetyCode
      ? t('Serial number and safety code filled in. If you changed the password, type yours instead.')
      : d.password
        ? t('Device and password filled in. Add the device to finish.')
        : t('Serial number read from the QR code. Now enter the password.');
    qrDone = d.more ? `${done} ${t('The code holds more devices; this is the first.')}` : done;
    queueMicrotask(() => (d.password ? document.querySelector<HTMLElement>('button[form="add-device-form"]') : document.getElementById('dev-password'))?.focus());
  }

  async function readQr(picture: Blob) {
    reading = true;
    qrError = '';
    qrDone = '';
    try {
      const text = await qrFromImage(picture);
      const found = text === null ? null : await deviceFromQr(text);
      if (found) fill(found);
      else qrError = text === null ? t('No QR code found in this picture.') : t('This QR code holds no serial number.');
    } catch {
      qrError = t('Could not read this picture.');
    } finally {
      reading = false;
    }
  }

  function onQrFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // the same picture can be chosen again
    if (file) void readQr(file);
  }

  /** The clipboard's picture, null when it holds none. In the app the shell
   *  reads it, so one click is enough; a browser shows its own confirmation. */
  async function clipboardPicture(): Promise<Blob | null> {
    if ('__TAURI_INTERNALS__' in window) {
      const { invoke } = await import('@tauri-apps/api/core');
      const bytes = await invoke<ArrayBuffer>('clipboard_picture');
      return bytes.byteLength ? new Blob([bytes]) : null;
    }
    for (const item of await navigator.clipboard.read()) {
      const type = item.types.find((x) => x.startsWith('image/'));
      if (type) return item.getType(type);
    }
    return null;
  }

  async function pasteQr() {
    qrError = '';
    qrDone = '';
    try {
      const picture = await clipboardPicture();
      if (picture) await readQr(picture);
      else qrError = t('There is no picture in the clipboard.');
    } catch {
      qrError = t('Press {key} to paste the picture.', { key: /Mac/.test(navigator.platform) ? '⌘V' : 'Ctrl+V' });
    }
  }

  /** ⌘V / Ctrl+V with a picture, anywhere on the vendor cloud tab. */
  function onPaste(e: ClipboardEvent) {
    if (!app.addDeviceOpen || tab !== 'cloud') return;
    const file = [...(e.clipboardData?.files ?? [])].find((f) => f.type.startsWith('image/'));
    if (!file) return;
    e.preventDefault();
    void readQr(file);
  }

  const fieldError = (k: keyof DeviceForm) => (errors[k] ? t(errors[k]!) : '');
</script>

<svelte:window onpaste={onPaste} />

{#snippet failure()}
  <div class="vn-banner vn-banner--danger app-add-error" role="alert">
    <TriangleAlert />
    <div>{submitError}</div>
    {#if reportable}
      <button type="button" class="vn-btn" onclick={() => (app.reportTarget = {})} title={t('A report without passwords or addresses, to send to the VNVR team')}><ClipboardList />{t('Error details')}</button>
    {/if}
  </div>
{/snippet}

{#snippet passwordHelp()}{toHub ? t('Sent encrypted to the Hub and stored only there.') : t('Stored encrypted by the VNVR service on this computer.')}{/snippet}

<Dialog open={app.addDeviceOpen} size="lg" title={toHub ? t('Add device to the Hub') : t('Add device')} persistent={!!many?.left || !!many?.running} onclose={close}>
  {#snippet tabs()}
    <div class="vn-tabs" role="tablist" aria-label={t('How to add')}>
      <button id="tab-scan" role="tab" aria-selected={tab === 'scan'} aria-controls="panel-scan" tabindex={tab === 'scan' ? 0 : -1} onclick={() => selectTab('scan')} onkeydown={onTabKey}>{t('Scan network')}</button>
      <button id="tab-manual" role="tab" aria-selected={tab === 'manual'} aria-controls="panel-manual" tabindex={tab === 'manual' ? 0 : -1} onclick={() => selectTab('manual')} onkeydown={onTabKey}>{t('Enter manually')}</button>
      <button id="tab-cloud" role="tab" aria-selected={tab === 'cloud'} aria-controls="panel-cloud" tabindex={tab === 'cloud' ? 0 : -1} onclick={() => selectTab('cloud')} onkeydown={onTabKey}>{t('Via vendor cloud (P2P)')}</button>
      {#if TABS.includes('webcam')}<button id="tab-webcam" role="tab" aria-selected={tab === 'webcam'} aria-controls="panel-webcam" tabindex={tab === 'webcam' ? 0 : -1} onclick={() => selectTab('webcam')} onkeydown={onTabKey}>{t('Webcam/Capture device')}</button>{/if}
      <button id="tab-many" role="tab" aria-selected={tab === 'many'} aria-controls="panel-many" tabindex={tab === 'many' ? 0 : -1} onclick={() => selectTab('many')} onkeydown={onTabKey}>{t('Add in bulk')}</button>
    </div>
  {/snippet}

  {#if hub}
    <div class="vn-card app-add-to">
      <div class="app-add-to__row">
        <b id="add-to-label">{t('Add to')}</b>
        <div class="vn-seg" role="group" aria-labelledby="add-to-label">
          <button type="button" aria-pressed={!toHub} disabled={busy || many?.running} onclick={() => setTarget('here')}>{t('This computer')}</button>
          <button type="button" aria-pressed={toHub} disabled={busy || many?.running || (!toHub && !!hubBlock)} onclick={() => setTarget('hub')}>{t('Hub {name}', { name: hub.name })}</button>
        </div>
      </div>
      {#if toHub && hubBlock}
        <div class="vn-banner vn-banner--warn" role="alert"><TriangleAlert /><div>{hubBlock}</div></div>
      {:else}
        <p>{toHub
          ? t('The Hub {name} finds the device on its own network, signs in to it and keeps the login. Everyone who may see all of its cameras sees the new ones.', { name: hub.name })
          : t('Only this computer gets the device. The Hub {name} and those who view it do not see it.', { name: hub.name })}</p>
        {#if hubBlock}<p>{hubBlock}</p>{/if}
      {/if}
    </div>
  {/if}
  {#if tab === 'scan'}
    <div id="panel-scan" role="tabpanel" aria-labelledby="tab-scan" class="vn-col">
      <div class="app-actions app-actions--end" style:align-items="center" style:flex-wrap="wrap">
        <p style:flex-basis="100%">{toHub ? t('The Hub looks for recorders and cameras on the networks it is connected to.') : t('Looks for recorders and cameras on the networks this computer is connected to. Nothing is sent outside your network.')}</p>
        {#if !toHub && devicesFound.some((f) => !added.has(f.host) && f.vendor && f.vendor !== 'rtsp' && f.activated !== false)}
          <button class="vn-btn vn-btn--ghost" aria-pressed={bulk} onclick={() => (bulk = !bulk)} title={t('Give several new devices their addresses at once, before adding them')}>{t('Set addresses')}</button>
        {/if}
        {#if tickable.length > 1 && !bulk}
          <button class="vn-btn vn-btn--soft" onclick={tickAll}>{allTicked ? t('Clear selection') : t('Select all')}</button>
        {/if}
        <button class="vn-btn" onclick={scan} disabled={scanning || blocked}>
          {#if scanning}<LoaderCircle class="app-spin" />{t('Scanning…')}{:else}<ScanSearch />{t('Scan again')}{/if}
        </button>
      </div>
      {#if scanError}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{scanError}</div></div>
      {/if}
      {#if bulk && devicesFound.length}
        <BulkAddress found={devicesFound.filter((f) => !added.has(f.host))} onclose={() => (bulk = false)} ondone={scan} />
      {:else if devicesFound.length}
        <div class="vn-card app-found" aria-busy={scanning}>
          {#each devicesFound as f (f.host + (f.mac ?? ''))}
            {@const isAdded = added.has(f.host)}
            {@const fBrand = scanBrand(f)}
            <div class="vn-row">
              {#if !isAdded && batchable(f)}
                <input type="checkbox" value={foundKey(f)} bind:group={ticked} aria-label={t('Add {name} with the others', { name: f.host })} />
              {:else}
                <span class="app-found__nobox"></span>
              {/if}
              <div class="vn-row__main">
                <b>{f.model ?? t('Unknown model')}{fBrand ? ` · ${fBrand.label}` : f.vendor ? ` · ${VENDOR_LABELS[f.vendor]}` : ''}</b>
                <span>{f.host}{f.port && f.port !== 80 ? `:${f.port}` : ''}{f.mac ? ` · ${f.mac}` : ''} · {f.via === 'port' ? 'TCP' : f.via.toUpperCase()} · {f.interface}</span>
              </div>
              {#if f.activated === false}
                <span class="vn-badge vn-badge--warn" title={t('Set a password on this device first. It is still in factory state.')}><span class="vn-badge__dot"></span>{t('Not activated')}</span>
              {/if}
              {#if isAdded}
                <span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('Added')}</span>
              {:else}
                <button class="vn-btn vn-btn--soft" onclick={() => choose(f)} disabled={f.activated === false}>{t('Select')}</button>
              {/if}
            </div>
          {/each}
        </div>
      {:else if scanned && !scanning && !scanError}
        <div class="vn-card"><p>{toHub ? t('No devices found. Check that the Hub is on the same network as the device, or enter the device by hand.') : t('No devices found. Check that this computer is on the same network, or enter the device by hand.')}</p>
          <div><button class="vn-btn vn-btn--soft" onclick={() => selectTab('manual')}>{t('Enter manually')}</button></div>
        </div>
      {/if}
      {#if hubsFound.length && !bulk && !toHub}
        <div class="vn-card app-found">
          <div class="vn-card__title">{t('VNVR Hubs on this network')}</div>
          {#each hubsFound as f (f.hub!.id)}
            <div class="vn-row">
              <div class="vn-row__main">
                <b>{f.hub!.name}</b>
                <span>{f.host} · {f.interface}</span>
              </div>
              {#if app.hub?.remote?.hubId === f.hub!.id}
                <span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('Paired')}</span>
              {:else}
                <button class="vn-btn vn-btn--soft" onclick={connectHub} title={t('A Hub is not added as a device: connect to it to view its cameras')}>{t('Connect')}</button>
              {/if}
            </div>
          {/each}
        </div>
      {/if}
    </div>
  {:else if tab === 'many'}
    <!-- Shown below: its lines stay while another tab is open. -->
  {:else if tab === 'webcam'}
    <div id="panel-webcam" role="tabpanel" aria-labelledby="tab-webcam">
    <form id="add-device-form" class="vn-col" onsubmit={submit} novalidate>
      {#if submitError}
        {@render failure()}
      {/if}
      <WebcamPicker bind:chosen={webcam} bind:name={form.name} bind:groupId={form.groupId} disabled={busy} />
    </form>
    </div>
  {:else if tab === 'cloud'}
    <div id="panel-cloud" role="tabpanel" aria-labelledby="tab-cloud">
    <form id="add-device-form" class="vn-col" onsubmit={submit} novalidate>
      {#if duplicate}
        <div class="vn-banner vn-banner--warn" role="alert"><TriangleAlert /><div>{t('This device is already in your list as {name}.', { name: duplicate.name })}</div></div>
      {:else if submitError}
        {@render failure()}
      {/if}
      {#if CLOUD_PROVIDERS.length > 1}
        <div class="vn-field">
          <label for="dev-provider">{t('Service')}</label>
          <select id="dev-provider" class="vn-input" bind:value={providerIndex}>
            {#each CLOUD_PROVIDERS as p, i (p.link)}<option value={i}>{t(p.label)}</option>{/each}
          </select>
        </div>
      {/if}
      <div class="app-qr">
        <div class="app-qr__buttons">
          <button type="button" class="vn-btn vn-btn--soft vn-btn--lg" disabled={reading} onclick={() => qrFile?.click()}><ImageUp />{t('Choose QR picture')}</button>
          <button type="button" class="vn-btn vn-btn--soft vn-btn--lg" disabled={reading} onclick={pasteQr}><ClipboardPaste />{t('Paste QR picture')}</button>
          <input bind:this={qrFile} type="file" accept="image/*" hidden onchange={onQrFile} />
        </div>
        {#if reading}<p class="app-qr__msg" role="status"><LoaderCircle class="app-spin" />{t('Reading the picture…')}</p>
        {:else if qrError}<p class="app-qr__msg app-qr__msg--bad" role="alert">{qrError}</p>
        {:else if qrDone}<p class="app-qr__msg app-qr__msg--ok" role="status">{qrDone}</p>{/if}
        <p class="app-qr__or">{t('Or enter it by hand')}</p>
      </div>
      <div class="vn-grid app-cloud-grid">
        <div class="vn-field" class:vn-field--error={errors.serial}>
          <label for="dev-serial">{t('Serial number')}</label>
          <input id="dev-serial" class="vn-input vn-input--mono" bind:value={form.serial} aria-invalid={!!errors.serial} aria-describedby="dev-serial-help" autocomplete="off" spellcheck="false" />
          <span class="vn-field__help" id="dev-serial-help">{fieldError('serial') || t('On the label of the device, or in its menu under System info.')}</span>
        </div>
        <div class="vn-field" class:vn-field--error={errors.username}>
          <label for="dev-user">{t('User name')}</label>
          <input id="dev-user" class="vn-input" bind:value={form.username} aria-invalid={!!errors.username} aria-describedby="dev-user-help" autocomplete="off" spellcheck="false" />
          {#if errors.username}<span class="vn-field__help" id="dev-user-help">{fieldError('username')}</span>{/if}
        </div>
        <div class="vn-field" class:vn-field--error={errors.password}>
          <label for="dev-password">{t('Password')}</label>
          <PasswordInput id="dev-password" bind:value={form.password} autocomplete="new-password" aria-describedby="dev-password-help" />
          <span class="vn-field__help" id="dev-password-help">{fieldError('password') || t("The device's own password, not the one of the vendor's app account.")} {@render passwordHelp()}</span>
        </div>
        <div class="vn-field">
          <label for="dev-name">{t('Name')}</label>
          <input id="dev-name" class="vn-input" placeholder={t('Optional')} bind:value={form.name} />
        </div>
      </div>
      <p class="app-qr__note">{t(provider.note)}</p>
    </form>
    </div>
  {:else}
    <div id="panel-manual" role="tabpanel" aria-labelledby="tab-manual">
    <form id="add-device-form" class="vn-col" onsubmit={submit} novalidate>
      {#if submitError}
        {@render failure()}
      {/if}
      <div class="vn-grid">
        <div class="vn-field">
          <label for="dev-brand">{t('Brand')}</label>
          <select id="dev-brand" class="vn-input" value={form.brand} onchange={onBrand} aria-describedby={brand ? 'dev-brand-hint' : undefined}>
            <option value="">{t('Other or not sure')}</option>
            {#each LAN_BRANDS as b (b.id)}<option value={b.id}>{b.label}</option>{/each}
          </select>
        </div>
        <div class="vn-field">
          <label for="dev-vendor">{t('Type')}</label>
          <select id="dev-vendor" class="vn-input" bind:value={form.vendor} onchange={onVendor}>
            <option value="">{t('Detect automatically')}</option>
            {#each vendors as v (v)}<option value={v}>{v === 'rtsp' ? t('RTSP stream address') : VENDOR_LABELS[v]}</option>{/each}
          </select>
        </div>
        {#if form.vendor === 'rtsp'}
          <div class="vn-field" class:vn-field--error={errors.rtspUrl} style:grid-column="1 / -1">
            <label for="dev-rtsp">{t('Stream address')}</label>
            <input id="dev-rtsp" class="vn-input vn-input--mono" placeholder={brand?.rtsp ? brandRtsp(brand, '') : 'rtsp://192.168.1.64:554/stream1'} bind:value={form.rtspUrl} oninput={onRtspInput} aria-invalid={!!errors.rtspUrl} aria-describedby="dev-rtsp-help" autocomplete="off" spellcheck="false" />
            <span class="vn-field__help" id="dev-rtsp-help">{fieldError('rtspUrl') || t('Enter the user name and password below, not in the address.')}</span>
          </div>
        {:else}
          <div class="vn-field" class:vn-field--error={errors.host}>
            <label for="dev-host">{t('IP address or host name')}</label>
            <input id="dev-host" class="vn-input vn-input--mono" placeholder="192.168.1.64" bind:value={form.host} aria-invalid={!!errors.host} aria-describedby="dev-host-help" autocomplete="off" spellcheck="false" />
            {#if errors.host}<span class="vn-field__help" id="dev-host-help">{fieldError('host')}</span>{/if}
          </div>
          <div class="vn-field" class:vn-field--error={errors.port}>
            <label for="dev-port">{t('Port')}</label>
            <input id="dev-port" class="vn-input vn-input--mono" placeholder="80" inputmode="numeric" bind:value={form.port} aria-invalid={!!errors.port} aria-describedby="dev-port-help" />
            <span class="vn-field__help" id="dev-port-help">{fieldError('port') || t('Leave empty for the default.')}</span>
          </div>
        {/if}
        <div class="vn-field" class:vn-field--error={errors.username}>
          <label for="dev-user">{t('User name')}</label>
          <input id="dev-user" class="vn-input" bind:value={form.username} aria-invalid={!!errors.username} aria-describedby="dev-user-help" autocomplete="off" spellcheck="false" />
          {#if errors.username}<span class="vn-field__help" id="dev-user-help">{fieldError('username')}</span>{/if}
        </div>
        <div class="vn-field">
          <label for="dev-password">{t('Password')}</label>
          <PasswordInput id="dev-password" bind:value={form.password} autocomplete="new-password" aria-describedby="dev-password-help" />
          <span class="vn-field__help" id="dev-password-help">{@render passwordHelp()}</span>
        </div>
        <div class="vn-field" style:grid-column={form.vendor === 'rtsp' || (app.groups.length && !toHub) ? undefined : '1 / -1'}>
          <label for="dev-name">{t('Name')}</label>
          <input id="dev-name" class="vn-input" placeholder={t('Optional')} bind:value={form.name} />
        </div>
        {#if app.groups.length && !toHub}
          <div class="vn-field" style:grid-column={form.vendor === 'rtsp' ? '1 / -1' : 'span 2'}>
            <label for="dev-group">{t('Camera group')}</label>
            <select id="dev-group" class="vn-input" bind:value={form.groupId} aria-describedby="dev-group-help">
              <option value="">{t('None, on its own')}</option>
              {#each app.groups as g (g.id)}<option value={g.id}>{g.name}</option>{/each}
            </select>
            <span class="vn-field__help" id="dev-group-help">{t('For a single camera. For a recorder, choose its cameras in the group after adding it.')}</span>
          </div>
        {/if}
      </div>
      {#if brand}
        <div id="dev-brand-hint" class="vn-banner" class:vn-banner--warn={brand.limited} class:app-brand-hint={!brand.limited}>
          {#if brand.limited}<TriangleAlert />{:else}<Info />{/if}<div>{t(brand.hint)}</div>
        </div>
      {/if}
    </form>
    </div>
  {/if}

  {#if manySeen}
    <div id="panel-many" role="tabpanel" aria-labelledby="tab-many" hidden={tab !== 'many'}>
      <ManyDevices bind:this={manyList} hub={toHub ? hubName : ''} disabled={blocked} ondone={() => (app.addDeviceOpen = false)} />
    </div>
  {/if}

  {#snippet footer()}
    {#if !toHub}<button class="vn-btn vn-btn--ghost vn-btn--lg app-receive" onclick={() => app.openReceive()}><PackageOpen />{t('Receive handover')}</button>{/if}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{tab === 'many' && many?.added ? t('Close') : t('Cancel')}</button>
    {#if tab === 'many'}
      {#if many?.running}
        <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={many.stopping} onclick={() => manyList?.stop()}>{t('Stop')}</button>
      {:else}
        <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="many-devices-form" disabled={!many?.ready || blocked}>{t('{count, plural, one {Add # device} other {Add # devices}}', { count: many?.count ?? 0 })}</button>
      {/if}
    {:else if tab !== 'scan'}
      <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="add-device-form" disabled={busy || blocked || (tab === 'webcam' && !webcam)}>
        {#if busy}<LoaderCircle class="app-spin" />{tab === 'cloud' ? t('Connecting through P2P…') : tab === 'webcam' ? t('Opening the camera…') : t('Connecting…')}{:else}{toHub ? t('Add to the Hub') : t('Add device')}{/if}
      </button>
    {:else if chosen.length && !bulk}
      <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={blocked} onclick={() => (batchOpen = true)}>{t('{count, plural, one {Add # device} other {Add # devices}}', { count: chosen.length })}</button>
    {:else}
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={() => selectTab('manual')}>{t('Enter manually')}</button>
    {/if}
  {/snippet}
</Dialog>

<Dialog open={app.addDeviceOpen && leaving} size="sm" title={many?.running ? t('Stop adding and close?') : t('Close without adding?')} onclose={() => (leaving = false)}>
  <p>{many?.running
    ? t('The device being added now is finished first. The ones still waiting are not added. Devices already added stay.')
    : t('{count, plural, one {# device in the list is} other {# devices in the list are}} not added yet. The list is not kept after you close.', { count: many?.left ?? 0 })}</p>
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (leaving = false)}>{many?.running ? t('Keep adding') : t('Back to the list')}</button>
    <button class="vn-btn vn-btn--primary" onclick={() => (app.addDeviceOpen = false)}>{many?.running ? t('Stop and close') : t('Close')}</button>
  {/snippet}
</Dialog>

<DeviceBatch open={batchOpen} devices={chosen} hub={toHub ? hubName : ''} bind:states onclose={batchDone} />

<!-- After the sign-in: the device encrypts its video, which needs a password of its own. -->
<Dialog open={app.addDeviceOpen && sealed} title={t('This device encrypts its video')} onclose={closeSealed}>
  <form id="video-key-form" class="vn-col" onsubmit={(e) => { e.preventDefault(); addSealed('ask'); }} novalidate>
    <div class="vn-banner" role="status"><Info /><div>{t('The user name and password are right. To show the video, VNVR also needs the stream encryption password.')}</div></div>
    <div class="vn-field" class:vn-field--error={videoKeyError}>
      <label for="dev-video-key">{t('Stream encryption password')}</label>
      <PasswordInput id="dev-video-key" bind:value={videoKey} maxlength={MAX_VIDEO_KEY} autocomplete="new-password" disabled={busy} aria-invalid={!!videoKeyError} aria-describedby="dev-video-key-help" />
      <span class="vn-field__help" id="dev-video-key-help">{#if videoKeyError}{videoKeyError}{:else}<VideoKeyHelp vendor={form.vendor} />{/if}</span>
    </div>
    <p class="app-qr__note">{t('Without it the device can be added, but its cameras show no video until you enter it in Edit device.')}</p>
  </form>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={() => addSealed('later')}>{t('Enter later')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="video-key-form" disabled={busy || blocked}>
      {#if busy}<LoaderCircle class="app-spin" />{t('Connecting…')}{:else}{toHub ? t('Add to the Hub') : t('Add device')}{/if}
    </button>
  {/snippet}
</Dialog>

<Dialog open={app.addDeviceOpen && confirming} title={t('Add this device to the Hub {hub}?', { hub: hubName })} onclose={() => !busy && (confirming = false)}>
  <div class="vn-col">
    <dl class="app-cfg__target">
      <div class="vn-kv"><dt>{t('Hub')}</dt><dd>{hubName}</dd></div>
      {#if tab === 'cloud'}
        <div class="vn-kv"><dt>{t('Serial number')}</dt><dd class="vn-mono">{form.serial.trim()}</dd></div>
      {:else}
        <div class="vn-kv"><dt>{t('Address')}</dt><dd class="vn-mono">{form.vendor === 'rtsp' ? form.rtspUrl.trim() : `${form.host.trim()}${form.port.trim() ? `:${form.port.trim()}` : ''}`}</dd></div>
      {/if}
      <div class="vn-kv"><dt>{t('User name')}</dt><dd>{form.username.trim()}</dd></div>
      {#if form.name.trim()}<div class="vn-kv"><dt>{t('Name')}</dt><dd>{form.name.trim()}</dd></div>{/if}
    </dl>
    <div class="vn-banner vn-banner--warn">
      <TriangleAlert />
      <div class="vn-col app-cfg__risk">
        <span>{t('The Hub signs in to the device and stores this login. It is not kept on this computer.')}</span>
        <span>{t('Everyone who may see all cameras of the Hub sees the new ones.')}</span>
        <span>{t('Too many wrong tries can lock the login on the device.')}</span>
      </div>
    </div>
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={() => (confirming = false)}>{t('Back')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy || blocked} onclick={addToHub}>
      {#if busy}<LoaderCircle class="app-spin" />{t('Connecting…')}{:else}{t('Add to the Hub')}{/if}
    </button>
  {/snippet}
</Dialog>

<style>
  /* On the far side of the footer: another way in, not a step of this form. */
  .app-receive { margin-right: auto; }
  .app-add-to { gap: var(--space-2); }
  .app-add-to p { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .app-add-to__row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
  /* Two equal columns: serial | user name, password | name. */
  .app-add-error { flex-wrap: wrap; align-items: center; }
  .app-add-error > div { flex: 1; min-width: 200px; }
  .app-qr { display: flex; flex-direction: column; gap: var(--space-2); }
  .app-qr__buttons { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: var(--space-3); }
  .app-qr__msg { display: flex; align-items: center; gap: 6px; margin: 0; font-size: 13px; }
  .app-qr__msg--bad { color: var(--danger); }
  .app-qr__msg--ok { color: var(--ok); }
  .app-qr__or { display: flex; align-items: center; gap: var(--space-3); margin: var(--space-1) 0 0; font-size: 12px; color: var(--ink-muted); }
  .app-qr__or::before, .app-qr__or::after { content: ''; flex: 1; border-top: 1px solid var(--line-100); }
  .app-qr__note { margin: 0; font-size: 12px; color: var(--ink-muted); }
  .app-cloud-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .app-brand-hint { background: var(--surface-2, transparent); color: var(--ink-muted); padding-left: 0; }
  .app-brand-hint :global(svg) { stroke: var(--ink-muted); }
</style>
