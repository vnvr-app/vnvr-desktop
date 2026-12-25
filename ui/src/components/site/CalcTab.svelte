<script lang="ts">
  // Disk and PoE calculators, and the model notes that can prefill them.
  import HddCalc from './plan/HddCalc.svelte';
  import PoeCalc from './plan/PoeCalc.svelte';
  import ModelNotes from './plan/ModelNotes.svelte';
</script>

<section class="vn-section">
  <div class="calcs">
    <HddCalc />
    <PoeCalc />
  </div>
  <ModelNotes />
</section>

<style>
  .calcs { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); align-items: start; gap: var(--space-4); }
</style>
