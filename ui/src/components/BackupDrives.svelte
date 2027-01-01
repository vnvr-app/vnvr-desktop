<script lang="ts">
  // Settings > Backup: the storages VNVR uploads to itself (the core's
  // internal/backup/remote). Nothing goes through a VNVR server. Backups go to
  // every connected one; for recordings (pick) one of them is chosen.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { RpcError } from '../core/client.ts';
  import { ErrorCode } from '../core/types.ts';
  import { formatBytes } from '../lib/ai.ts';
  import { openExternal } from '../core/index.ts';
  import type { BackupDrive, BackupDriveKind, BackupInfo, BackupRemoteFile } from '../core/index.ts';
  import { isWeb } from '../core/platform.ts';
  import { DRIVE_NAMES, signsIn } from '../lib/offsite.ts';
  import Dialog from './Dialog.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    info: BackupInfo;
    onchange: (i: BackupInfo) => void;
    onrestore?: (path: string) => void;
    /** Only to restore from: nothing is turned on. */
    restoring?: boolean;
    /** Recordings: the storage they go to, chosen in the list. */
    pick?: { value: BackupDriveKind | ''; onpick: (k: BackupDriveKind) => void };
    /** The storage recordings are being sent to now. */
    videoDrive?: BackupDriveKind | '';
  }
  let { info, onchange, onrestore, restoring = false, pick, videoDrive = '' }: Props = $props();

  const NAMES = DRIVE_NAMES;
  // The accounts are signed in to with a browser on the computer VNVR runs on,
  // so the web interface of a server offers only the storages with a key.
  const drives = $derived((info.clouds ?? []).filter((c) => (c.available && !(isWeb && signsIn(c.kind))) || c.connected));

  function errText(e: unknown): string {
    const err = RpcError.from(e);
    return err.code === ErrorCode.Invalid && !/^Invalid parameters/.test(err.message) ? t(err.message) : errorText(e);
  }
  const whenFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' }));
  const when = (iso: string) => whenFmt.format(new Date(iso));

  function hint(k: BackupDriveKind): string {
    switch (k) {
      case 'webdav': return t('A NAS, Nextcloud or a hosting account with WebDAV.');
      case 's3': return t('Amazon S3, Cloudflare R2, Backblaze B2, MinIO and others.');
      default: return t('Sign in with your own account. VNVR can only use its own folder there.');
    }
  }

  let connecting = $state<BackupDriveKind | null>(null);
  let waiting = $state<{ kind: BackupDriveKind; url: string } | null>(null);
  let form = $state({ url: '', user: '', password: '', region: '', bucket: '' });
  let error = $state('');
  let failed = $state('');
  let busy = $state(false);
  const complete = $derived(connecting === 'webdav' ? !!form.url.trim() : connecting === 's3' ? !!(form.url.trim() && form.bucket.trim() && form.user.trim() && form.password) : true);

  function open(k: BackupDriveKind) {
    connecting = k;
    form = { url: '', user: '', password: '', region: '', bucket: '' };
    error = '';
    failed = '';
  }

  $effect(() => {
    if (!app.core) return;
    return app.core.onBackupSignInFail((p) => {
      if (waiting?.kind === p.kind) waiting = null;
      failed = t('{name} was not connected. Try again.', { name: NAMES[p.kind] });
    });
  });
  // The connection shows up in a status notification once the person has
  // finished in the browser.
  $effect(() => {
    if (!waiting) return;
    const d = info.clouds?.find((c) => c.kind === waiting!.kind);
    if (d?.connected && !d.reconnect) {
      waiting = null;
      pick?.onpick(d.kind);
    }
  });

  async function connect() {
    const kind = connecting;
    if (!kind) return;
    busy = true;
    error = '';
    try {
      const r = await app.core!.connectBackupDrive(kind, signsIn(kind) ? { vietnamese: currentLanguage().startsWith('vi') } : $state.snapshot(form));
      onchange(r.info);
      connecting = null;
      if (!r.url) pick?.onpick(kind);
      if (r.url) {
        waiting = { kind, url: r.url };
        await openExternal(r.url).catch(() => undefined);
      }
    } catch (e) {
      error = errText(e);
    } finally {
      busy = false;
    }
  }

  let removing = $state<BackupDrive | null>(null);
  async function disconnect() {
    if (!removing) return;
    busy = true;
    failed = '';
    try {
      onchange(await app.core!.disconnectBackupDrive(removing.kind));
    } catch (e) {
      failed = errText(e);
    } finally {
      busy = false;
      removing = null;
    }
  }

  let browsing = $state<BackupDriveKind | null>(null);
  let files = $state<BackupRemoteFile[] | null>(null);
  let browseError = $state('');
  let downloading = $state(false);
  // Each opening of the list is its own: a slow answer for an earlier one
  // is dropped.
  let session = 0;
  async function browse(k: BackupDriveKind) {
    const mine = ++session;
    browsing = k;
    files = null;
    browseError = '';
    downloading = false;
    try {
      const r = await app.core!.backupDriveFiles(k);
      if (mine === session) files = r.files;
    } catch (e) {
      if (mine === session) browseError = errText(e);
    }
  }
  function closeList() {
    session++;
    browsing = null;
    downloading = false;
  }
  async function download(f: BackupRemoteFile) {
    if (!browsing) return;
    const mine = session;
    downloading = true;
    browseError = '';
    try {
      const { path } = await app.core!.fetchBackup(browsing, f.id);
      if (mine !== session) return; // closed while downloading
      closeList();
      onrestore?.(path);
    } catch (e) {
      if (mine === session) browseError = errText(e);
    } finally {
      if (mine === session) downloading = false;
    }
  }
