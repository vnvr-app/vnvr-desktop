<script lang="ts">
  // Settings > Backup, in three parts: the configuration (this file), the
  // recordings (RecordingBackup.svelte) and getting either back. The
  // configuration goes as scheduled, encrypted backups to a folder the user picks, usually the folder of a drive app (Google Drive,
  // OneDrive, Dropbox, iCloud). VNVR keeps nothing in a cloud of its own: the
  // drive app uploads the file. Restore replaces this computer's data after a
  // restart, with a safety backup of the current data first.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { RpcError } from '../core/client.ts';
  import { ErrorCode } from '../core/types.ts';
  import { formatBytes } from '../lib/ai.ts';
  import { isTauri } from '../core/tauri.ts';
  import { isWeb } from '../core/platform.ts';
  import { webDownload, webStatus, webUpload } from '../core/web.ts';
  import { webError } from '../lib/web-error.ts';
  import type { BackupConfig, BackupInfo, BackupManifest, OffsiteInfo } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import BackupDrives from './BackupDrives.svelte';
  import BackupSwitch from './BackupSwitch.svelte';
  import RecordingBackup from './RecordingBackup.svelte';
  import StoredRecordings from './StoredRecordings.svelte';
  import DatabaseBackup from '@lucide/svelte/icons/database-backup';
  import FolderOpen from '@lucide/svelte/icons/folder-open';
  import History from '@lucide/svelte/icons/history';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import KeyRound from '@lucide/svelte/icons/key-round';

  const desktop = isTauri();
  // The core says exactly what is wrong (wrong passphrase, not a backup,
  // folder not writable): show that, not the generic "not valid".
  function errText(e: unknown): string {
    const err = RpcError.from(e);
    return err.code === ErrorCode.Invalid && !/^Invalid parameters/.test(err.message) ? t(err.message) : errorText(e);
  }
  const KEEP = [3, 7, 14, 30, 60, 90];

  // A server has no drive apps: it offers its own folders instead. The cloud
  // accounts below are signed in to on the computer VNVR runs on, so the web
  // interface does not offer them.
  let roots = $state<string[]>([]);
  let info = $state<BackupInfo | null>(null);
  let unavailable = $state(false);
  let draft = $state<BackupConfig | null>(null);
  let other = $state(false); // "Another folder" chosen
  let pass1 = $state('');
  let pass2 = $state('');
  let changingPass = $state(false);
  let error = $state('');
  let saved = $state('');
  let busy = $state(false);
  let confirmSave = $state(false);

  const places = $derived(
    isWeb ? roots.map((path) => ({ path, name: t('Folder of this server'), kind: '' })) : (info?.locations ?? []),
  );
  function take(i: BackupInfo, keepDraft = false) {
    // An untouched form follows what the service changed on its own.
    if (keepDraft && draft && info) {
      if (JSON.stringify(draft) === JSON.stringify(info.config)) keepDraft = false;
    }
    info = i;
    if (!keepDraft || !draft) {
      draft = { ...$state.snapshot(i.config) };
      const known = isWeb ? roots : i.locations.map((l) => l.path);
      other = !!i.config.folder && !known.includes(i.config.folder);
    }
    draft.enabled = i.config.enabled;
  }

  $effect(() => {
    if (!app.core) return;
    let gone = false;
    const ready = isWeb ? webStatus().then((s) => { roots = s.roots ?? []; }, () => undefined) : Promise.resolve();
    ready.then(() => app.core!.backup()).then(
      (i) => { if (!gone) take(i); },
      () => { if (!gone) unavailable = true; },
    );
    const off = app.core.onBackup((i) => { if (!gone) take(i, true); });
    return () => { gone = true; off(); };
  });

  // Recordings on a storage: not every service has it.
  let offsite = $state<OffsiteInfo | null>(null);
  let viewing = $state(false);
  let fromDrive = $state(false);
  function loadOffsite() {
    app.core?.offsite().then((i) => (offsite = i), () => undefined);
  }
  $effect(() => {
    if (!app.core) return;
    loadOffsite();
    return app.core.onOffsite((st) => { if (offsite) offsite.status = st; });
  });

  // Configuration backup: the steps show once its switch is on.
  let setup = $state(false);
  function switched(want: boolean) {
    saved = error = '';
    if (want) setup = true;
    else if (enabled) confirmOff = true;
    else { setup = false; discard(); }
  }
  function discard() {
    if (info) take(info);
    pass1 = pass2 = '';
    changingPass = false;
  }

  const weekdays = $derived([t('Sunday'), t('Monday'), t('Tuesday'), t('Wednesday'), t('Thursday'), t('Friday'), t('Saturday')]);
  const needPass = $derived(!info?.hasPassphrase || changingPass);
  const passProblem = $derived.by(() => {
    if (!needPass) return '';
    if ([...pass1].length < 8) return t('At least 8 characters.');
    if (pass1 !== pass2) return t('The two passphrases do not match.');
    return '';
  });
  const dirty = $derived(!!info && !!draft && (JSON.stringify(draft) !== JSON.stringify(info.config) || (changingPass && !!pass1)));
  // A connected storage is a destination too; the folder is then optional.
  const connected = $derived((info?.clouds ?? []).filter((c) => c.connected));
  const connectedNames = $derived(connected.map((c) => ({ 'google-drive': 'Google Drive', onedrive: 'OneDrive', dropbox: 'Dropbox', webdav: 'WebDAV', s3: 'S3' })[c.kind]).join(', '));
  const hasTarget = $derived(!!draft?.folder || connected.length > 0);
  const enabled = $derived(!!info?.config.enabled);
  const passTyped = $derived(!!pass1 || changingPass);
  const passReady = $derived(needPass ? !!pass1 && !passProblem : true);
  // Saving while off asks for nothing; being on needs a place and a passphrase.
  const canSave = $derived(!!draft && !busy && (enabled ? hasTarget && passReady : !passTyped || passReady));
  const missing = $derived([!hasTarget && t('a place for the backups'), !passReady && t('a passphrase')].filter(Boolean).join(t(' and ')));
  const locationName = $derived.by(() => {
    const l = places.find((x) => x.path === draft?.folder);
    return l ? l.name : t('Another folder');
  });

  const whenFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' }));
  function when(iso?: string): string {
    return iso ? whenFmt.format(new Date(iso)) : '—';
  }

  async function pickFolder() {
    if (!desktop || !draft) return;
    const { invoke } = await import('@tauri-apps/api/core');
    const p = await invoke<string | null>('pick_folder', { title: t('Choose where backups go') }).catch(() => null);
    if (p) draft.folder = p;
  }

  // What the confirmation is about: turning backups on, or saving changes.
  let turningOn = $state(false);
  function ask(on: boolean) {
    turningOn = on;
    confirmSave = true;
  }

  let confirmOff = $state(false);
  // Turning off changes only that: edits not yet saved stay in the form.
  async function turnOff() {
    if (!info) return;
    busy = true;
    error = '';
    saved = '';
    try {
      take(await app.core!.setBackup({ ...$state.snapshot(info.config), enabled: false }), true);
      setup = false;
    } catch (e) {
      error = errText(e);
    } finally {
      busy = false;
      confirmOff = false;
    }
  }

  async function save() {
    if (!draft) return;
    busy = true;
    error = '';
    saved = '';
    try {
      const pass = needPass && pass1 ? pass1 : undefined;
      take(await app.core!.setBackup({ ...$state.snapshot(draft), enabled: turningOn || enabled }, pass));
      pass1 = pass2 = '';
      changingPass = false;
      confirmSave = false;
      setup = false;
      saved = t('Saved. The next backup runs {when}.', { when: when(info?.status.nextAt) });
    } catch (e) {
      error = errText(e);
      confirmSave = false;
    } finally {
      busy = false;
    }
  }

  async function runNow() {
    busy = true;
    error = '';
    saved = '';
    try {
      take(await app.core!.runBackup(), true);
    } catch (e) {
      error = errText(e);
    } finally {
      busy = false;
    }
  }

  // Restore: pick → passphrase → check → warning → restart.
  let restoring = $state(false);
  let rPath = $state('');
  let rPass = $state('');
  let rCheck = $state<{ manifest: BackupManifest; size: number; newer?: boolean } | null>(null);
  let rError = $state('');
  let rBusy = $state(false);
  let rDone = $state(false);
  let rFromList = $state(false);

  function startRestore(path = '') {
    restoring = true;
    rPath = path;
    rFromList = !!path;
    rPass = '';
    rCheck = null;
    rError = '';
    rDone = false;
  }
  async function pickBackup() {
    const { invoke } = await import('@tauri-apps/api/core');
    const p = await invoke<string | null>('pick_backup', { title: t('Choose a VNVR backup') }).catch(() => null);
    if (p) { rPath = p; rCheck = null; rError = ''; }
  }
  let uploading = $state(false);
  let uploadInput = $state<HTMLInputElement>();
  async function uploaded() {
    const file = uploadInput?.files?.[0];
    if (!file) return;
    uploading = true;
    rError = '';
    try {
      rPath = await webUpload(file);
      rFromList = true;
      rCheck = null;
    } catch (e) {
      rError = webError(e);
    } finally {
      uploading = false;
      if (uploadInput) uploadInput.value = '';
    }
  }
  async function check() {
    rBusy = true;
    rError = '';
    try {
      rCheck = await app.core!.inspectBackup(rPath.trim(), rPass);
    } catch (e) {
      rError = errText(e);
    } finally {
      rBusy = false;
    }
  }
  async function restore() {
    rBusy = true;
    rError = '';
    try {
      await app.core!.restoreBackup(rPath.trim(), rPass);
      rDone = true;
    } catch (e) {
      rError = errText(e);
    } finally {
      rBusy = false;
    }
  }
