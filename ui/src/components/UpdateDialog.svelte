<script lang="ts">
  // "Update available" and "the update did not finish".
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { dayLabel } from '../lib/dates.ts';
  import { app } from '../lib/app.svelte.ts';
  import { updates, percent, shellText, plainNotes } from '../lib/updates.svelte.ts';
  import Dialog from './Dialog.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Info from '@lucide/svelte/icons/info';

  const u = $derived(updates.available);
  const recordingHere = $derived(!!app.recording?.enabled && app.recording.channels > 0);
  const windows = typeof navigator !== 'undefined' && /Windows/.test(navigator.userAgent);
  const pct = $derived(percent(updates.progress));
  const failed = $derived(updates.after?.state === 'failed' ? updates.after : null);
  let failedClosed = $state(false);

  const required = $derived(u?.required);
  const why = $derived(required ? (currentLanguage() === 'vi' ? required.vi : required.en) : '');

  const released = $derived(u?.date ? dayLabel(u.date, currentLanguage()) : '');
</script>

<Dialog open={!!u && (updates.dialogOpen || !!required)} locked={!!required} size="sm" title={required ? t('Update VNVR to continue') : t('VNVR {version} is available', { version: u?.version ?? '' })} onclose={() => { if (!updates.installing) updates.dialogOpen = false; }}>
  {#if u}
    {#if required}
      <div class="vn-banner vn-banner--warn" role="alert">
        <TriangleAlert />
        <div><b>{t('This version can no longer be used.')}</b> {why || t('Update to version {version} to keep using VNVR.', { version: u.version })}</div>
      </div>
    {/if}
    <p class="app-update__meta">
      {t('You have version {version}.', { version: u.currentVersion })}
      {#if released}{t('Released on {date}.', { date: released })}{/if}
    </p>
    {#if u.skipped && !required}
      <p class="app-settings__note">{t('You went back from this version before.')}</p>
    {/if}
    {#if u.notes}
      <div class="app-update__notes" aria-label={t('Release notes')}>{plainNotes(u.notes)}</div>
    {/if}
    {#if required}
      <p class="app-settings__note">{t('Recording and alerts keep running until you install.')}</p>
    {/if}
    {#if recordingHere}
      <div class="vn-banner vn-banner--warn" role="note">
        <TriangleAlert />
        <div><b>{t('Recording on this computer pauses during the update.')}</b> {t('It starts again on its own when VNVR restarts, usually within a minute.')}</div>
      </div>
    {:else}
      <p class="app-settings__note">{t('VNVR closes, installs the update and opens again. Live view stops for a moment.')}</p>
    {/if}
    {#if windows}
      <p class="app-settings__note">{t('Windows asks for permission to install.')}</p>
    {/if}
    {#if updates.installing}
      <div class="app-update__progress" role="status">
        <div class="app-update__bar" role="progressbar" aria-label={t('Downloading')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={pct ?? undefined}>
          <span style:width="{pct ?? 100}%" class:app-update__bar--busy={pct === null}></span>
        </div>
        <span>{pct === null || pct < 100 ? t('Downloading…') : t('Installing…')}{pct !== null && pct < 100 ? ` ${pct}%` : ''}</span>
      </div>
    {/if}
    {#if updates.installError}
      <div class="vn-banner vn-banner--danger" role="alert">
        <TriangleAlert />
        <div><b>{t('The update could not be installed.')}</b> {required ? t('Try again, or install it from the release page.') : t('VNVR keeps the current version. Try again later.')}<br /><span class="vn-mono app-update__detail">{updates.installError}</span></div>
      </div>
    {/if}
  {/if}
  {#snippet footer()}
    {#if !required}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={updates.installing} onclick={() => (updates.dialogOpen = false)}>{t('Later')}</button>
    {:else if updates.installError}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => void updates.open('releases')}>{t('Open the release page')}</button>
    {/if}
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={updates.installing} onclick={() => void updates.install()}>{t('Install and restart')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!failed && !failedClosed} size="sm" title={t('The update did not finish')} onclose={() => (failedClosed = true)}>
  {#if failed}
    <div class="vn-banner vn-banner--danger" role="alert">
      <TriangleAlert />
      <div>
        <b>{failed.reason ? shellText(failed.reason) : t('The VNVR service did not start after the update.')}</b>
        {t('Live view and recording need the service.')}
      </div>
    </div>
    <p class="app-update__meta">
      {t('Version {from} was updated to {to}.', { from: failed.from, to: failed.to })}
      {failed.coreVersion ? t('The service reports version {version}.', { version: failed.coreVersion }) : ''}
    </p>
    {#if failed.previous}
      <p class="app-settings__note"><Info size={14} /> {t('Going back restores the app and its database as they were before the update. Devices and settings changed since then are lost.')}</p>
    {:else}
      <p class="app-settings__note">{t('Install the previous version from the release page, or send the service log to the VNVR team.')}</p>
    {/if}
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => void updates.open('logs')}>{t('Show the service log')}</button>
    {#if failed?.previous}
      <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={updates.rollingBack} onclick={() => void updates.rollBack()}>{t('Go back to version {version}', { version: failed.previous })}</button>
    {:else}
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={() => void updates.open('releases')}>{t('Open the release page')}</button>
    {/if}
  {/snippet}
</Dialog>
