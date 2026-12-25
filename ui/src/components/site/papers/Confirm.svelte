<script lang="ts" module>
  export type Ask = { title: string; lines: string[]; risk: string; ok: string; danger?: boolean; tick?: string; run: () => unknown };
</script>

<script lang="ts">
  // Says what will change or go before it does.
  import Dialog from '../../Dialog.svelte';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { errorText } from '../../../lib/errors.ts';
  import { toast } from '../../../lib/toast.svelte.ts';

  let { ask, onclose }: { ask: Ask | null; onclose: () => void } = $props();
  let busy = $state(false);
  let ticked = $state(false);

  $effect(() => {
    void ask;
    ticked = false;
  });

  async function run() {
    busy = true;
    try {
      await ask!.run();
      onclose();
    } catch (e) {
      toast(t(errorText(e)), { kind: 'danger' });
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open={!!ask} size="sm" title={ask?.title ?? ''} onclose={() => !busy && onclose()}>
  {#if ask}
    {#each ask.lines as line, i (i)}<p class="line">{line}</p>{/each}
    <p>{ask.risk}</p>
    {#if ask.tick}<label class="tick"><input type="checkbox" bind:checked={ticked} />{ask.tick}</label>{/if}
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={onclose}>{t('Cancel')}</button>
    <button class="vn-btn" class:vn-btn--danger={ask?.danger} class:vn-btn--primary={!ask?.danger} disabled={busy || (!!ask?.tick && !ticked)} onclick={() => void run()}>{ask?.ok}</button>
  {/snippet}
</Dialog>

<style>
  .line { color: var(--ink); overflow-wrap: anywhere; }
  .tick { display: flex; gap: var(--space-2); align-items: center; font-size: 14px; }
</style>
