<script lang="ts">
  import Dialog from '../Dialog.svelte';
  import PasswordInput from '../PasswordInput.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import { t } from '../../lib/i18n.svelte.ts';
  import { webPost } from '../../core/web.ts';
  import { webError } from '../../lib/web-error.ts';
  import { webConfirm } from '../../lib/web-confirm.svelte.ts';

  let password = $state('');
  let error = $state('');
  let busy = $state(false);

  /** What the person agrees to, per method (internal/web/policy.go). */
  function risk(method: string): string {
    switch (method) {
      case 'devices.exportQr':
        return t('This shows the recorder’s user name and password as a code. Anyone who scans it can sign in to the recorder.');
      case 'hub.pair.start':
      case 'hub.pair.confirm':
        return t('This lets a phone watch and manage the cameras from anywhere, until you remove it.');
      case 'hub.handover.start':
        return t('This hands the server over to the customer’s phone, which then manages it.');
      case 'backup.set':
        return t('This changes where backups go and their password. A backup holds every camera password.');
      case 'backup.restore':
      case 'site.store.restore':
        return t('This replaces the data on this server with the data in the backup.');
      case 'storage.pictures.clear':
        return t('This deletes pictures on this server for good.');
      case 'site.store.backup':
      case 'file.download':
        return t('This file holds camera passwords, locked with its own password. Keep it safe.');
      case 'site.handover.build':
        return t('The handover package will hold camera passwords. Make it only if you are handing over yourself and the code is the one on the customer’s device.');
      case 'devices.update':
      case 'devices.config.set':
      case 'site.field.network':
        return t('The server will sign in to the camera at its new address. Check that the address is really this camera: whatever answers there receives its password.');
      case 'installer.bulkAdd':
        return t('The shared password will be sent to every address in the list.');
      case 'devices.password.change':
        return t('This changes the password of the camera or recorder itself.');
      case 'notify.config.set':
      case 'notify.link.start':
      case 'ai.gates.set':
      case 'ai.detectors.addHttp':
      case 'ai.cloud.service.set':
      case 'ai.cloud.checks.set':
      case 'ai.cloud.checks.test':
        return t('Alerts and camera pictures will be sent to a new place.');
      case 'hub.config.set':
      case 'hub.clients.update':
      case 'hub.cloud.login':
        return t('This changes who can reach this server and what they may do.');
      case 'hub.turn.set':
        return t('This changes which TURN server carries the video of devices that cannot connect directly, and whose account pays for it.');
      case 'handover.receive.apply':
        return t('This changes the cameras on this server as the handover package says.');
      default:
        return t('This needs the administrator password.');
    }
  }

  function close(ok: boolean) {
    password = '';
    error = '';
    webConfirm.answer(ok);
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    const method = webConfirm.method;
    if (!method || !password) return;
    busy = true;
    error = '';
    try {
      await webPost('confirm', { password, method });
      close(true);
    } catch (err) {
      error = webError(err);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open={webConfirm.method !== null} size="sm" title={t('Type the password again')} onclose={() => close(false)}>
  <form id="web-confirm" class="web-confirm" onsubmit={submit}>
    <div class="vn-banner vn-banner--warn" role="alert"><TriangleAlert /><div>{risk(webConfirm.method ?? '')}</div></div>
    <div class="vn-field">
      <label for="web-confirm-password">{t('Administrator password')}</label>
      <PasswordInput id="web-confirm-password" bind:value={password} autocomplete="current-password" />
      {#if error}<span class="web-confirm__error" role="alert">{error}</span>{/if}
    </div>
  </form>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => close(false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" form="web-confirm" disabled={busy || !password}>{t('Continue')}</button>
  {/snippet}
</Dialog>

<style>
  .web-confirm { display: flex; flex-direction: column; gap: var(--space-4); }
  .web-confirm__error { font-size: 13px; line-height: 18px; color: var(--danger); }
</style>
