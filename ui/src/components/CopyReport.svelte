<script lang="ts">
  // In the top right corner of a video that does not show: copies the video
  // report (lib/video/diag.ts) in one click.
  import { t } from '../lib/i18n.svelte.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { copyText } from '../lib/clipboard.ts';
  import ClipboardCopy from '@lucide/svelte/icons/clipboard-copy';

  let { report }: { report: () => string } = $props();

  async function copy(e: Event) {
    e.stopPropagation();
    await copyText(report());
    toast(t('Report copied. Send it to the VNVR team by Zalo or email.'));
  }
  // The tile under this has its own clicks and keys.
  const stop = (e: Event) => e.stopPropagation();
</script>

<button type="button" class="app-tile__btn app-copyreport" title={t('Copy report')} aria-label={t('Copy report')} onclick={copy} ondblclick={stop} onkeydown={stop}><ClipboardCopy size={13} /></button>

<style>
  .app-copyreport { flex: none; pointer-events: auto; }
</style>
