<script lang="ts">
  // The folder recordings go to (FolderForm), and what a NAS or a network
  // drive means for them.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import type { RecordingConfig } from '../core/index.ts';
  import FolderForm, { type RecordingLogin } from './FolderForm.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { config, onchange }: { config: RecordingConfig; onchange: (c: RecordingConfig) => void } = $props();

  /** Slower than this, a few HD cameras do not fit. */
  const SLOW = 10e6;

  async function save(dir: string, login?: RecordingLogin) {
    const c = await app.core!.setRecordingConfig({ dir, ...(login && { login }) });
    app.recording = c;
    onchange(c);
  }
</script>

{#if config.offline}
  <div class="vn-banner vn-banner--warn" role="alert"><TriangleAlert /><div>
    <b>{t('The recording folder is not connected.')}</b>
    {#if config.fallback}{t('Recordings go to {folder} for now. VNVR goes back to the chosen folder by itself when it is connected again.', { folder: config.fallback })}{/if}
  </div></div>
{/if}
<FolderForm id="rec" current={config.dir} defaultDir={config.defaultDir} {save}
  help={t('A separate disk in this computer is best. A NAS or network drive also works, with risks that are shown before you choose it.')}
  pickTitle={t('Choose where recordings go')}
  check={(dir, login) => app.core!.checkRecordingFolder(dir, login)}
  title={(found) => (found.network ? t('Record to a network folder?') : t('Change the recording folder?'))}>
  {#snippet risks(found)}
  {#if found.speed < SLOW}
    <div class="vn-banner vn-banner--warn" role="alert"><TriangleAlert /><div>{t('This folder is slow. With several HD cameras, recordings may have gaps.')}</div></div>
  {/if}
  {#if found.network}
    <div class="vn-banner vn-banner--danger"><TriangleAlert /><div><b>{t('A network folder is less safe than a disk in this computer.')}</b></div></div>
    <ul class="app-confirm-list">
      <li>{t('If the NAS or the network goes down, VNVR tells you and records to {folder} until it is back. Around a minute of video can be lost at the switch.', { folder: config.defaultDir ?? t('the default folder') })}</li>
      <li>{t('Meanwhile this computer’s disk fills up. When space runs low there, the oldest recordings in that folder are deleted.')}</li>
      <li>{t('What was recorded there is not moved to the NAS afterwards. It still plays in VNVR.')}</li>
      <li>{t('Recordings on the NAS cannot be watched while it is not connected.')}</li>
      <li>{t('Every recording camera sends video over the network all the time, about 2 to 8 Mb/s in HD. Use a cable, not Wi-Fi, and turn off the NAS’s sleep mode.')}</li>
      <li>{t('Recordings are not encrypted. Anyone who can open this folder can watch or delete them.')}</li>
    </ul>
  {/if}
  <p class="app-settings__note">{t('Recordings made so far stay in the old folder and still play. New ones go to the new folder.')}</p>
  {/snippet}
</FolderForm>
