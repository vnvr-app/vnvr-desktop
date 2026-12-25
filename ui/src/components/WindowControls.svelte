<script lang="ts">
  // Minimize / maximize / close for Windows and Linux, where the window has no
  // system frame. Pinned to the top-right corner so it also sits over the setup
  // wizard and the boot screen. macOS keeps its own traffic lights.
  import { t } from '../lib/i18n.svelte.ts';
  import { chrome } from '../lib/window-chrome.svelte.ts';
  import Minus from '@lucide/svelte/icons/minus';
  import Square from '@lucide/svelte/icons/square';
  import Copy from '@lucide/svelte/icons/copy';
  import X from '@lucide/svelte/icons/x';
</script>

{#if chrome.drawsControls}
  <div class="app-winctl app-winctl--{chrome.kind}">
    <button class="app-winctl__btn" tabindex="-1" aria-label={t('Minimize')} title={t('Minimize')} onclick={() => void chrome.minimize()}><Minus /></button>
    <button
      class="app-winctl__btn"
      tabindex="-1"
      aria-label={chrome.maximized ? t('Restore down') : t('Maximize')}
      title={chrome.maximized ? t('Restore down') : t('Maximize')}
      onclick={() => void chrome.toggleMaximize()}
    >
      {#if chrome.maximized}<Copy size={13} class="app-winctl__restore" />{:else}<Square size={12} />{/if}
    </button>
    <button class="app-winctl__btn app-winctl__btn--close" tabindex="-1" aria-label={t('Close')} title={t('Close')} onclick={() => void chrome.close()}><X /></button>
  </div>
{/if}
