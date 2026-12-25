<script lang="ts">
  // A password field whose text can be checked: hidden until the eye is pressed.
  import { t } from '../lib/i18n.svelte.ts';
  import Eye from '@lucide/svelte/icons/eye';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import type { HTMLInputAttributes } from 'svelte/elements';

  let { value = $bindable(''), ...rest }: Omit<HTMLInputAttributes, 'type' | 'value'> & { value?: string } = $props();
  let shown = $state(false);
</script>

<span class="pw">
  <input {...rest} class="vn-input" type={shown ? 'text' : 'password'} bind:value spellcheck="false" autocapitalize="off" />
  <button type="button" class="pw__eye" aria-pressed={shown} aria-label={shown ? t('Hide password') : t('Show password')} title={shown ? t('Hide password') : t('Show password')} onclick={() => (shown = !shown)}>
    {#if shown}<EyeOff />{:else}<Eye />{/if}
  </button>
</span>

<style>
  .pw { position: relative; display: flex; }
  .pw input { flex: 1; min-width: 0; padding-right: 44px; }
  .pw__eye { position: absolute; top: 50%; right: 4px; transform: translateY(-50%); display: grid; place-items: center; width: 36px; height: 36px; padding: 0; border: 0; border-radius: var(--radius-md); background: none; color: var(--color-text-muted); cursor: pointer; }
  .pw__eye:hover { color: var(--color-text); }
  .pw__eye :global(svg) { width: 18px; height: 18px; }
</style>
