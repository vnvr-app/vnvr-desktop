<script lang="ts">
  // The folder of the pictures VNVR takes by itself (FolderForm), apart from
  // the one of the recordings.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import type { PictureFolder } from '../core/index.ts';
  import FolderForm, { type RecordingLogin } from './FolderForm.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { folder, onchange }: { folder: PictureFolder; onchange: (f: PictureFolder) => void } = $props();

  async function save(dir: string, login?: RecordingLogin) {
    onchange(await app.core!.setPictureFolder(dir === folder.defaultDir ? '' : dir, login));
  }
</script>

{#if folder.offline}
  <div class="vn-banner vn-banner--warn" role="alert"><TriangleAlert /><div>
    <b>{t('The picture folder is not connected.')}</b>
    {t('New pictures go to {folder} for now. VNVR goes back to the chosen folder by itself when it is connected again.', { folder: folder.defaultDir })}
  </div></div>
{/if}
{#if folder.away?.length}
  <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{t('Older pictures cannot be shown until this folder is connected again: {folder}', { folder: folder.away.join(', ') })}</div></div>
{/if}
<FolderForm id="pics" current={folder.dir || folder.defaultDir} defaultDir={folder.defaultDir} {save}
  help={t('Pictures of events, people, vehicles, plates and violations. They have a folder of their own, apart from the recordings; both can be on the same disk or NAS.')}
  pickTitle={t('Choose where pictures go')}
  check={(dir, login) => app.core!.checkPictureFolder(dir, login)}
  title={(found) => (found.network ? t('Keep pictures in a network folder?') : t('Change the picture folder?'))}>
  {#snippet risks(found)}
    {#if found.network}
      <div class="vn-banner vn-banner--danger"><TriangleAlert /><div><b>{t('A network folder is less safe than a disk in this computer.')}</b></div></div>
    {/if}
    <ul class="app-confirm-list">
      <li>{t('New pictures go into a folder of their own, VNVR-pictures, inside the one you chose. Nothing else there is touched.')}</li>
      <li>{t('Pictures taken so far stay in the old folder and are still shown. Do not delete that folder.')}</li>
      <li>{t('Pictures are not encrypted. Anyone who can open this folder can see faces and plates in them.')}</li>
      {#if found.network}
        <li>{t('If the NAS or the network goes down, new pictures go to {folder} until it is back. They are not moved afterwards.', { folder: folder.defaultDir })}</li>
        <li>{t('Pictures on the NAS cannot be seen while it is not connected.')}</li>
      {/if}
      <li>{t('Pictures older than 30 days are deleted automatically, except those of confirmed violations.')}</li>
    </ul>
  {/snippet}
</FolderForm>
