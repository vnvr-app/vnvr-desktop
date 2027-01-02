<script lang="ts">
  import DebugSettings from './DebugSettings.svelte';
  import StatsSwitch from './StatsSwitch.svelte';
  import PackageOpen from '@lucide/svelte/icons/package-open';
  // Settings: General (appearance, language, live wall), Devices, Recording, Notifications, Backup, Customer setup, Audit log and About.
  import { native } from '../lib/video/native.svelte.ts';
  import { t, currentLanguage, LANGUAGES } from '../lib/i18n.svelte.ts';
  import { clockLabel } from '../lib/dates.ts';
  import { app, settingsTabLabel, type SettingsTab } from '../lib/app.svelte.ts';
  import { THEMES, type Theme } from '../lib/theme.ts';
  import { LAYOUTS, TOUR_CHOICES } from '../lib/wall.ts';
  import { hasEventSwitch } from '../lib/device-events.ts';
  import { VENDOR_LABELS, deviceAddress } from '../lib/device-form.ts';
  import { errorText } from '../lib/errors.ts';
  import Dialog from './Dialog.svelte';
  import NotificationSettings from './NotificationSettings.svelte';
  import InstallerSettings from './InstallerSettings.svelte';
  import McpSettings from './McpSettings.svelte';
  import AuditLog from './AuditLog.svelte';
  import RecordingFolder from './RecordingFolder.svelte';
  import UsageSetting from './UsageSetting.svelte';
  import { canMeasure } from '../lib/usage.ts';
  import StorageSettings from './StorageSettings.svelte';
  import BackupSettings from './BackupSettings.svelte';
  import { isWeb } from '../core/platform.ts';
  import WebAccess from './web/WebAccess.svelte';
  import { updates, plainNotes } from '../lib/updates.svelte.ts';
  import type { Device, RecordingConfig, SystemInfo } from '../core/index.ts';
  import HardDriveDownload from '@lucide/svelte/icons/hard-drive-download';
  import Palette from '@lucide/svelte/icons/palette';
  import LayoutGrid from '@lucide/svelte/icons/layout-grid';
  import Keyboard from '@lucide/svelte/icons/keyboard';
  import HardDrive from '@lucide/svelte/icons/hard-drive';
  import Bell from '@lucide/svelte/icons/bell';
  import BellOff from '@lucide/svelte/icons/bell-off';
  import Pencil from '@lucide/svelte/icons/pencil';
  import FolderPlus from '@lucide/svelte/icons/folder-plus';
  import Info from '@lucide/svelte/icons/info';
  import CloudDownload from '@lucide/svelte/icons/cloud-download';
  import Plus from '@lucide/svelte/icons/plus';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  const tabs: SettingsTab[] = ['general', 'devices', 'recording', 'storage', 'notifications', 'backup', 'mcp', 'installer', 'audit', 'about'];
  const tabLabel = settingsTabLabel;
  const themeLabel = (th: Theme) => (th === 'dark' ? t('Dark') : th === 'light' ? t('Light') : t('System'));

  // Recording on this computer.
  let rc = $state<RecordingConfig | null>(null);
  let rcUnavailable = $state(false);
  // Versions of the service's parts, read when About opens.
  let sys = $state<SystemInfo | null>(null);
  $effect(() => {
    if (app.settingsTab !== 'about' || !app.core) return;
    app.core.systemInfo().then(
      (s) => (sys = s),
      () => (sys = null),
    );
  });
  let rcError = $state('');
  let rcBusy = $state(false);
  $effect(() => {
    if (app.settingsTab !== 'recording' || !app.core) return;
    let gone = false;
    const load = () =>
      app.core!.getRecordingConfig().then(
        (c) => {
          if (gone) return;
          rc = c;
          rcUnavailable = false;
        },
        () => { if (!gone) rcUnavailable = true; },
      );
    void load();
    const id = setInterval(load, 10000);
    return () => { gone = true; clearInterval(id); };
  });
  let confirmRecording = $state(false);
  async function saveRecording(p: { enabled?: boolean; retentionDays?: number; minFreePercent?: number }) {
    rcBusy = true;
    rcError = '';
    try {
      rc = await app.core!.setRecordingConfig(p);
      app.recording = rc;
    } catch (e) {
      rcError = errorText(e);
    } finally {
      rcBusy = false;
    }
  }
  const gb = (n: number) => (n >= 100e9 ? (n / 1e9).toFixed(0) : (n / 1e9).toFixed(1));
  const RETENTION = [7, 14, 30, 60, 90, 0];

  // Cameras of another Hub are managed there, not here.
  const ownDevices = $derived(app.devices.filter((d) => !d.remote));
  let removing = $state<Device | null>(null);
  let busy = $state<string | null>(null);
  let deviceError = $state('');

  function onTabKey(e: KeyboardEvent) {
    const i = tabs.indexOf(app.settingsTab);
    let next = i;
    if (e.key === 'ArrowRight') next = (i + 1) % tabs.length;
    else if (e.key === 'ArrowLeft') next = (i - 1 + tabs.length) % tabs.length;
    else return;
    e.preventDefault();
    app.settingsTab = tabs[next];
    document.getElementById(`settings-tab-${tabs[next]}`)?.focus();
  }

  async function refresh(d: Device) {
    busy = d.id;
    deviceError = '';
    try {
      await app.core!.refreshDevice(d.id);
      await app.reloadDevices();
    } catch (e) {
      deviceError = errorText(e);
    } finally {
      busy = null;
    }
  }

  async function confirmRemove() {
    if (!removing) return;
    const d = removing;
    busy = d.id;
    deviceError = '';
    try {
      await app.core!.removeDevice(d.id);
      await app.reloadDevices();
      removing = null;
    } catch (e) {
      deviceError = errorText(e);
      removing = null;
    } finally {
      busy = null;
    }
  }
