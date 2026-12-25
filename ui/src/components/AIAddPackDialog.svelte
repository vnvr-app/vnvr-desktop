<script lang="ts">
  // Add a model pack: a folder with an ONNX model and vnvr-model.json. On the
  // desktop the folder can be dropped on the window; anywhere its path can be pasted.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { isTauri } from '../core/tauri.ts';
  import type { AIDetector } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import FolderInput from '@lucide/svelte/icons/folder-input';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import CircleCheck from '@lucide/svelte/icons/circle-check';

  interface Props {
    open: boolean;
    onclose: () => void;
    /** use: the user asked to switch to it at once. */
    onadded: (d: AIDetector, use: boolean) => void;
  }
  let { open, onclose, onadded }: Props = $props();

  const desktop = isTauri();
  let path = $state('');
  let busy = $state(false);
  let error = $state('');
  let added = $state<AIDetector | null>(null);
  let over = $state(false);

  $effect(() => {
    if (!open) return;
    path = '';
    error = '';
    added = null;
    busy = false;
    over = false;
  });

  // Tauri delivers dropped files and folders as paths (the webview never sees their content).
  $effect(() => {
    if (!open || !desktop) return;
    let gone = false;
    let unlisten: (() => void) | undefined;
    import('@tauri-apps/api/webview')
      .then(({ getCurrentWebview }) =>
        getCurrentWebview().onDragDropEvent((ev) => {
          const p = ev.payload;
          if (p.type === 'enter' || p.type === 'over') over = true;
          else if (p.type === 'leave') over = false;
          else if (p.type === 'drop') {
            over = false;
            if (p.paths[0] && !busy && !added) {
              path = p.paths[0];
              void check();
            }
          }
        }),
      )
      .then((u) => {
        if (gone) u();
        else unlisten = u;
      })
      .catch(() => {});
    return () => {
      gone = true;
      unlisten?.();
    };
  });

  async function check() {
    if (!app.core || !path.trim()) return;
    busy = true;
    error = '';
    try {
      added = await app.core.aiAddPack(path.trim());
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog {open} title={t('Add model pack')} {onclose}>
  <p>{t('A model pack is a folder with an ONNX model and its vnvr-model.json description.')}</p>
  {#if added}
    <div class="app-ai-result" role="status">
      <CircleCheck />
      <div>
        <b>{added.name}{added.version ? ` ${added.version}` : ''}</b>
        <div class="app-ai-chips">{#each added.classes as c (c)}<span class="app-ai-chip">{classLabel(c)}</span>{/each}</div>
        {#if added.license}<span class="app-ai-result__meta">{t('License: {license}', { license: added.license })}</span>{/if}
      </div>
    </div>
    <p class="app-ai-small">{t('VNVR shows the license the pack declares. Using the model under that license is up to you.')}</p>
  {:else}
    {#if desktop}
      <div class="app-ai-drop" class:app-ai-drop--over={over}>
        <FolderInput class="vn-ico--lg" />
        <span>{t('Drop the model folder here')}</span>
      </div>
    {/if}
    <div class="vn-field">
      <label for="ai-pack-path">{desktop ? t('Or paste the folder path') : t('Folder path')}</label>
      <input id="ai-pack-path" class="vn-input vn-input--mono" bind:value={path} spellcheck="false" autocomplete="off" disabled={busy}
        onkeydown={(e) => e.key === 'Enter' && void check()} />
    </div>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {/if}
  {#snippet footer()}
    {#if added}
      <button class="vn-btn" onclick={() => onadded(added!, false)}>{t('Done')}</button>
      <button class="vn-btn vn-btn--primary" onclick={() => onadded(added!, true)}>{t('Use now')}</button>
    {:else}
      <button class="vn-btn" onclick={onclose}>{t('Cancel')}</button>
      <button class="vn-btn vn-btn--primary" disabled={busy || !path.trim()} onclick={() => void check()}>
        {#if busy}<LoaderCircle class="app-spin" />{t('Checking…')}{:else}{t('Check and add')}{/if}
      </button>
    {/if}
  {/snippet}
</Dialog>
