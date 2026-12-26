<script lang="ts">
  // Backup of the installer's records (customers, projects, camera logins and
  // the handover key) under a password, as one .vnvrbak file the phone reads
  // too (docs/reference/handover.md).
  import { revealLabel } from '../../lib/reveal.ts';
  import { isWeb } from '../../core/platform.ts';
  import { t, currentLanguage } from '../../lib/i18n.svelte.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { fileBase64 } from '../../lib/export-file.ts';
  import { isTauri, revealPath } from '../../core/tauri.ts';
  import { handoverError, MAX_BACKUP_BYTES, MIN_PASSWORD, type BackupInfo } from '../../lib/site/handover.ts';
  import Dialog from '../Dialog.svelte';
  import PasswordInput from '../PasswordInput.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import FileUp from '@lucide/svelte/icons/file-up';
  import FolderOpen from '@lucide/svelte/icons/folder-open';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let password = $state('');
  let again = $state('');
  let savedPath = $state('');
  let fileName = $state('');
  let data = $state.raw('');
  let restorePassword = $state('');
  let info = $state.raw<BackupInfo | null>(null);
  let mode = $state<'merge' | 'replace'>('merge');
  let keyPick = $state<'phone' | 'backup' | null>(null);
  let asking = $state(false);
  let sure = $state(false);
  let restored = $state(false);
  let busy = $state<'save' | 'restore' | ''>('');
  let saveError = $state('');
  let restoreError = $state('');
  let fileInput = $state<HTMLInputElement>();

  // Two different handover codes: the person says which one stays. "phone" is
  // the core's word for this computer's.
  const twoKeys = $derived(!!info?.fingerprint && !!info.currentFingerprint && info.fingerprint !== info.currentFingerprint);
  const key = $derived(keyPick ?? (mode === 'replace' ? 'backup' : 'phone'));
  const when = (ms: number) => new Intl.DateTimeFormat(currentLanguage(), { dateStyle: 'medium', timeStyle: 'short' }).format(ms);

  async function save() {
    busy = 'save';
    saveError = '';
    savedPath = '';
    try {
      const r = await site.call<{ path: string }>('store.backup', { password });
      savedPath = r.path;
      password = '';
      again = '';
    } catch (e) {
      saveError = handoverError(e);
    } finally {
      busy = '';
    }
  }

  async function pick(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // the same file can be chosen again
    if (!file) return;
    info = null;
    data = '';
    fileName = '';
    keyPick = null;
    restored = false;
    restoreError = '';
    if (file.size > MAX_BACKUP_BYTES) {
      restoreError = t('This backup is too large to open here');
      return;
    }
    try {
      data = await fileBase64(file);
      fileName = file.name;
    } catch {
      restoreError = t('The file was not found');
    }
  }

  async function restoring(f: () => Promise<unknown>) {
    busy = 'restore';
    restoreError = '';
    try {
      await f();
    } catch (e) {
      restoreError = handoverError(e);
    } finally {
      busy = '';
    }
  }

  const look = () => restoring(async () => (info = await site.call<BackupInfo>('store.inspectBackup', { data, password: restorePassword })));

  const restore = () =>
    restoring(async () => {
      asking = false;
      await site.call('store.restore', { data, password: restorePassword, mode, key });
      restored = true;
      info = null;
      data = '';
      fileName = '';
      restorePassword = '';
    });
</script>

