<script lang="ts" module>
  export interface Ask {
    title: string;
    /** Exactly what changes: names, addresses, old → new. */
    lines: string[];
    risk: string;
    /** What has to be ticked first, when records can be lost. */
    tick?: string;
    ok: string;
    danger?: boolean;
    run: () => unknown;
  }
</script>

<script lang="ts">
  // The warning before an important action.
  import Dialog from '../../Dialog.svelte';
  import { siteErrorText } from '../../../lib/site/records-text.ts';
  import { t } from '../../../lib/i18n.svelte.ts';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { ask = $bindable() }: { ask: Ask | null } = $props();
  let ticked = $state(false);
  let busy = $state(false);
  let error = $state('');

  $effect(() => {
    void ask;
    ticked = false;
    busy = false;
    error = '';
  });

  const close = () => {
    if (!busy) ask = null;
  };

  async function run() {
    if (!ask || busy) return;
    busy = true;
    error = '';
    try {
      await ask.run();
      ask = null;
    } catch (e) {
      error = siteErrorText(e);
      busy = false;
    }
  }
</script>

<Dialog open={!!ask} title={ask?.title ?? ''} size="sm" onclose={close}>
  {#if ask}
    <div class="vn-col">
      <ul class="lines">
        {#each ask.lines as line, i (i)}<li>{line}</li>{/each}
      </ul>
      <div class="vn-banner" class:vn-banner--danger={ask.danger} class:vn-banner--warn={!ask.danger}><TriangleAlert /><div>{ask.risk}</div></div>
      {#if ask.tick}<label class="tick"><input type="checkbox" bind:checked={ticked} />{ask.tick}</label>{/if}
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
    </div>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={close}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--lg" class:vn-btn--danger={ask?.danger} class:vn-btn--primary={!ask?.danger} disabled={busy || (!!ask?.tick && !ticked)} onclick={run}>{ask?.ok}</button>
  {/snippet}
</Dialog>

<style>
  .lines { margin: 0; padding: 0; list-style: none; overflow-wrap: anywhere; }
  .tick { display: flex; gap: var(--space-3); align-items: flex-start; }
</style>