</script>

{#if drives.length}
  <div class="vn-col bd-block">
    {#if !pick && !restoring}
      <h3 class="bd-title">{t('Upload to your account')}</h3>
      <p class="app-settings__note">{t('VNVR uploads each encrypted backup itself: no drive app is needed, and nothing goes through VNVR servers.')}</p>
    {/if}
      {#if failed}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{failed}</div></div>{/if}
      <ul class="bd-list">
        {#each drives as d (d.kind)}
          <li>
            {#if pick}
              <input type="radio" name="bd-pick" aria-label={NAMES[d.kind]} disabled={!d.connected} checked={d.connected && pick.value === d.kind} onchange={() => pick.onpick(d.kind)} />
            {/if}
            <span class="vn-col bd-text">
              <b>{NAMES[d.kind]}{#if d.connected && d.account}<small class="bd-account">{d.account}</small>{/if}</b>
              {#if !d.connected}
                <small>{waiting?.kind === d.kind ? t('Finish signing in in your browser.') : hint(d.kind)}</small>
              {:else if d.reconnect}
                <small class="bd-bad">{t('Sign in to the drive again')}</small>
              {:else if pick}
                <small class:bd-ok={pick.value === d.kind}>{pick.value === d.kind ? t('Recordings go here') : t('Connected')}</small>
              {:else if d.uploading}
                <small>{t('Uploading…')}</small>
              {:else if d.error}
                <small class="bd-bad">{t('The last upload failed: {error}', { error: d.error })}</small>
              {:else if d.lastSuccessAt}
                <small class="bd-ok">{t('Last upload {when}', { when: when(d.lastSuccessAt) })}</small>
              {:else}
                <small>{restoring || !info.config.enabled ? t('Connected') : t('Connected. The next backup is uploaded.')}</small>
              {/if}
            </span>
            <span class="bd-actions">
              {#if d.connected}
                {#if d.reconnect && d.available}<button class="vn-btn vn-btn--primary" onclick={() => open(d.kind)}>{t('Sign in again')}</button>{/if}
                {#if onrestore && !isWeb}<button class="vn-btn vn-btn--ghost" onclick={() => browse(d.kind)}>{t('Restore')}</button>{/if}
                <button class="vn-btn vn-btn--ghost" onclick={() => (removing = d)}>{t('Disconnect')}</button>
              {:else if waiting?.kind === d.kind}
                <button class="vn-btn vn-btn--ghost" onclick={() => void openExternal(waiting!.url).catch(() => undefined)}>{t('Open the page again')}</button>
              {:else}
                <button class="vn-btn vn-btn--secondary" onclick={() => open(d.kind)}>{t('Connect')}</button>
              {/if}
            </span>
          </li>
        {/each}
      </ul>
  </div>
{/if}

<Dialog open={!!connecting} size="md" title={connecting ? t('Connect {name}', { name: NAMES[connecting] }) : ''} onclose={() => { if (!busy) connecting = null; }}>
  {#if connecting}
    <div class="vn-col" style:gap="var(--space-3)">
      {#if !signsIn(connecting)}
        <input class="vn-input" aria-label={connecting === 's3' ? t('Endpoint address') : t('Folder address')}
          placeholder={connecting === 's3' ? t('Endpoint address, e.g. https://s3.eu-central-1.amazonaws.com') : t('Folder address, e.g. https://nas.example.com/dav/VNVR')} bind:value={form.url} />
        {#if connecting === 's3'}
          <input class="vn-input" aria-label={t('Bucket')} placeholder={t('Bucket')} bind:value={form.bucket} />
          <input class="vn-input" aria-label={t('Region')} placeholder={t('Region (optional)')} bind:value={form.region} />
        {/if}
        <input class="vn-input" autocomplete="off" aria-label={connecting === 's3' ? t('Access key') : t('User name')} placeholder={connecting === 's3' ? t('Access key') : t('User name')} bind:value={form.user} />
        <input class="vn-input" type="password" autocomplete="new-password" aria-label={connecting === 's3' ? t('Secret key') : t('Password')} placeholder={connecting === 's3' ? t('Secret key') : t('Password')} bind:value={form.password} />
      {/if}
      <ul class="app-confirm-list">
        {#if signsIn(connecting)}<li>{t('Your browser opens the sign-in page of {name}. VNVR never sees your password.', { name: NAMES[connecting] })}</li>{/if}
        {#if restoring}
          <li>{t('Connecting only reads the backups there. Nothing is sent.')}</li>
        {:else if pick}
          <li>{t('Nothing is sent yet: you choose what to send next, then turn it on.')}</li>
          <li>{t('VNVR only uses a folder of its own there, “VNVR Recordings”.')}</li>
          {#if info.config.enabled}<li>{t('Configuration backup is on, so its encrypted backups are uploaded there too.')}</li>{/if}
        {:else}
          <li>{t('Backups leave this computer. They hold camera logins and notification tokens, encrypted with your passphrase.')}</li>
          <li>{t('Older backups of this computer beyond the number to keep are removed there too.')}</li>
        {/if}
        <li>{t('The sign-in is kept on this computer and is not part of a backup.')}</li>
      </ul>
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
    </div>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={() => (connecting = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy || !complete} onclick={connect}>{connecting && signsIn(connecting) ? t('Open sign-in page') : t('Connect')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!removing} size="sm" title={removing ? t('Disconnect {name}?', { name: NAMES[removing.kind] }) : ''} onclose={() => (removing = null)}>
  <ul class="app-confirm-list">
    <li>{t('Backups are no longer uploaded there.')}</li>
    {#if removing && videoDrive === removing.kind}<li><b>{t('Recordings are sent there now: sending stops until you connect it again or choose another storage.')}</b></li>{/if}
    <li>{t('Files already there stay. Delete them in the storage itself if you no longer want them.')}</li>
    {#if removing && signsIn(removing.kind)}<li>{t('To withdraw the access completely, remove VNVR in the security settings of your account.')}</li>{/if}
    {#if info.config.enabled && !info.config.folder && drives.filter((d) => d.connected).length === 1}<li><b>{t('This is the only destination: scheduled backups are turned off.')}</b></li>{/if}
  </ul>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (removing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={disconnect}>{t('Disconnect')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!browsing} size="md" title={browsing ? t('Backups on {name}', { name: NAMES[browsing] }) : ''} onclose={closeList}>
  <div class="vn-col" style:gap="var(--space-3)">
    {#if browseError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{browseError}</div></div>{/if}
    {#if !files}
      {#if !browseError}<p class="app-settings__note">{t('Loading…')}</p>{/if}
    {:else if !files.length}
      <p class="app-settings__note">{t('No backups there yet.')}</p>
    {:else}
      <ul class="bd-list">
        {#each files as f (f.id)}
          <li>
            <span class="vn-col bd-text"><b>{when(f.modified)}</b><small>{f.name} · {formatBytes(f.size)}</small></span>
            <button class="vn-btn vn-btn--ghost" disabled={downloading} onclick={() => download(f)}>{t('Restore')}</button>
          </li>
        {/each}
      </ul>
    {/if}
    {#if downloading}<p class="app-settings__note" role="status">{t('Downloading…')}</p>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={closeList}>{t('Close')}</button>
  {/snippet}
</Dialog>

<style>
  .bd-block { gap: var(--space-2); }
  .bd-title { margin: 0; font-size: 13px; font-weight: 600; }
  .bd-list { list-style: none; margin: 0; padding: 0; }
  .bd-list li { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3) 0; border-top: 1px solid var(--line-100); flex-wrap: wrap; }
  .bd-text { flex: 1; min-width: 220px; gap: 2px; overflow-wrap: anywhere; }
  .bd-text small { color: var(--text-200); font-size: 12px; font-weight: 400; }
  .bd-text small.bd-account { margin-left: var(--space-2); }
  .bd-text small.bd-bad { color: var(--danger); }
  .bd-text small.bd-ok { color: var(--ok); }
  .bd-actions { display: flex; gap: var(--space-2); align-items: center; }
</style>