<section class="vn-card bk">
  <h2 class="vn-card__title">{t('Back up')}</h2>
  <p>{t('One file with your customers, projects, camera logins and your handover code, so customers still recognise you on another computer or phone.')}</p>
  <p class="bk-muted">{t('Without the password the file cannot be opened. It cannot be recovered.')}</p>
  <div class="vn-field">
    <label for="bk-password">{t('Password (at least 8 characters)')}</label>
    <PasswordInput id="bk-password" autocomplete="new-password" bind:value={password} />
  </div>
  <div class="vn-field">
    <label for="bk-again">{t('Type it again')}</label>
    <PasswordInput id="bk-again" autocomplete="new-password" bind:value={again} />
  </div>
  {#if again && again !== password}<p class="bk-muted">{t('The two passwords differ.')}</p>{/if}
  <div class="app-actions">
    <button class="vn-btn vn-btn--primary" disabled={!!busy || [...password].length < MIN_PASSWORD || again !== password} onclick={save}>
      {#if busy === 'save'}<LoaderCircle class="app-spin" />{/if}{t('Make the backup file')}
    </button>
  </div>
  {#if savedPath}
    <p role="status">{t('Saved: {path}', { path: savedPath })}</p>
    <p class="bk-muted">{t('Copy it somewhere other than this computer.')}</p>
    {#if isTauri() || isWeb}<button class="vn-btn vn-btn--ghost" onclick={() => void revealPath(savedPath).catch(() => undefined)}><FolderOpen />{revealLabel()}</button>{/if}
  {/if}
  {#if saveError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{saveError}</div></div>{/if}
</section>

<section class="vn-card bk">
  <h2 class="vn-card__title">{t('Restore')}</h2>
  <p>{t('A backup made on this computer or on a phone.')}</p>
  <div class="app-actions">
    <button class="vn-btn" disabled={!!busy} onclick={() => fileInput?.click()}><FileUp />{t('Choose a backup file')}</button>
    <input bind:this={fileInput} type="file" accept=".vnvrbak" hidden onchange={pick} />
  </div>
  {#if data}
    <p class="bk-muted">{fileName}</p>
    <div class="vn-field">
      <label for="bk-restore">{t('Password of the backup')}</label>
      <PasswordInput id="bk-restore" autocomplete="off" bind:value={restorePassword} oninput={() => (info = null)} />
    </div>
    {#if info}
      <ul class="app-confirm-list">
        <li>{t('Made on {time}', { time: when(info.at) })}</li>
        <li>{t('Customers: {count}', { count: info.customers })}</li>
        <li>{t('Projects: {count}', { count: info.projects })}</li>
        <li>{t('Devices: {count}', { count: info.devices })}</li>
      </ul>
      <fieldset>
        <legend>{t('How to restore')}</legend>
        <label class="vn-check"><input type="radio" value="merge" bind:group={mode} />{t('Add to what is here')}</label>
        <label class="vn-check"><input type="radio" value="replace" bind:group={mode} />{t('Replace all')}</label>
      </fieldset>
      {#if twoKeys}
        <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{t('The backup has another handover code than this computer. Customers know you by it.')}</div></div>
        <fieldset>
          <legend>{t('Handover code to keep')}</legend>
          <label class="vn-check"><input type="radio" name="bk-key" checked={key === 'phone'} onchange={() => (keyPick = 'phone')} />{t("This computer's")} <span class="bk-code">{info.currentFingerprint}</span></label>
          <label class="vn-check"><input type="radio" name="bk-key" checked={key === 'backup'} onchange={() => (keyPick = 'backup')} />{t("The backup's")} <span class="bk-code">{info.fingerprint}</span></label>
        </fieldset>
      {/if}
      <div class="app-actions"><button class="vn-btn vn-btn--primary" disabled={!!busy} onclick={() => ((sure = false), (asking = true))}>{t('Restore')}</button></div>
    {:else}
      <div class="app-actions">
        <button class="vn-btn vn-btn--primary" disabled={!!busy || !restorePassword} onclick={look}>
          {#if busy === 'restore'}<LoaderCircle class="app-spin" />{/if}{t('Continue')}
        </button>
      </div>
    {/if}
  {/if}
  {#if restored}<p role="status">{t('Restored.')}</p>{/if}
  {#if restoreError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{restoreError}</div></div>{/if}
</section>

<Dialog open={asking} size="sm" title={mode === 'replace' ? t('Replace the records with this backup?') : t('Add this backup to the records?')} onclose={() => (asking = false)}>
  <p>{mode === 'replace' ? t('Customers, projects and history that are only on this computer are deleted.') : t('What this computer already has is kept as it is. What only the backup has is added.')}</p>
  {#if twoKeys}<p>{t('Customers who received from the other code see you as a new installer.')}</p>{/if}
  {#if mode === 'replace'}<label class="vn-check"><input type="checkbox" bind:checked={sure} />{t('I understand what is deleted')}</label>{/if}

  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (asking = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={!!busy || (mode === 'replace' && !sure)} onclick={restore}>{t('Restore')}</button>
  {/snippet}
</Dialog>

<style>
  .bk { gap: var(--space-3); }
  .bk p, .bk h2 { margin: 0; }
  .bk fieldset { display: flex; flex-direction: column; gap: var(--space-2); margin: 0; padding: 0; border: 0; }
  .bk legend { padding: 0; margin-bottom: var(--space-2); font-weight: 600; }
  .bk-muted { color: var(--ink-muted); font-size: 13px; }
  .bk-code { font-family: var(--font-mono); font-variant-numeric: tabular-nums; }
</style>