</script>

{#if unavailable}
  <section class="vn-section">
    <div class="vn-section__head"><DatabaseBackup class="vn-ico--lg" /><h2>{t('Backup')}</h2></div>
    <div class="vn-card"><p class="app-settings__note">{t('Backups are not available with this VNVR service.')}</p></div>
  </section>
{:else if !info || !draft}
  <p class="app-settings__note">{t('Loading…')}</p>
{:else}
  {#if info.restored}
    {#if info.restored.error}
      <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div><b>{t('The restore failed. Your data is unchanged.')}</b><br />{info.restored.error}</div></div>
    {:else}
      <div class="vn-banner bk-good" role="status"><CircleCheck /><div><b>{t('Restored the backup from {machine}, made {when}.', { machine: info.restored.manifest.machine, when: when(info.restored.manifest.created) })}</b><br />{t('The data from before the restore is kept in {path}.', { path: info.restored.previous ?? '' })}</div></div>
    {/if}
  {/if}
  {#if info.pending}
    <div class="vn-banner vn-banner--warn" role="status"><History /><div>{t('A restore waits for VNVR to restart. It replaces this computer’s data with the backup from {machine}.', { machine: info.pending.manifest.machine })}</div></div>
  {/if}

  {#if viewing && offsite}
    <StoredRecordings backup={info} onbackup={(i) => take(i, true)} info={offsite} onchange={(i) => (offsite = i)} onback={() => (viewing = false)} />
  {:else}
  <BackupSwitch id="bk" icon={DatabaseBackup} title={t('Configuration backup')}
    what={t('Cameras, logins, alerts, settings, vehicle log and audit log. No video.')}
    note={isWeb ? t('A small encrypted file made on a schedule. With it you set VNVR up again on another server in minutes. Use a folder on another disk, or a storage of yours.') : t('A small encrypted file made on a schedule, also with the app closed. With it you set VNVR up again on another computer in minutes.')}
    on={enabled} {setup} disabled={busy} onswitch={switched}>
    {#if enabled}
      <div class="vn-card vn-col" style:gap="var(--space-3)">
      <div class="bk-status">
        <div class="vn-col" style:gap="2px">
          {#if info.status.running}
            <b><span class="bk-dot bk-dot--run"></span>{t('Backing up…')}</b>
          {:else if info.status.lastAt && !info.status.lastOk}
            <b><span class="bk-dot bk-dot--bad"></span>{t('The last backup failed {when}', { when: when(info.status.lastAt) })}</b>
            <span class="bk-err">{info.status.lastError}</span>
          {:else if info.status.lastSuccessAt}
            <b><span class="bk-dot bk-dot--ok"></span>{t('Last backup {when}', { when: when(info.status.lastSuccessAt) })}</b>
          {:else}
            <b><span class="bk-dot"></span>{t('No backup yet')}</b>
          {/if}
          <span class="app-settings__note">
            {info.config.enabled && info.status.nextAt ? t('Next backup {when}', { when: when(info.status.nextAt) }) : t('Scheduled backups are off.')}
          </span>
        </div>
        <button class="vn-btn vn-btn--secondary" disabled={busy || info.status.running || (!info.config.folder && !connected.length) || !info.hasPassphrase || dirty}
          title={dirty ? t('Save your changes first') : ''} onclick={runNow}><DatabaseBackup />{t('Back up now')}</button>
      </div>

      {#if info.files.length}
        <ul class="bk-files">
          {#each info.files as f (f.path)}
            <li>
              <span class="vn-col" style:gap="2px"><b>{when(f.modified)}</b><small>{f.name}</small></span>
              <span class="bk-size">{formatBytes(f.size)}</span>
              {#if isWeb}<button class="vn-btn vn-btn--ghost" onclick={() => void webDownload(f.path)}>{t('Download')}</button>{/if}
              <button class="vn-btn vn-btn--ghost" onclick={() => startRestore(f.path)}>{t('Restore')}</button>
            </li>
          {/each}
        </ul>
      {:else if info.config.folder}
        <p class="app-settings__note">{t('No backups in this folder yet.')}</p>
      {/if}
      </div>
    {/if}

    <div class="vn-card vn-col" style:gap="var(--space-3)">
      <h3 class="bk-head"><span class="bk-step" aria-hidden="true">1</span>{t('Where backups go')}</h3>
      <p class="app-settings__note">{t('A folder, an account of your own, or both.')}</p>
      <h4 class="bk-sub">{isWeb ? t('A folder of this server') : t('A folder on this computer')}</h4>
      <p class="app-settings__note">{isWeb ? t('Folders outside these are added with --web-root when the server starts.') : t('The folder of a drive app is uploaded by that app. VNVR makes a “VNVR Backups” folder inside it.')}</p>
        <div class="bk-places" role="radiogroup" aria-label={t('Where backups go')}>
          {#each places as l (l.path)}
            <label class="bk-place" class:bk-place--on={!other && draft.folder === l.path}>
              <input type="radio" name="bk-place" checked={!other && draft.folder === l.path} onchange={() => { other = false; draft!.folder = l.path; }} />
              <span><b>{l.name}</b><small>{l.path}</small></span>
            </label>
          {/each}
          {#if connected.length}
            <label class="bk-place" class:bk-place--on={!other && !draft.folder}>
              <input type="radio" name="bk-place" checked={!other && !draft.folder} onchange={() => { other = false; draft!.folder = ''; }} />
              <span><b>{t('No folder')}</b><small>{t('Only the connected storage: {names}', { names: connectedNames })}</small></span>
            </label>
          {/if}
          <label class="bk-place" class:bk-place--on={other}>
            <input type="radio" name="bk-place" checked={other} onchange={() => { other = true; if (places.some((l) => l.path === draft!.folder)) draft!.folder = ''; }} />
            <span><b>{t('Another folder')}</b><small>{isWeb ? t('A folder inside one of the folders of this server.') : t('A NAS share, a USB drive, or the folder of another drive app.')}</small></span>
          </label>
        </div>
        {#if !isWeb && info.locations.length === 0}
          <p class="app-settings__note">{t('No drive app was found on this computer. Install Google Drive, OneDrive, Dropbox or iCloud Drive, or choose another folder.')}</p>
        {/if}
        {#if other}
          <div class="bk-folder">
            <input class="vn-input" aria-label={t('Backup folder')} placeholder={t('Full path of the folder')} bind:value={draft.folder} readonly={desktop} />
            {#if desktop}<button class="vn-btn vn-btn--secondary" onclick={pickFolder}><FolderOpen />{t('Choose folder')}</button>{/if}
          </div>
        {/if}
      <BackupDrives {info} videoDrive={offsite?.config.enabled ? offsite.config.drive : ''} onchange={(i) => take(i, true)} onrestore={(p) => startRestore(p)} />
    </div>

    <div class="vn-card vn-col" style:gap="var(--space-3)">
      <h3 class="bk-head"><span class="bk-step" aria-hidden="true">2</span>{t('Backup passphrase')}</h3>
      <p class="app-settings__note">{t('Backups are encrypted on this computer with this passphrase. The drive only sees encrypted files.')}</p>
        {#if info.hasPassphrase && !changingPass}
          <div class="bk-passline"><KeyRound /><span>{t('A passphrase is set.')}</span><button class="vn-btn vn-btn--ghost" onclick={() => (changingPass = true)}>{t('Change passphrase')}</button></div>
        {:else}
          <div class="bk-pass">
            <input class="vn-input" type="password" autocomplete="new-password" aria-label={t('Passphrase')} placeholder={t('Passphrase')} bind:value={pass1} />
            <input class="vn-input" type="password" autocomplete="new-password" aria-label={t('Passphrase again')} placeholder={t('Passphrase again')} bind:value={pass2} />
          </div>
          {#if pass1 && passProblem}<p class="bk-problem">{passProblem}</p>{/if}
          <div class="vn-banner vn-banner--warn"><TriangleAlert /><div>{t('Write the passphrase down and keep it safe. Without it no one, VNVR included, can open the backups.')}</div></div>
          {#if changingPass}<button class="vn-btn vn-btn--ghost bk-cancel" onclick={() => { changingPass = false; pass1 = pass2 = ''; }}>{t('Keep the current passphrase')}</button>{/if}
        {/if}
    </div>

    <div class="vn-card">
      <h3 class="bk-head bk-head--row"><span class="bk-step" aria-hidden="true">3</span>{t('Backup schedule')}</h3>
      <div class="app-setting app-setting--first">
        <label class="app-setting__label" for="bk-sched"><b>{t('How often')}</b><span>{t('If the computer is off then, the backup runs when it is on again.')}</span></label>
        <div class="bk-when">
          <select id="bk-sched" class="vn-input" bind:value={draft.schedule}>
            <option value="daily">{t('Every day')}</option>
            <option value="weekly">{t('Every week')}</option>
          </select>
          {#if draft.schedule === 'weekly'}
            <select class="vn-input" aria-label={t('Day')} bind:value={draft.weekday}>
              {#each weekdays as w, i (i)}<option value={i}>{w}</option>{/each}
            </select>
          {/if}
          <input class="vn-input bk-time" type="time" aria-label={t('Time')} bind:value={draft.time} />
        </div>
      </div>

      <div class="app-setting">
        <label class="app-setting__label" for="bk-keep"><b>{t('Backups to keep')}</b><span>{t('Older backups in the folder are deleted.')}</span></label>
        <select id="bk-keep" class="vn-input" bind:value={draft.keep}>
          {#each KEEP as k (k)}<option value={k}>{t('{count, plural, one {# backup} other {# backups}}', { count: k })}</option>{/each}
        </select>
      </div>

      <div class="app-setting">
        <label class="app-setting__label" for="bk-pics"><b>{t('Include event pictures')}</b><span>{t('Pictures of alerts and AI events. Backups get much larger.')}</span></label>
        <input id="bk-pics" type="checkbox" bind:checked={draft.pictures} />
      </div>

    </div>

    <div class="vn-col bk-footer">
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
      {#if saved}<p class="app-settings__note" role="status">{saved}</p>{/if}
      {#if !enabled && missing}<p class="app-settings__note">{t('To turn it on, set {missing}.', { missing })}</p>{/if}
      {#if !enabled || dirty}
        <div class="bk-actions">
          {#if enabled}
            <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={!canSave} onclick={() => ask(false)}>{t('Save changes')}</button>
            <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={discard}>{t('Discard changes')}</button>
          {:else}
            <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy || !hasTarget || !passReady} onclick={() => ask(true)}>{t('Turn on configuration backup')}</button>
          {/if}
        </div>
      {/if}
    </div>
  </BackupSwitch>

  {#if offsite}
    <RecordingBackup backup={info} onbackup={(i) => { take(i, true); loadOffsite(); }} info={offsite} onchange={(i) => (offsite = i)} onview={() => (viewing = true)} />
  {/if}

  <section class="vn-section">
    <div class="vn-section__head"><History class="vn-ico--lg" /><h2>{t('Get your data back')}</h2></div>
    <div class="vn-card">
      <div class="app-setting app-setting--first bk-wrap">
        <div class="app-setting__label"><b>{t('Restore the configuration')}</b><span>{t('On a new computer, or when something went wrong. Needs the backup file and its passphrase.')}</span></div>
        <div class="bk-actions">
          <button class="vn-btn vn-btn--secondary" onclick={() => startRestore()}>{t('Restore from a file…')}</button>
          {#if !isWeb && !enabled && !setup}<button class="vn-btn vn-btn--secondary" aria-expanded={fromDrive} onclick={() => (fromDrive = !fromDrive)}>{t('Restore from a storage…')}</button>{/if}
        </div>
      </div>
      {#if fromDrive && !isWeb && !enabled && !setup}
        <div class="bk-from">
          <BackupDrives {info} restoring onchange={(i) => take(i, true)} onrestore={(p) => startRestore(p)} />
        </div>
      {/if}
      {#if offsite}
        <div class="app-setting bk-wrap">
          <div class="app-setting__label"><b>{t('View recordings on the storage')}</b><span>{t('Watch, download or delete the video sent there, also from a computer you no longer have.')}</span></div>
          <button class="vn-btn vn-btn--secondary" onclick={() => (viewing = true)}>{t('View recordings')}</button>
        </div>
      {/if}
    </div>
  </section>
  {/if}
{/if}

{#if info && draft}
  <Dialog open={confirmSave} size="sm" title={turningOn ? t('Turn on configuration backup?') : t('Save backup settings?')} onclose={() => (confirmSave = false)}>
    <ul class="app-confirm-list">
      {#if draft.folder}<li>{t('Backups go to {name}: {path}', { name: locationName, path: draft.folder })}</li>{/if}
      {#if connected.length}<li>{t('Each backup is also uploaded to {names}.', { names: connectedNames })}</li>{/if}
      <li>
        {draft.schedule === 'weekly'
          ? t('Every {day} at {time}', { day: weekdays[draft.weekday], time: draft.time })
          : t('Every day at {time}', { time: draft.time })}
        · {t('{count, plural, one {# backup} other {# backups}}', { count: draft.keep })} · {draft.pictures ? t('with event pictures') : t('without event pictures')}
      </li>
      <li>{t('Each backup holds camera logins and notification tokens, encrypted with your passphrase. Anyone with the file and the passphrase can read them.')}</li>
      {#if info.config.keep > draft.keep}<li>{t('Older backups beyond {count} are deleted at the next backup.', { count: draft.keep })}</li>{/if}
      {#if needPass && pass1}<li><b>{t('If the passphrase is lost, the backups cannot be opened.')}</b></li>{/if}
    </ul>
    {#snippet footer()}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (confirmSave = false)}>{t('Cancel')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy} onclick={save}>{turningOn ? t('Turn on') : t('Save')}</button>
    {/snippet}
  </Dialog>

  <Dialog open={confirmOff} size="sm" title={t('Turn off configuration backup?')} onclose={() => (confirmOff = false)}>
    <ul class="app-confirm-list">
      <li><b>{t('No more backups are made until you turn it on again.')}</b></li>
      <li>{info.status.lastSuccessAt ? t('Changes after the last backup ({when}) are not saved anywhere else.', { when: when(info.status.lastSuccessAt) }) : t('There is no backup yet: if this computer fails, the setup is lost.')}</li>
      <li>{t('Backups already made stay, and connected accounts stay connected.')}</li>
    </ul>
    {#snippet footer()}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (confirmOff = false)}>{t('Keep it on')}</button>
      <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={turnOff}>{t('Turn off')}</button>
    {/snippet}
  </Dialog>
{/if}

<Dialog open={restoring} size="md" title={rDone ? t('Restoring…') : t('Restore a backup')} onclose={() => { if (!rBusy) restoring = false; }}>
  {#if rDone}
    <div class="vn-banner bk-good" role="status"><CircleCheck /><div>{t('VNVR is restarting to restore the backup. This takes under a minute; the app reconnects on its own.')}</div></div>
  {:else}
    <div class="vn-col" style:gap="var(--space-3)">
      {#if rPath && (desktop || rFromList)}
        <div class="bk-picked">
          <span class="vn-col" style:gap="2px"><small>{t('Backup file')}</small><b>{rPath}</b></span>
          <button class="vn-btn vn-btn--ghost" disabled={rBusy} onclick={() => { if (desktop) void pickBackup(); else { rPath = ''; rFromList = false; rCheck = null; } }}>{t('Change file')}</button>
        </div>
      {:else}
        {#if isWeb}
          <input bind:this={uploadInput} type="file" accept=".vnvrbak" hidden onchange={() => void uploaded()} />
          <button class="vn-btn vn-btn--secondary" disabled={uploading} onclick={() => uploadInput?.click()}><FolderOpen />{uploading ? t('Sending the file…') : t('Choose a file on this computer')}</button>
          <span class="app-settings__note">{t('Or type where the file is on the server.')}</span>
        {/if}
        <div class="bk-folder">
          <input class="vn-input" aria-label={t('Backup file')} placeholder={t('Full path of the .vnvrbak file')} bind:value={rPath} readonly={desktop} oninput={() => (rCheck = null)} />
          {#if desktop}<button class="vn-btn vn-btn--secondary" onclick={pickBackup}><FolderOpen />{t('Choose file')}</button>{/if}
        </div>
      {/if}
      <input class="vn-input" type="password" autocomplete="off" aria-label={t('Backup passphrase')} placeholder={t('Backup passphrase')} bind:value={rPass}
        oninput={() => (rCheck = null)} onkeydown={(e) => { if (e.key === 'Enter' && rPath && rPass) void check(); }} />
      {#if rCheck}
        <dl class="bk-facts">
          <dt>{t('Made on')}</dt><dd>{rCheck.manifest.machine}</dd>
          <dt>{t('Made')}</dt><dd>{when(rCheck.manifest.created)}</dd>
          <dt>{t('VNVR version')}</dt><dd>{rCheck.manifest.version}</dd>
          <dt>{t('Devices')}</dt><dd>{rCheck.manifest.devices}</dd>
          <dt>{t('Event pictures')}</dt><dd>{rCheck.manifest.pictures ? t('{count, plural, one {# file} other {# files}}', { count: rCheck.manifest.files }) : t('Not included')}</dd>
          <dt>{t('Size')}</dt><dd>{formatBytes(rCheck.size)}</dd>
        </dl>
        {#if rCheck.newer}
          <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{t('This backup was made by a newer VNVR. Update VNVR, then restore it')}</div></div>
        {:else}
          <div class="vn-banner vn-banner--warn"><TriangleAlert /><div>
            <b>{t('Restoring replaces everything on this computer with the backup:')}</b>
            <ul class="app-confirm-list">
              <li>{t('Cameras, settings, alerts, vehicle log and audit log become as they were {when}. Changes since then are lost.', { when: when(rCheck.manifest.created) })}</li>
              <li>{t('VNVR first saves a backup of the current data in its data folder, so you can go back.')}</li>
              <li>{t('The VNVR service restarts; live view and recording stop for a moment.')}</li>
              <li>{t('Pairing with phones and the Hub stays with this computer and is not restored.')}</li>
              <li>{t('Programs that use VNVR with a key, and Python code in scenarios, have to be allowed again.')}</li>
            </ul>
          </div></div>
        {/if}
      {/if}
      {#if rError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{rError}</div></div>{/if}
    </div>
  {/if}
  {#snippet footer()}
    {#if rDone}
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={() => (restoring = false)}>{t('Close')}</button>
    {:else}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={rBusy} onclick={() => (restoring = false)}>{t('Cancel')}</button>
      {#if rCheck && !rCheck.newer}
        <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={rBusy} onclick={restore}>{t('Restore and restart')}</button>
      {:else}
        <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={rBusy || !rPath.trim() || !rPass} onclick={check}>{t('Check backup')}</button>
      {/if}
    {/if}
  {/snippet}
</Dialog>

<style>
  .bk-good { background: color-mix(in srgb, var(--ok) 14%, transparent); }
  .bk-good :global(svg) { stroke: var(--ok); }
  .bk-head { margin: 0; display: flex; align-items: center; gap: var(--space-3); font-size: 15px; font-weight: 600; }
  .bk-head--row { margin-bottom: var(--space-4); }
  .bk-from { padding-bottom: var(--space-3); }
  @media (max-width: 760px) { .bk-wrap { flex-wrap: wrap; } }
  .bk-sub { margin: 0; font-size: 13px; font-weight: 600; }
  .bk-footer { gap: var(--space-2); }
  .bk-step { display: inline-grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 50%; background: var(--brand); color: #fff; font-size: 13px; font-weight: 600; }
  .bk-places { display: grid; grid-template-columns: repeat(auto-fill, minmax(300px, 1fr)); gap: var(--space-2); }
  .bk-place { display: flex; gap: var(--space-3); align-items: flex-start; padding: var(--space-3); border: 1px solid var(--line-100); border-radius: var(--radius-md, 8px); cursor: pointer; background: var(--bg-100); }
  .bk-place:hover { border-color: var(--line-200); }
  .bk-place--on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand) inset; }
  .bk-place input { margin-top: 3px; accent-color: var(--brand); }
  .bk-place span { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .bk-place small, .bk-files small { color: var(--text-200); overflow-wrap: anywhere; font-size: 12px; }
  .bk-folder { display: flex; gap: var(--space-2); }
  .bk-folder .vn-input { flex: 1; min-width: 0; }
  .bk-when { display: flex; gap: var(--space-2); flex-wrap: wrap; justify-content: flex-end; }
  .bk-time { width: 120px; }
  .bk-pass { display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-2); }
  .bk-problem { color: var(--danger); font-size: 13px; margin: 0; }
  .bk-passline { display: flex; align-items: center; gap: var(--space-2); color: var(--text-200); }
  .bk-passline :global(svg) { width: 16px; height: 16px; color: var(--ok); }
  .bk-cancel { align-self: flex-start; }
  .bk-actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  .bk-status { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); flex-wrap: wrap; }
  .bk-err { color: var(--danger); font-size: 13px; overflow-wrap: anywhere; }
  .bk-dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--text-300, #888); margin-right: 8px; vertical-align: 1px; }
  .bk-dot--ok { background: var(--ok); }
  .bk-dot--bad { background: var(--danger); }
  .bk-dot--run { background: var(--brand); }
  .bk-files { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--line-100); }
  .bk-files li { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-2) 0; border-bottom: 1px solid var(--line-100); }
  .bk-files li > span:first-child { flex: 1; min-width: 0; }
  .bk-size { color: var(--text-200); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .bk-picked { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3); border: 1px solid var(--line-100); border-radius: var(--radius-md, 8px); background: var(--bg-100); }
  .bk-picked > span { flex: 1; min-width: 0; }
  .bk-picked small { color: var(--text-200); font-size: 12px; }
  .bk-picked b { font-weight: 500; overflow-wrap: anywhere; font-size: 13px; }
  .bk-facts { display: grid; grid-template-columns: max-content 1fr; gap: 4px var(--space-4); margin: 0; }
  .bk-facts dt { color: var(--text-200); }
  .bk-facts dd { margin: 0; overflow-wrap: anywhere; }
  @media (max-width: 720px) { .bk-pass { grid-template-columns: 1fr; } }
</style>
