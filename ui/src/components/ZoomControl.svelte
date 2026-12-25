<script lang="ts">
  // Zoom out, the current zoom (back to the whole picture) and zoom in, on a video.
  import ZoomIn from '@lucide/svelte/icons/zoom-in';
  import ZoomOut from '@lucide/svelte/icons/zoom-out';
  import { t } from '../lib/i18n.svelte.ts';
  import { MAX_ZOOM, zoomKey, type PictureZoom } from '../lib/zoom.svelte.ts';

  /** free: the wheel and dragging work without the key here. */
  let { zoom, free = true }: { zoom: PictureZoom; free?: boolean } = $props();
  const run = (fn: () => void) => (e: MouseEvent) => {
    e.stopPropagation();
    fn();
  };
  const hint = $derived(free ? t('Scroll to zoom, drag to move the picture') : t('Hold {key} and scroll to zoom, hold {key} and drag to move the picture', { key: zoomKey }));
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<span class="app-zoomctl" ondblclick={(e) => e.stopPropagation()}>
  {#if zoom.on}
    <button class="app-tile__btn" title={t('Zoom out')} aria-label={t('Zoom out')} onclick={run(zoom.out)}><ZoomOut size={14} /></button>
    <button class="app-tile__btn app-tile__btn--text" title={t('Show the whole picture')} aria-label={t('Show the whole picture')} onclick={run(zoom.reset)}>{zoom.view.s.toFixed(1)}×</button>
  {/if}
  <button class="app-tile__btn" title={`${t('Zoom in')}. ${hint}`} aria-label={t('Zoom in')} disabled={zoom.view.s >= MAX_ZOOM} onclick={run(zoom.in)}><ZoomIn size={14} /></button>
</span>
