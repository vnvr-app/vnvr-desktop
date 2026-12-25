<script lang="ts">
  // Takes a paper out of the app. On the Mac app: a PDF file, the system's share
  // menu, or a printer, all without leaving. Elsewhere: print or save as PDF.
  import { invoke, isTauri } from '@tauri-apps/api/core';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { errorText } from '../../../lib/errors.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { printPaper } from '../../../lib/site/papers.svelte.ts';
  import { isMac } from '../../../lib/zoom.svelte.ts';
  import FileDown from '@lucide/svelte/icons/file-down';
  import Share2 from '@lucide/svelte/icons/share-2';
  import Printer from '@lucide/svelte/icons/printer';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let { html, name, disabled = false }: { html: string; name: string; disabled?: boolean } = $props();
  const inApp = isTauri() && isMac;
  let busy = $state('');

  async function out(action: 'save' | 'share' | 'print') {
    busy = action;
    try {
      const path = await invoke<string | null>('paper_pdf', { name, html, action });
      if (path) toast(t('Saved: {path}', { path }), { ms: 12000 });
    } catch (e) {
      toast(`${t('The PDF could not be made.')} ${errorText(e)}`, { kind: 'danger' });
    } finally {
      busy = '';
    }
  }
</script>

{#if inApp}
  <button class="vn-btn vn-btn--lg" disabled={disabled || !!busy} onclick={() => void out('save')}>
    {#if busy === 'save'}<LoaderCircle class="app-spin" />{:else}<FileDown />{/if}{t('Export PDF')}
  </button>
  <button class="vn-btn vn-btn--lg" disabled={disabled || !!busy} onclick={() => void out('share')}>
    {#if busy === 'share'}<LoaderCircle class="app-spin" />{:else}<Share2 />{/if}{t('Share')}
  </button>
  <button class="vn-btn vn-btn--lg" disabled={disabled || !!busy} onclick={() => void out('print')}>
    {#if busy === 'print'}<LoaderCircle class="app-spin" />{:else}<Printer />{/if}{t('Print')}
  </button>
{:else}
  <button class="vn-btn vn-btn--lg" {disabled} onclick={() => void printPaper(html, name)}><Printer />{t('Print or save as PDF')}</button>
{/if}
