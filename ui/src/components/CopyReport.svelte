<script lang="ts">
  // On a video that does not show: copies the video report (lib/video/diag.ts)
  // in one click. A large view has a button of its own under the label or the
  // ring. In a grid tile the label itself is the button, and by the ring an
  // icon whose button covers the ring too.
  import { t } from '../lib/i18n.svelte.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { copyText } from '../lib/clipboard.ts';
  import ClipboardCopy from '@lucide/svelte/icons/clipboard-copy';

  interface Props {
    report: (() => string) | null;
    large: boolean;
    /** The state's words ("Signal lost"); none beside the loading ring. */
    label?: string;
  }
  let { report, large, label }: Props = $props();

  async function copy(e: Event) {
    e.stopPropagation();
    await copyText(report!());
    toast(t('Report copied. Send it to the VNVR team by Zalo or email.'));
  }
  // The tile under this has its own clicks and keys.
  const stop = (e: Event) => e.stopPropagation();
</script>

{#snippet button(kind: string, words?: string)}
  <button type="button" class="app-copyreport app-copyreport--{kind}" title={t('Copy report')} aria-label={words ? undefined : t('Copy report')} onclick={copy} ondblclick={stop} onkeydown={stop}>
    {#if words}<span>{words}</span>{/if}<ClipboardCopy />
  </button>
{/snippet}

{#if label && (large || !report)}
  <span>{label}</span>
{/if}
{#if report}
  {#if large}
    {@render button(label ? 'below' : 'under-ring', t('Copy report'))}
  {:else}
    {@render button(label ? 'label' : 'ring', label)}
  {/if}
{/if}

<style>
  .app-copyreport { font: inherit; font-weight: 600; height: 26px; padding: 0 10px; border: 0; border-radius: var(--radius-full); background: var(--video-scrim); color: #fff; display: inline-flex; align-items: center; justify-content: center; gap: 6px; white-space: nowrap; cursor: pointer; pointer-events: auto; }
  .app-copyreport:hover { background: rgb(0 0 0 / .75); }
  /* The words keep the colour of the state; the tile's pill and icon styles do not apply inside. */
  .app-copyreport span { background: none !important; padding: 0 !important; }
  .app-copyreport :global(svg) { width: 14px !important; height: 14px !important; stroke: currentColor !important; }
  .app-copyreport--label { color: var(--warn); }
  /* Out of the flow, so the ring stays in the middle. */
  .app-copyreport--under-ring { position: absolute; left: 50%; top: calc(100% + 10px); transform: translateX(-50%); }
  .app-copyreport--ring { position: absolute; top: 0; bottom: 0; left: 0; right: -30px; height: auto; padding: 0; background: none; justify-content: flex-end; }
  .app-copyreport--ring:hover { background: none; }
  .app-copyreport--ring :global(svg) { width: 24px !important; height: 24px !important; padding: 5px; box-sizing: border-box; border-radius: var(--radius-full); background: var(--video-scrim); }
</style>
