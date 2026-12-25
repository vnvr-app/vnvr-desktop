<script lang="ts">
  // A turning ring with a counting number, in place of "Connecting…".
  import { onMount } from 'svelte';
  import { loadPercent } from '../lib/load-percent.ts';

  /** Read out by screen readers; not drawn. */
  let { label }: { label: string } = $props();

  let percent = $state(1);
  onMount(() => {
    const t0 = performance.now();
    const id = setInterval(() => (percent = loadPercent(performance.now() - t0)), 100);
    return () => clearInterval(id);
  });
</script>

<div class="app-ring" role="status" aria-label={label}>
  <div class="app-ring__turn" aria-hidden="true"></div>
  <b aria-hidden="true">{percent}%</b>
</div>
