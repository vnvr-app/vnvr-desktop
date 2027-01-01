<script lang="ts">
  // Edit a device after it was added: its name, how VNVR reaches it (address
  // and port, RTSP stream address, or serial number), its login and its camera
  // group. Opened from the Live list, a camera tile and Settings > Devices.
  // Saving always asks first (important actions warn): what changes, old →
  // new, and what can go wrong.
  import { untrack } from 'svelte';
  import Dialog from './Dialog.svelte';
  import PasswordInput from './PasswordInput.svelte';
  import VideoKeyHelp from './VideoKeyHelp.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { deviceErrorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { hubDeviceErrorText } from '../lib/hub.ts';
  import { VENDOR_LABELS, cloudProvider, deviceAddress, deviceKind, editFormOf, editPlan, hasVideoKey, MAX_VIDEO_KEY, splitRtspUrl, validateEdit, type EditErrors, type EditForm, type EditPlan } from '../lib/device-form.ts';
  import { isCamera } from '../lib/device-tree.ts';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import FolderPlus from '@lucide/svelte/icons/folder-plus';

  const device = $derived(app.editDeviceId ? app.device(app.editDeviceId) : undefined);
  const kind = $derived(device ? deviceKind(device) : 'direct');
  let form = $state<EditForm>({ name: '', host: '', port: '', rtspUrl: '', serial: '', username: '', password: '', videoKey: '', groupId: '' });
  let errors = $state<EditErrors>({});
  let plan = $state<EditPlan | null>(null);
  let ack = $state(false);
  let busy = $state(false);
  let saveError = $state('');

  // Fill the form each time the dialog opens on a device.
  $effect(() => {
    const id = app.editDeviceId;
    untrack(() => {
      const d = id ? app.device(id) : undefined;
      if (!d) return;
      form = editFormOf(d);
      errors = {};
      plan = null;
      saveError = '';
      // Opened from a tile that waits for this password.
      const lock = d.info.videoLock;
      if (lock === 'needed' || lock === 'wrong') setTimeout(() => document.getElementById('edit-video-key')?.focus(), 50);
    });
  });

  // A device removed meanwhile closes the dialog.
  $effect(() => {
    if (app.editDeviceId && !device) close();
  });

  function close() {
    if (busy) return;
    app.editDeviceId = null;
    plan = null;
  }

  function onRtspInput() {
    // Move a pasted login out of the address into the user name and password fields.
    const r = splitRtspUrl(form.rtspUrl);
    if (r && (r.username || r.password)) {
      form.rtspUrl = r.url;
      if (r.username) form.username = r.username;
      if (r.password) form.password = r.password;
    }
  }

  function review(e: SubmitEvent) {
    e.preventDefault();
    if (!device) return;
    errors = validateEdit(device, form);
    if (Object.keys(errors).length) return;
    const p = editPlan(device, form, app.groups, t('None'));
    if (!p.changes.length) {
      close();
      return;
    }
    saveError = '';
    ack = false;
    plan = p;
  }

  async function save() {
    if (!device || !plan) return;
    busy = true;
    saveError = '';
    try {
      const d = await app.core!.updateDevice(plan.update);
      await app.reloadDevices();
      busy = false;
      close();
      toast(t('{name} saved.', { name: d.name }));
    } catch (err) {
      saveError = (device.remote ? hubDeviceErrorText : deviceErrorText)(err, kind === 'rtsp');
    } finally {
      busy = false;
    }
  }

  const fieldError = (k: keyof EditForm) => (errors[k] ? t(errors[k]!) : '');
  const camera = $derived(!!device && isCamera(device));
  // A device of the Hub: its address stays there, so an empty field keeps it.
  const hub = $derived(device?.remote?.hubName ?? '');
</script>

