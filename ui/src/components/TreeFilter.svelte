<script lang="ts">
  // The small search field under the device list's heading (Live,
  // Playback): filters by camera or device name, accents optional
  // (lib/treeFilter.ts). Esc clears it.
  import { t } from '../lib/i18n.svelte.ts';
  import Search from '@lucide/svelte/icons/search';
  import X from '@lucide/svelte/icons/x';

  interface Props {
    value: string;
    /** How many cameras the filter keeps, for screen readers. */
    found?: number;
  }
  let { value = $bindable(''), found }: Props = $props();
  let input = $state<HTMLInputElement>();
</script>

<div class="app-tf" role="search">
  <div class="app-tf__box">
  <Search class="app-tf__icon" size={14} aria-hidden="true" />
  <input
    bind:this={input}
    class="vn-input app-tf__input"
    type="search"
    placeholder={t('Find a camera or device')}
    aria-label={t('Find a camera or device')}
    autocomplete="off"
    spellcheck="false"
    bind:value
    onkeydown={(e) => {
      if (e.key === 'Escape' && value) {
        e.stopPropagation();
        value = '';
      }
    }}
  />
  {#if value}
    <button type="button" class="app-tf__clear" aria-label={t('Clear')} title={t('Clear')} onclick={() => ((value = ''), input?.focus())}><X size={13} /></button>
    {#if found !== undefined}<span class="app-visually-hidden" role="status">{t('{count, plural, =0 {No camera found} one {# camera found} other {# cameras found}}', { count: found })}</span>{/if}
  {/if}
  </div>
</div>

<style>
  .app-tf { padding: 0 var(--space-2) var(--space-2); }
  .app-tf__box { position: relative; display: flex; align-items: center; }
  .app-tf :global(.app-tf__icon) { position: absolute; left: 9px; color: var(--ink-subtle); pointer-events: none; }
  .app-tf__input { width: 100%; height: 30px; padding: 0 28px 0 30px; font-size: 13px; }
  .app-tf__input::-webkit-search-cancel-button { display: none; }
  .app-tf__clear { position: absolute; right: 5px; width: 20px; height: 20px; padding: 0; border: 0; border-radius: var(--radius-full); background: transparent; color: var(--ink-muted); display: inline-flex; align-items: center; justify-content: center; cursor: pointer; }
  .app-tf__clear:hover { background: var(--bg-200); color: var(--ink); }
</style>
