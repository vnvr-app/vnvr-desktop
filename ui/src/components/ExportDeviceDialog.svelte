<script lang="ts">
  // A device's login as the "export device" code the Dahua / KBVision phone
  // apps scan. Anyone who sees the code has the password, so it is asked for
  // first and drawn only here.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { savePicture } from '../lib/snapshot.ts';
  import type { DeviceExportQR } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { id }: { id: string } = $props();

  const device = $derived(app.device(id));
  let code = $state.raw<DeviceExportQR | null>(null);
  let busy = $state(false);
  let error = $state('');

  const close = () => (app.exportDeviceId = null);

  async function show() {
    busy = true;
    error = '';
    try {
      code = await app.core!.exportDeviceQr(id);
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  async function save() {
    if (!code || !device) return;
    const margin = 4;
    const unit = Math.ceil(800 / (code.qrSize + margin * 2));
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = (code.qrSize + margin * 2) * unit;
    const g = canvas.getContext('2d');
    if (!g) return;
    g.fillStyle = '#fff';
    g.fillRect(0, 0, canvas.width, canvas.height);
    g.scale(unit, unit);
    g.translate(margin, margin);
    g.fillStyle = '#000';
    g.fill(new Path2D(code.qr), 'evenodd');
    await savePicture(id, device.channels[0]?.index ?? 1, canvas.toDataURL('image/png').split(',')[1]);
  }
</script>

<Dialog open size="sm" title={t('Export as QR code')} onclose={close}>
  <div class="ex">
    <p><b>{device?.name}</b>{#if code} · <span class="ex-sn">SN: {code.serial}</span>{/if}</p>
    {#if code}
      <svg class="ex-qr" viewBox="-4 -4 {code.qrSize + 8} {code.qrSize + 8}" role="img" aria-label={t('QR code of this device')}>
        <rect x="-4" y="-4" width={code.qrSize + 8} height={code.qrSize + 8} fill="#fff" />
        <path d={code.qr} fill="#000" fill-rule="evenodd" shape-rendering="crispEdges" />
      </svg>
      <p class="ex-note">{t('Scan it in the phone app or in VNVR to add this device. P2P must be on in the device. Keep this code private.')}</p>
    {:else}
      <div class="vn-banner vn-banner--warn" role="alert">
        <TriangleAlert />
        <div>
          <b>{t('This code holds the user name and password.')}</b>
          <p>{t('Anyone who scans it, or a picture of it, can watch and control the device. Show it only to people who may have that.')}</p>
        </div>
      </div>
    {/if}
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  </div>
  {#snippet footer()}
    {#if code}
      <button class="vn-btn" onclick={save}>{t('Save picture')}</button>
      <button class="vn-btn vn-btn--primary" onclick={close}>{t('Done')}</button>
    {:else}
      <button class="vn-btn vn-btn--ghost" onclick={close}>{t('Cancel')}</button>
      <button class="vn-btn vn-btn--primary" disabled={busy} onclick={show}>{t('Show the code')}</button>
    {/if}
  {/snippet}
</Dialog>

<style>
  .ex { display: flex; flex-direction: column; align-items: center; gap: var(--space-3); text-align: center; }
  .ex p { margin: 0; }
  .ex-sn, .ex-note { color: var(--color-text-muted); }
  .ex-qr { width: min(100%, 320px); aspect-ratio: 1; border-radius: var(--radius-md); }
  .vn-banner { text-align: left; }
</style>
