<script lang="ts" module>
  export interface Risk {
    title: string;
    /** The devices and what happens to each. */
    lines: string[];
    risk: string;
    ok: string;
    run: () => void;
  }
</script>

<script lang="ts">
  // Shown before anything is written to a real device: which ones, and what
  // can go wrong.
  import Dialog from '../../Dialog.svelte';
  import { t } from '../../../lib/i18n.svelte.ts';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { ask = $bindable(null) }: { ask?: Risk | null } = $props();
  let ticked = $state(false);
  $effect(() => {
    if (ask) ticked = false;
  });
  function go() {
    const run = ask!.run;
    ask = null;
    run();
  }
</script>

<Dialog open={!!ask} title={ask?.title ?? ''} size="sm" onclose={() => (ask = null)}>
  {#if ask}
    <ul class="app-confirm-list">
      {#each ask.lines as line, i (i)}<li>{line}</li>{/each}
    </ul>
    <div class="vn-banner vn-banner--warn" role="alert"><TriangleAlert /><div>{ask.risk}</div></div>
    <label class="app-cfg__ack"><input type="checkbox" bind:checked={ticked} />{t('I have the right to change these devices and have checked the list')}</label>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (ask = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger" disabled={!ticked} onclick={go}>{ask?.ok}</button>
  {/snippet}
</Dialog>
