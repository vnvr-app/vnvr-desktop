<script lang="ts" module>
  import type { RecordingFolderCheck, RecordingLogin } from '../core/index.ts';
  export type { RecordingFolderCheck, RecordingLogin };
</script>

<script lang="ts">
  // Choosing a folder VNVR writes to by itself. Another folder is tried first
  // (it writes a test file), and a dialog says what it is like and what can go
  // wrong, before anything changes.
  import type { Snippet } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { bytesText } from '../lib/cloud.ts';
  import { isTauri } from '../core/tauri.ts';
  import Dialog from './Dialog.svelte';
  import PasswordInput from './PasswordInput.svelte';
  import FolderOpen from '@lucide/svelte/icons/folder-open';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    id: string;
    /** The folder in use now. */
    current: string;
    defaultDir?: string;
    help: string;
    /** Title of the system's folder window. */
    pickTitle: string;
    check: (dir: string, login?: RecordingLogin) => Promise<RecordingFolderCheck>;
    save: (dir: string, login?: RecordingLogin) => Promise<void>;
    title: (found: RecordingFolderCheck) => string;
    /** What changes and what is at risk, under the facts. */
    risks: Snippet<[RecordingFolderCheck]>;
  }
  let { id, current, defaultDir, help, pickTitle, check: tryFolder, save: use, title, risks }: Props = $props();

  /** What is typed; null follows the folder in use. */
  let typed = $state<string | null>(null);
  const dir = $derived(typed ?? current);
  const next = $derived(dir.trim());
  const changed = $derived(!!next && next !== current);
  // \\server\share: the Windows service signs in to it by itself.
  const share = $derived(next.startsWith('\\\\'));
  let username = $state('');
  let password = $state('');
  const login = $derived(share && username.trim() ? { username: username.trim(), password } : undefined);

  let checking = $state(false);
  let saving = $state(false);
  let error = $state('');
  let found = $state.raw<RecordingFolderCheck | null>(null);

  async function pick() {
    const { invoke } = await import('@tauri-apps/api/core');
    const p = await invoke<string | null>('pick_folder', { title: pickTitle }).catch(() => null);
    if (p) typed = p;
  }

  async function check(to: string) {
    typed = to;
    checking = true;
    error = '';
    try {
      found = await tryFolder(to, login);
    } catch (e) {
      error = errorText(e);
    } finally {
      checking = false;
    }
  }

  async function save() {
    if (!found) return;
    saving = true;
    error = '';
    try {
      await use(found.dir, login);
      typed = null;
      username = password = '';
    } catch (e) {
      error = errorText(e);
    } finally {
      saving = false;
      found = null;
    }
  }
</script>

<div class="app-setting app-setting--stack">
  <label class="app-setting__label" for="{id}-dir"><b>{t('Folder')}</b><span>{help}</span></label>
  <div class="app-inline">
    <input id="{id}-dir" class="vn-input vn-mono" value={dir} oninput={(e) => (typed = e.currentTarget.value)} spellcheck="false" disabled={checking || saving} />
    {#if isTauri()}<button class="vn-btn" disabled={checking || saving} onclick={() => void pick()}><FolderOpen />{t('Choose folder')}</button>{/if}
  </div>
  {#if changed && share}
    <div class="rf-login">
      <label for="{id}-user">{t('User name on the NAS')}<input id="{id}-user" class="vn-input" bind:value={username} autocomplete="off" spellcheck="false" placeholder={t('Optional')} disabled={checking || saving} /></label>
      <label for="{id}-pass">{t('Password')}<PasswordInput id="{id}-pass" bind:value={password} disabled={checking || saving} /></label>
    </div>
  {/if}
  <div class="app-inline">
    <button class="vn-btn" disabled={!changed || checking || saving} onclick={() => void check(next)}>
      {#if checking}<LoaderCircle class="app-spin" />{t('Trying the folder…')}{:else}{t('Use this folder')}{/if}
    </button>
    {#if defaultDir && current !== defaultDir}
      <button class="vn-btn vn-btn--ghost" disabled={checking || saving} onclick={() => void check(defaultDir!)}>{t('Back to the default folder')}</button>
    {/if}
  </div>
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
</div>

<Dialog open={!!found} title={found ? title(found) : ''} onclose={() => (found = null)}>
  {#if found}
    <dl class="rf-facts">
      <dt>{t('Now')}</dt><dd class="vn-mono">{current}</dd>
      <dt>{t('New folder')}</dt><dd class="vn-mono">{found.dir}</dd>
      <dt>{t('Where it is')}</dt><dd>{found.network ? t('On another machine, over the network') : t('On a disk of this computer')}</dd>
      <dt>{t('Disk space')}</dt><dd>{t('{free} free of {total}', { free: bytesText(found.free), total: bytesText(found.total) })}</dd>
      <dt>{t('Writing speed')}</dt><dd>{t('{speed}/s', { speed: bytesText(found.speed) })}</dd>
    </dl>
    {@render risks(found)}
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (found = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--lg" class:vn-btn--danger={found?.network} class:vn-btn--primary={!found?.network} disabled={saving} onclick={() => void save()}>{found?.network ? t('Accept the risks and use it') : t('Use this folder')}</button>
  {/snippet}
</Dialog>

<style>
  .rf-login { display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-3); font-size: 13px; }
  .rf-login label { display: grid; gap: var(--space-1); }
  .rf-facts { display: grid; grid-template-columns: max-content 1fr; gap: var(--space-2) var(--space-4); margin: 0; font-size: 13px; }
  .rf-facts dt { color: var(--ink-muted); }
  .rf-facts dd { margin: 0; overflow-wrap: anywhere; }
</style>