</script>

<div class="app-scroll">
  <div class="app-page">
    <div class="vn-col" style:gap="var(--space-4)">
      <h1 class="vn-text-title-lg app-page__title">{t('Settings')}</h1>
      <div class="vn-tabs" role="tablist" aria-label={t('Settings')}>
        {#each tabs as tab (tab)}
          <button
            id="settings-tab-{tab}"
            role="tab"
            aria-selected={app.settingsTab === tab}
            aria-controls="settings-panel"
            tabindex={app.settingsTab === tab ? 0 : -1}
            onclick={() => (app.settingsTab = tab)}
            onkeydown={onTabKey}>{tabLabel(tab)}</button
          >
        {/each}
      </div>
    </div>

    <div id="settings-panel" role="tabpanel" aria-labelledby="settings-tab-{app.settingsTab}" class="vn-col" style:gap="var(--space-6)">
      {#if app.settingsTab === 'general'}
        <section class="vn-section">
          <div class="vn-section__head"><Palette class="vn-ico--lg" /><h2>{t('Appearance')}</h2></div>
          <div class="vn-card">
            <div class="app-setting">
              <div class="app-setting__label" id="theme-label">
                <b>{t('Theme')}</b><span>{t('System follows the light or dark setting of this computer.')}</span>
              </div>
              <div class="vn-seg" role="group" aria-labelledby="theme-label">
                {#each THEMES as th (th)}
                  <button aria-pressed={app.theme === th} onclick={() => void app.setTheme(th)}>{themeLabel(th)}</button>
                {/each}
              </div>
            </div>
            <div class="app-setting">
              <div class="app-setting__label">
                <b><label for="set-language">{t('Language')}</label></b>
                <span>{t('Translations load at startup; a new language file needs no update.')}</span>
              </div>
              <select id="set-language" class="vn-input" value={app.language} onchange={(e) => void app.setLanguage(e.currentTarget.value)}>
                {#each LANGUAGES as l (l.code)}<option value={l.code} lang={l.code}>{l.name}</option>{/each}
              </select>
            </div>
            {#if canMeasure()}<UsageSetting />{/if}
          </div>
        </section>

        <section class="vn-section">
          <div class="vn-section__head"><LayoutGrid class="vn-ico--lg" /><h2>{t('Live wall')}</h2></div>
          <div class="vn-card">
            <div class="app-setting">
              <div class="app-setting__label" id="layout-label"><b>{t('Grid layout')}</b><span>{t('How many cameras share the screen.')}</span></div>
              <div class="vn-seg" role="group" aria-labelledby="layout-label">
                {#each LAYOUTS as l (l)}<button aria-pressed={app.layout === l} onclick={() => void app.setLayout(l)}>{l}</button>{/each}
              </div>
            </div>
            <div class="app-setting">
              <div class="app-setting__label">
                <b><label for="set-tour">{t('Auto-tour')}</label></b>
                <span>{t('Moves to the next page of cameras on its own.')}</span>
              </div>
              <select id="set-tour" class="vn-input" value={String(app.tourSeconds)} onchange={(e) => void app.setTourSeconds(Number(e.currentTarget.value))}>
                {#each TOUR_CHOICES as s (s)}
                  <option value={String(s)}>{s === 0 ? t('Off') : t('Every {seconds} s', { seconds: s })}</option>
                {/each}
              </select>
            </div>
            {#if native.exists}
              <div class="app-setting">
                <div class="app-setting__label" id="own-player">
                  <b>{t('Play H.265 with the graphics chip')}</b>
                  <span>{t('H.265 cameras play at full quality and use less of the processor. A camera that cannot play this way uses the other way by itself. Turn it off if the live picture looks wrong.')}</span>
                </div>
                <label class="vn-switch">
                  <input type="checkbox" aria-labelledby="own-player" checked={native.on} onchange={(e) => native.set(e.currentTarget.checked)} />
                  <span class="vn-switch__track"></span>
                </label>
              </div>
            {/if}
          </div>
        </section>

        <section class="vn-section">
          <div class="vn-section__head"><Keyboard class="vn-ico--lg" /><h2>{t('Keyboard shortcuts')}</h2></div>
          <div class="vn-card">
            <dl class="vn-grid" style:margin="0">
              <div class="vn-kv"><dt>{t('Select a tile')}</dt><dd><span class="app-kbd">1</span> – <span class="app-kbd">9</span></dd></div>
              <div class="vn-kv"><dt>{t('Maximize or go back')}</dt><dd><span class="app-kbd">Enter</span> · <span class="app-kbd">Esc</span></dd></div>
              <div class="vn-kv"><dt>{t('Change page')}</dt><dd><span class="app-kbd">←</span> <span class="app-kbd">→</span> · <span class="app-kbd">PgUp</span> <span class="app-kbd">PgDn</span></dd></div>
              <div class="vn-kv"><dt>{t('Grid layout 1, 4, 9, 16')}</dt><dd><span class="app-kbd">Alt</span> + <span class="app-kbd">1</span> – <span class="app-kbd">4</span></dd></div>
              <div class="vn-kv"><dt>{t('Move the selected PTZ camera')}</dt><dd><span class="app-kbd">←</span> <span class="app-kbd">↑</span> <span class="app-kbd">↓</span> <span class="app-kbd">→</span> · <span class="app-kbd">+</span> <span class="app-kbd">−</span></dd></div>
            </dl>
            <div><button class="vn-btn vn-btn--soft" onclick={() => (app.helpOpen = true)}>{t('All shortcuts')}</button></div>
          </div>
        </section>

        {#if app.stats?.available}
          <section class="vn-section">
            <div class="vn-card">
              <StatsSwitch id="settings-stats" checked={app.stats.enabled} onchange={(on) => void app.setStats(on)} />
            </div>
          </section>
        {/if}

        <DebugSettings />
        {#if isWeb}<WebAccess />{/if}
      {:else if app.settingsTab === 'devices'}
        <section class="vn-section">
          <div class="vn-section__head"><HardDrive class="vn-ico--lg" /><h2>{t('Devices')}</h2></div>
          <div class="vn-card">
            <div class="vn-card__title">
              <span class="app-spacer">{t('{count, plural, one {# device} other {# devices}}', { count: ownDevices.length })}</span>
              <button class="vn-btn vn-btn--ghost" onclick={() => app.openGroupDialog()}><FolderPlus />{t('New camera group')}</button>
              <button class="vn-btn vn-btn--ghost" onclick={() => app.openReceive()}><PackageOpen />{t('Receive handover')}</button>
              <button class="vn-btn vn-btn--soft" onclick={() => app.openAddDevice()}><Plus />{t('Add device')}</button>
            </div>
            {#if deviceError}
              <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{deviceError}</div></div>
            {/if}
            {#if ownDevices.length}
              <div>
                {#each ownDevices as d (d.id)}
                  <div class="vn-row">
                    <div class="vn-row__main">
                      <b>{d.name}</b>
                      <span>
                        {t(VENDOR_LABELS[d.info.vendor])}{d.info.model ? ` · ${d.info.model}` : ''} ·
                        <span class:vn-mono={!deviceAddress(d, t).cloud}>{deviceAddress(d, t).text}</span> ·
                        {t('{count, plural, one {# channel} other {# channels}}', { count: d.channels.length })}{#if app.group(d.groupId)}{` · ${t('In group {name}', { name: app.group(d.groupId)!.name })}`}{/if}{#if d.eventsOff}{` · ${t('Events off')}`}{/if}
                      </span>
                    </div>
                    <button class="vn-btn vn-btn--ghost" disabled={busy === d.id} onclick={() => app.openEditDevice(d.id)}><Pencil />{t('Edit')}</button>
                    {#if hasEventSwitch(d)}
                      <button class="vn-btn vn-btn--ghost" disabled={busy === d.id} onclick={() => (app.eventsDeviceId = d.id)}>{#if d.eventsOff}<Bell />{t('Turn on events')}{:else}<BellOff />{t('Turn off events')}{/if}</button>
                    {/if}
                    <button class="vn-btn vn-btn--ghost" disabled={busy === d.id} onclick={() => refresh(d)}><RefreshCw />{t('Refresh')}</button>
                    <button class="vn-btn vn-btn--danger" disabled={busy === d.id} onclick={() => (removing = d)}>{t('Remove')}</button>
                  </div>
                {/each}
              </div>
            {:else}
              <p style:margin="0" style:color="var(--ink-muted)">{t('No devices yet.')}</p>
            {/if}
          </div>
        </section>
      {:else if app.settingsTab === 'recording'}
        <section class="vn-section">
          <div class="vn-section__head"><HardDriveDownload class="vn-ico--lg" /><h2>{t('Recording on this computer')}</h2></div>
          <div class="vn-card">
            {#if rcUnavailable}
              <p class="app-settings__note">{t('Recording on this computer is not available with this VNVR service.')}</p>
            {:else if rc}
              <div class="app-setting app-setting--first">
                <div class="app-setting__label" id="rec-master">
                  <b>{t('Record on this computer')}</b>
                  <span>{t('Off by default. The recorder keeps recording as before; this keeps a second copy of the cameras you choose.')}</span>
                </div>
                <label class="vn-switch">
                  <input type="checkbox" aria-labelledby="rec-master" checked={rc.enabled} disabled={rcBusy}
                    onchange={(e) => {
                      const on = e.currentTarget.checked;
                      if (on) {
                        e.currentTarget.checked = false;
                        confirmRecording = true;
                      } else void saveRecording({ enabled: false });
                    }} />
                  <span class="vn-switch__track"></span>
                </label>
              </div>
              {#if rc.enabled}
                <p class="app-settings__note">
                  {t('Turn on recording for a camera in its Details panel.')}
                  {rc.background === 'service' ? t('The VNVR service keeps recording when the app is closed.') : rc.background === 'login' ? t('VNVR keeps recording when the app is closed and starts again when you sign in.') : t('VNVR keeps recording when the app is closed, until you sign out or restart.')}
                  {rc.keepAwake ? t('This computer is kept from sleeping while recording.') : ''}
                </p>
              {/if}
              {#if rc.paused}
                <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{t('Recording is paused: the disk has less than 10% or 10 GB free. Free some space or choose a folder on another disk.')}</div></div>
              {/if}
              <div class="app-disk" aria-label={t('Disk')}>
                <div class="app-disk__bar">
                  <span class="app-disk__vnvr" style:width="{rc.total ? (rc.used / rc.total) * 100 : 0}%"></span>
                  <span class="app-disk__other" style:width="{rc.total ? Math.max(0, (rc.total - rc.free - rc.used) / rc.total) * 100 : 0}%"></span>
                </div>
                <div class="app-disk__legend">
                  <span><i class="app-disk__key app-disk__key--vnvr"></i>{t('VNVR recordings: {size} GB', { size: gb(rc.used) })}</span>
                  <span><i class="app-disk__key app-disk__key--other"></i>{t('Other files')}</span>
                  <span class="app-spacer"></span>
                  <span>{t('{free} GB free of {total} GB', { free: gb(rc.free), total: gb(rc.total) })}</span>
                </div>
                <div class="app-disk__legend">{t('{count, plural, =0 {No camera is recording here.} one {# camera is recording here.} other {# cameras are recording here.}}', { count: rc.channels })}</div>
              </div>
              <RecordingFolder config={rc} onchange={(c) => (rc = c)} />
              <div class="app-setting">
                <label class="app-setting__label" for="rec-days"><b>{t('Keep recordings')}</b><span>{t('Older files are deleted. When space runs low, the oldest go first anyway.')}</span></label>
                <select id="rec-days" class="vn-input" value={String(rc.retentionDays)} disabled={rcBusy} onchange={(e) => void saveRecording({ retentionDays: Number(e.currentTarget.value) })}>
                  {#each RETENTION as d (d)}
                    <option value={String(d)}>{d ? t('{count, plural, one {# day} other {# days}}', { count: d }) : t('Until space runs low')}</option>
                  {/each}
                </select>
              </div>
              <div class="app-setting">
                <label class="app-setting__label" for="rec-free"><b>{t('Keep free space')}</b><span>{t('Below this, the oldest recordings are deleted.')}</span></label>
                <select id="rec-free" class="vn-input" value={String(rc.minFreePercent)} disabled={rcBusy} onchange={(e) => void saveRecording({ minFreePercent: Number(e.currentTarget.value) })}>
                  {#each [10, 15, 20, 30] as p (p)}<option value={String(p)}>{p}%</option>{/each}
                </select>
              </div>
              {#if rcError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{rcError}</div></div>{/if}
            {:else}
              <p class="app-settings__note">{t('Loading…')}</p>
            {/if}
          </div>
        </section>
      {:else if app.settingsTab === 'storage'}
        <StorageSettings />
      {:else if app.settingsTab === 'notifications'}
        <NotificationSettings />
      {:else if app.settingsTab === 'backup'}
        <BackupSettings />
      {:else if app.settingsTab === 'mcp'}
        <McpSettings />
      {:else if app.settingsTab === 'installer'}
        <InstallerSettings />
      {:else if app.settingsTab === 'audit'}
        <AuditLog />
      {:else}
        <section class="vn-section">
          <div class="vn-section__head"><CloudDownload class="vn-ico--lg" /><h2>{t('Updates')}</h2></div>
          <div class="vn-card">
            {#if !updates.supported}
              <p class="app-settings__note">{isWeb ? t('This server is updated where it was installed: run the Docker or install command again. Your data is kept.') : t('Updates are installed by the VNVR app. This preview in the browser cannot update.')}</p>
            {:else}
              <div class="app-setting app-setting--first">
                <div class="app-setting__label">
                  <b>{t('Version {version}', { version: updates.appVersion || '—' })}</b>
                  <span aria-live="polite">
                    {#if updates.checking}
                      {t('Checking for updates…')}
                    {:else if updates.available}
                      {t('Version {version} is available.', { version: updates.available.version })}
                    {:else if updates.upToDate && updates.checkedAt}
                      {t('VNVR is up to date. Checked at {time}.', { time: clockLabel(updates.checkedAt, currentLanguage()) })}
                    {:else}
                      {t('Updates are signed by the VNVR team and checked before they install.')}
                    {/if}
                  </span>
                </div>
                {#if updates.available && !updates.checking}
                  <button class="vn-btn vn-btn--primary" onclick={() => (updates.dialogOpen = true)}>{t('View update')}</button>
                {:else}
                  <button class="vn-btn" disabled={updates.checking || updates.installing} onclick={() => void updates.check()}><RefreshCw />{t('Check for updates')}</button>
                {/if}
              </div>
              {#if updates.available && !updates.checking && updates.available.notes}
                <div class="app-update__notes" aria-label={t('Release notes')}>{plainNotes(updates.available.notes)}</div>
              {/if}
              {#if updates.error}
                <div class="vn-banner vn-banner--danger" role="alert">
                  <TriangleAlert />
                  <div><b>{t('Could not check for updates.')}</b> {t('Check the internet connection and try again.')}<br /><span class="vn-mono app-update__detail">{updates.error}</span></div>
                </div>
              {/if}
              <div class="app-setting">
                <div class="app-setting__label" id="update-auto">
                  <b>{t('Check for updates at start-up')}</b>
                  <span>{t('VNVR asks before it installs anything.')}</span>
                </div>
                <label class="vn-switch">
                  <input type="checkbox" aria-labelledby="update-auto" checked={updates.autoCheck} onchange={(e) => updates.setAutoCheck(e.currentTarget.checked)} />
                  <span class="vn-switch__track"></span>
                </label>
              </div>
              <div class="app-setting">
                <div class="app-setting__label"><b>{t('Channel')}</b><span>{t('Only stable versions for now.')}</span></div>
                <span class="vn-badge">{t('Stable')}</span>
              </div>
              <div class="app-setting">
                <div class="app-setting__label"><b>{t('All versions')}</b><span>{t('Release notes and installers for every version.')}</span></div>
                <button class="vn-btn" onclick={() => void updates.open('releases')}><ExternalLink />{t('Open the release page')}</button>
              </div>
              {#if updates.after?.previous && updates.after.state !== 'ok'}
                <div class="app-setting">
                  <div class="app-setting__label">
                    <b>{t('Previous version')}</b>
                    <span>{t('Going back restores the app and its database as they were before the update. Devices and settings changed since then are lost.')}</span>
                  </div>
                  <button class="vn-btn" disabled={updates.rollingBack} onclick={() => void updates.rollBack()}>{t('Go back to version {version}', { version: updates.after.previous })}</button>
                </div>
              {/if}
            {/if}
          </div>
        </section>

        <section class="vn-section">
          <div class="vn-section__head"><Info class="vn-ico--lg" /><h2>{t('About')}</h2></div>
          <div class="vn-card">
            <dl class="vn-grid" style:margin="0">
              <div class="vn-kv"><dt>{t('App version')}</dt><dd class="vn-mono">{updates.appVersion || '—'}</dd></div>
              <div class="vn-kv"><dt>{t('Service version')}</dt><dd class="vn-mono">{sys?.coreVersion ?? app.hello?.coreVersion ?? '—'}</dd></div>
              <div class="vn-kv"><dt>{t('Video engine (go2rtc)')}</dt><dd class="vn-mono">{sys?.go2rtcVersion || '—'}</dd></div>
              <div class="vn-kv"><dt>{t('Update channel')}</dt><dd>{t('Stable')}</dd></div>
              <div class="vn-kv"><dt>{t('Protocol')}</dt><dd class="vn-mono">{app.hello?.proto ?? '—'}</dd></div>
              <div class="vn-kv"><dt>{t('Data source')}</dt><dd>{app.mock ? t('Demo data') : t('VNVR service on this computer')}</dd></div>
              <div class="vn-kv"><dt>{t('License')}</dt><dd>AGPL-3.0</dd></div>
            </dl>
          </div>
        </section>
      {/if}
    </div>
  </div>
</div>

<Dialog open={confirmRecording} size="sm" title={t('Record on this computer?')} onclose={() => (confirmRecording = false)}>
  <p>{t('VNVR will record the cameras you turn on here, in parallel with the recorder. While recording:')}</p>
  <ul class="app-confirm-list">
    <li>{isWeb ? t('The server records all day and night, with no browser open.') : t('The VNVR service keeps running after you close the app.')}</li>
    {#if !isWeb}<li>{t('This computer does not go to sleep on its own. The screen can still turn off; a laptop still sleeps when its lid is closed.')}</li>{/if}
    <li>{t('Recordings use disk space; the oldest are deleted when space runs low.')}</li>
  </ul>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (confirmRecording = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={rcBusy} onclick={async () => { confirmRecording = false; await saveRecording({ enabled: true }); }}>{t('Turn on recording')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!removing} size="sm" title={t('Remove {name}?', { name: removing?.name ?? '' })} onclose={() => (removing = null)}>
  <p>{t('Its cameras leave the live wall. You can add it again later.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (removing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={!!busy} onclick={confirmRemove}>{t('Remove')}</button>
  {/snippet}
</Dialog>
