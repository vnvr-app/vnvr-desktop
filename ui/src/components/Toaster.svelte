<script lang="ts">
  import { dismiss, toasts } from '../lib/toast.svelte.ts';
  import { t } from '../lib/i18n.svelte.ts';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import CircleAlert from '@lucide/svelte/icons/circle-alert';
  import X from '@lucide/svelte/icons/x';

  // A modal dialog is in the top layer, above any z-index. The toasts go there
  // too, and are shown again for each new one so that it lies above a dialog
  // opened since.
  let el: HTMLDivElement;
  let last = 0;
  $effect(() => {
    const newest = toasts.at(-1)?.id ?? 0;
    if (!el.showPopover) return; // jsdom
    const open = el.matches(':popover-open');
    if (open && (newest === 0 || newest > last)) el.hidePopover();
    if (newest > 0 && (!open || newest > last)) el.showPopover();
    last = Math.max(last, newest);
  });
</script>

<div bind:this={el} class="app-toasts" popover="manual" role="status" aria-live="polite">
  {#each toasts as m (m.id)}
    <div class="app-toast" class:app-toast--danger={m.kind === 'danger'}>
      {#if m.kind === 'danger'}<CircleAlert />{:else}<CircleCheck />{/if}
      <span class="app-toast__text">{m.text}</span>
      {#if m.action}
        {@const act = m.action}
        <button class="vn-btn vn-btn--ghost app-toast__action" onclick={() => { act.run(); dismiss(m.id); }}>{act.label}</button>
      {/if}
      <button class="app-toast__close" aria-label={t('Close')} onclick={() => dismiss(m.id)}><X size={14} /></button>
    </div>
  {/each}
</div>