<Dialog open={!!device && !plan} title={device ? (hub ? t('Edit {name} on the Hub', { name: device.name }) : t('Edit {name}', { name: device.name })) : ''} onclose={close}>
  {#if device}
    <form id="edit-device-form" class="vn-col" onsubmit={review} novalidate>
      <dl class="app-cfg__target">
        {#if hub}<div class="vn-kv"><dt>{t('Hub')}</dt><dd>{hub}</dd></div>{/if}
        <div class="vn-kv"><dt>{t('Type')}</dt><dd>{kind === 'rtsp' ? t('RTSP stream address') : t(VENDOR_LABELS[device.info.vendor])}{device.info.model ? ` · ${device.info.model}` : ''}</dd></div>
        <div class="vn-kv"><dt>{t('Cameras')}</dt><dd>{device.channels.length}</dd></div>
      </dl>
      {#if hub && kind !== 'attached'}<p class="app-edit__note">{t('The Hub does not show the address and login it uses. Fields left empty stay as they are on the Hub; a new address needs the password again.')}</p>{/if}
      <div class="vn-grid app-edit__grid">
        <div class="vn-field" class:vn-field--error={errors.name} style:grid-column="span 2">
          <label for="edit-name">{camera ? t('Camera name') : t('Device name')}</label>
          <input id="edit-name" class="vn-input" bind:value={form.name} maxlength="100" aria-invalid={!!errors.name} aria-describedby="edit-name-help" />
          <span class="vn-field__help" id="edit-name-help">{fieldError('name') || (camera ? t('Shown on the camera in lists and on the live wall.') : '')}</span>
        </div>
        {#if kind === 'rtsp'}
          <div class="vn-field" class:vn-field--error={errors.rtspUrl} style:grid-column="span 2">
            <label for="edit-rtsp">{t('Stream address')}</label>
            <input id="edit-rtsp" class="vn-input vn-input--mono" placeholder={hub ? t('Unchanged') : undefined} bind:value={form.rtspUrl} oninput={onRtspInput} aria-invalid={!!errors.rtspUrl} aria-describedby="edit-rtsp-help" autocomplete="off" spellcheck="false" />
            <span class="vn-field__help" id="edit-rtsp-help">{fieldError('rtspUrl') || t('Enter the user name and password below, not in the address.')}</span>
          </div>
        {:else if kind === 'cloud'}
          <div class="vn-field" class:vn-field--error={errors.serial} style:grid-column="span 2">
            <label for="edit-serial">{t('Serial number')}</label>
            <input id="edit-serial" class="vn-input vn-input--mono" placeholder={hub ? t('Unchanged') : undefined} bind:value={form.serial} aria-invalid={!!errors.serial} aria-describedby="edit-serial-help" autocomplete="off" spellcheck="false" />
            <span class="vn-field__help" id="edit-serial-help">{fieldError('serial') || t(cloudProvider(device.link)?.via ?? 'Via vendor cloud')}</span>
          </div>
        {:else if kind === 'direct'}
          <div class="vn-field" class:vn-field--error={errors.host}>
            <label for="edit-host">{t('IP address or host name')}</label>
            <input id="edit-host" class="vn-input vn-input--mono" placeholder={hub ? t('Unchanged') : undefined} bind:value={form.host} aria-invalid={!!errors.host} aria-describedby="edit-host-help" autocomplete="off" spellcheck="false" />
            {#if errors.host}<span class="vn-field__help" id="edit-host-help">{fieldError('host')}</span>{/if}
          </div>
          <div class="vn-field" class:vn-field--error={errors.port}>
            <label for="edit-port">{t('Port')}</label>
            <input id="edit-port" class="vn-input vn-input--mono" placeholder={hub ? t('Unchanged') : '80'} inputmode="numeric" bind:value={form.port} aria-invalid={!!errors.port} aria-describedby="edit-port-help" />
            <span class="vn-field__help" id="edit-port-help">{fieldError('port') || (hub ? '' : t('Leave empty for the default.'))}</span>
          </div>
        {/if}
        {#if kind !== 'attached'}
        <div class="vn-field">
          <label for="edit-user">{t('User name')}</label>
          <input id="edit-user" class="vn-input" bind:value={form.username} placeholder={t('Unchanged')} autocomplete="off" spellcheck="false" />
        </div>
        <div class="vn-field" class:vn-field--error={errors.password}>
          <label for="edit-password">{t('Password')}</label>
          <input id="edit-password" class="vn-input" type="password" bind:value={form.password} placeholder={t('Unchanged')} autocomplete="new-password" aria-invalid={!!errors.password} aria-describedby="edit-password-help" />
          <span class="vn-field__help" id="edit-password-help">{fieldError('password') || (hub ? t('Only to change the login the Hub uses. This does not change the password on the device.') : t('Only to change the login VNVR uses. This does not change the password on the device.'))}</span>
        </div>
        {/if}
        {#if hasVideoKey(device)}
          <div class="vn-field" style:grid-column="span 2">
            <label for="edit-video-key">{t('Stream encryption password')}</label>
            <PasswordInput id="edit-video-key" bind:value={form.videoKey} maxlength={MAX_VIDEO_KEY} placeholder={device.info.videoLock === 'open' ? t('Unchanged') : ''} autocomplete="new-password" aria-describedby="edit-video-key-help" />
            <span class="vn-field__help" id="edit-video-key-help">
              {#if device.info.videoLock}<VideoKeyHelp vendor={device.info.vendor} />{:else}{t('Only for a device that encrypts its video. Leave empty otherwise.')}{/if}
            </span>
          </div>
        {/if}
        {#if camera && !device.remote}
          <div class="vn-field" style:grid-column="span 2">
            <label for="edit-group">{t('Camera group')}</label>
            <div class="app-edit__group">
              <select id="edit-group" class="vn-input" bind:value={form.groupId} aria-describedby="edit-group-help">
                <option value="">{t('None, on its own')}</option>
                {#each app.groups as g (g.id)}<option value={g.id}>{g.name}</option>{/each}
              </select>
              <button type="button" class="vn-btn vn-btn--ghost" onclick={() => app.openGroupDialog({ oncreated: (id) => (form.groupId = id) })}><FolderPlus />{t('New group')}</button>
            </div>
            <span class="vn-field__help" id="edit-group-help">{t('Cameras in a group show under one heading, like the cameras of a recorder.')}</span>
          </div>
        {/if}
      </div>
    </form>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="edit-device-form">{t('Review and save')}</button>
  {/snippet}
</Dialog>

<!-- Every save asks here first: which device, what changes, old → new, and the risk. -->
<Dialog open={!!device && !!plan} title={device ? (hub ? t('Save changes to {name} on the Hub?', { name: device.name }) : t('Save changes to {name}?', { name: device.name })) : ''} onclose={() => !busy && (plan = null)}>
  {#if device && plan}
    <div class="vn-col">
      <dl class="app-cfg__target">
        <div class="vn-kv"><dt>{t('Device')}</dt><dd>{device.name}{device.info.model && device.info.model !== device.name ? ` · ${device.info.model}` : ''}</dd></div>
        {#if hub}
          <div class="vn-kv"><dt>{t('Hub')}</dt><dd>{hub}</dd></div>
        {:else}
          <div class="vn-kv"><dt>{t('Address')}</dt><dd class:vn-mono={!deviceAddress(device, t).cloud}>{kind === 'rtsp' ? device.rtspUrl : deviceAddress(device, t).text}</dd></div>
        {/if}
      </dl>
      <table class="app-cfg__diff">
        <thead><tr><th>{t('Setting')}</th><th>{t('Now')}</th><th>{t('After saving')}</th></tr></thead>
        <tbody>
          {#each plan.changes as c (c.label)}
            <tr>
              <td>{t(c.label)}</td>
              <td class="vn-mono">{c.secret ? '••••••' : c.from || (hub ? t('Kept on the Hub') : '—')}</td>
              <td class="vn-mono"><b>{c.secret ? t('New password') : c.to || '—'}</b></td>
            </tr>
          {/each}
        </tbody>
      </table>
      {#if hub}<p class="app-edit__note">{t('The change is made on the Hub {hub}, for everyone who views it.', { hub })}</p>{/if}
      {#if plan.reconnects}
        <div class="vn-banner vn-banner--warn" role="alert">
          <TriangleAlert />
          <div class="vn-col app-cfg__risk">
            <b>{t('Live view of this device restarts')}</b>
            <span>{t('VNVR first checks the new address and login with the device. If the device does not answer or refuses the login, nothing is saved.')}{hub ? ` ${t('Too many wrong tries can lock the login on the device.')}` : ''}</span>
            <span>{t('A wrong address that reaches another device would show that device’s cameras under this name. Recordings already made stay where they are.')}</span>
            <span>{t('This changes only how VNVR connects. The address and password on the device itself stay as they are.')}</span>
          </div>
        </div>
        <label class="app-cfg__ack"><input type="checkbox" bind:checked={ack} disabled={busy} />{t('I have checked the new address and login.')}</label>
      {/if}
      {#if plan.videoKey && !plan.reconnects}
        <div class="vn-banner vn-banner--warn" role="alert">
          <TriangleAlert />
          <div class="vn-col app-cfg__risk">
            <b>{t('Live view of this device restarts')}</b>
            <span>{t('VNVR first tries this password on the video of the device. If it does not fit, nothing is saved.')}</span>
            <span>{t('This does not change the password on the device.')}</span>
          </div>
        </div>
      {/if}
      {#if saveError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{saveError}</div></div>{/if}
    </div>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={() => (plan = null)}>{t('Back')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy || (!!plan?.reconnects && !ack)} onclick={save}>
      {#if busy}<LoaderCircle class="app-spin" />{t('Connecting…')}{:else}{t('Save')}{/if}
    </button>
  {/snippet}
</Dialog>

<style>
  /* Two equal columns: full-width name and address, then user name | password. */
  .app-edit__grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .app-edit__note { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .app-edit__group { display: flex; gap: var(--space-2); align-items: center; }
  .app-edit__group select { flex: 1; min-width: 0; }
</style>
