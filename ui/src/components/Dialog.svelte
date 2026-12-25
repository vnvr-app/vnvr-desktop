<script lang="ts">
  // Modal dialog on the native <dialog> element (focus trap, Esc, backdrop).
  import type { Snippet } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import X from '@lucide/svelte/icons/x';

  interface Props {
    open: boolean;
    title: string;
    size?: 'md' | 'sm' | 'lg';
    onclose: () => void;
    /** No close button, Esc or backdrop: only the dialog's own actions. */
    locked?: boolean;
    children: Snippet;
    footer?: Snippet;
    tabs?: Snippet;
  }
  let { open, title, size = 'md', locked = false, onclose, children, footer, tabs }: Props = $props();

  let el: HTMLDialogElement;
  const id = `dlg-${Math.random().toString(36).slice(2, 8)}`;

  $effect(() => {
    if (open && !el.open) el.showModal();
    else if (!open && el.open) el.close();
  });
</script>

<dialog
  bind:this={el}
  class="app-dialog"
  class:app-dialog--sm={size === 'sm'}
  class:app-dialog--lg={size === 'lg'}
  aria-labelledby={id}
  oncancel={(e) => locked && e.preventDefault()}
  onclose={() => { if (!open) return; if (locked) el.showModal(); else onclose(); }}
  onclick={(e) => !locked && e.target === el && onclose()}
>
  {#if open}
    <div class="app-dialog__inner">
      <div class="app-dialog__head">
        <h2 id={id} class="vn-text-title">{title}</h2>
        {#if !locked}<button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Close')} onclick={onclose}><X /></button>{/if}
      </div>
      {@render tabs?.()}
      <div class="app-dialog__body">{@render children()}</div>
      {#if footer}<div class="app-dialog__foot">{@render footer()}</div>{/if}
    </div>
  {/if}
</dialog>
