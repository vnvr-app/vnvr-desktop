<script lang="ts">
  // A click on any <img data-zoom>, or on a [data-zoom-button] around one
  // (for the keyboard), shows it large. It is caught before the row or card
  // around the picture, whose own click still works everywhere else.
  import { t } from '../lib/i18n.svelte.ts';
  import X from '@lucide/svelte/icons/x';

  let el: HTMLDialogElement;
  let src = $state('');
  let name = $state('');

  function open(e: Event) {
    const at = e.target instanceof HTMLElement ? e.target : null;
    const img = at?.matches('[data-zoom-button]') ? at.querySelector('img[data-zoom]') : at;
    if (!(img instanceof HTMLImageElement) || !img.hasAttribute('data-zoom')) return;
    e.preventDefault();
    e.stopPropagation();
    src = img.currentSrc || img.src;
    name = img.alt || t('Picture of the event');
    el.showModal();
  }

  $effect(() => {
    window.addEventListener('click', open, true);
    return () => window.removeEventListener('click', open, true);
  });
</script>

<dialog bind:this={el} class="pz" aria-label={name} onclose={() => (src = '')} onclick={() => el.close()}>
  {#if src}<img {src} alt={name} />{/if}
  <button class="vn-btn vn-btn--icon pz-close" aria-label={t('Close')}><X /></button>
</dialog>

<style>
  .pz { padding: 0; border: 0; background: transparent; max-width: 92vw; max-height: 92vh; overflow: visible; cursor: zoom-out; }
  .pz::backdrop { background: rgb(0 0 0 / 0.82); }
  /* Small stored pictures are enlarged too, keeping their shape. */
  .pz img { display: block; width: 92vw; height: 86vh; object-fit: contain; }
  .pz-close { position: fixed; top: var(--space-4); right: var(--space-4); }
</style>
