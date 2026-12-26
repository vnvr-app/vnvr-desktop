<script lang="ts">
  // Shown on a video that has had no picture for a while: says which step it
  // is held up at, and gives a report to copy for the VNVR team.
  import Dialog from './Dialog.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { copyText } from '../lib/clipboard.ts';
  import type { VideoStep } from '../lib/video/diag.ts';
  import ClipboardCopy from '@lucide/svelte/icons/clipboard-copy';

  let { report }: { report: () => { step: VideoStep; text: string } } = $props();

  let shown = $state<{ step: VideoStep; text: string } | null>(null);

  const steps: Record<VideoStep, () => string> = {
    service: () => t('The VNVR service has not opened the video.'),
    gateway: () => t('The app cannot connect to the video engine on this computer.'),
    format: () => t('The camera has not said which video format it sends.'),
    data: () => t('No video data has arrived from the camera.'),
    keyframe: () => t('Waiting for the camera to send a full picture (keyframe).'),
    decode: () => t('Video data arrives, but this computer cannot decode it.'),
    screen: () => t('The picture is decoded, but it is not drawn on screen.'),
  };

  async function copy() {
    await copyText(shown!.text);
    toast(t('Report copied. Send it to the VNVR team by Zalo or email.'));
  }

  // The tile under this has its own clicks and keys.
  const stop = (e: Event) => e.stopPropagation();
</script>

<!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
<div class="app-vdiag" onclick={stop} ondblclick={stop} onkeydown={stop} oncontextmenu={stop}>
  <div class="app-vdiag__box">
    <button data-theme="dark" class="vn-btn vn-btn--sm app-vdiag__open" onclick={() => (shown = report())}>{t('Error details')}</button>
  </div>
  <Dialog open={!!shown} size="lg" title={t('Why this video is not showing')} onclose={() => (shown = null)}>
    {#if shown}
      <p><b>{steps[shown.step]()}</b></p>
      <p>{t('The report holds no password, address or camera name. Copy it and send it to the VNVR team by Zalo or email.')}</p>
      <textarea class="app-vdiag__text" readonly rows="14" aria-label={t('Report text')} value={shown.text}></textarea>
    {/if}
    {#snippet footer()}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (shown = null)}>{t('Close')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={copy}><ClipboardCopy />{t('Copy report')}</button>
    {/snippet}
  </Dialog>
</div>

<style>
  /* Below the loading ring, in the middle of the tile. */
  .app-vdiag__box { position: absolute; inset: 0; container-type: size; pointer-events: none; z-index: 2; }
  .app-vdiag__open { position: absolute; left: 50%; top: calc(50% + 30px); transform: translateX(-50%); pointer-events: auto; white-space: nowrap; }
  /* A small tile (the 16 grid): smaller, against the bottom edge. */
  @container (max-height: 170px) {
    .app-vdiag__open { top: auto; bottom: 2px; height: 20px; min-height: 0; padding-block: 0; font-size: 11px; }
  }
  .app-vdiag__text { font-family: var(--font-mono); font-size: 12px; line-height: 17px; width: 100%; box-sizing: border-box; resize: vertical; padding: var(--space-3); border-radius: var(--radius-md); border: 1px solid var(--line-200); background: var(--bg-100); color: var(--ink); white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
