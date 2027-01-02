<script lang="ts">
  // Shown where something relies on a device's own events while the user has
  // them turned off: says so, and offers to turn them on.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    deviceIds: readonly string[];
    /** What that means here. */
    text: string;
    compact?: boolean;
  }
  let { deviceIds, text, compact = false }: Props = $props();
  const off = $derived([...new Set(deviceIds)].map((id) => app.device(id)).filter((d) => d?.eventsOff).map((d) => d!));
</script>

{#each off as d (d.id)}
  <div class="vn-banner vn-banner--warn eo" class:eo--compact={compact} role="note">
    <TriangleAlert />
    <div>
      <span>{t('Events of {name} are off.', { name: d.name })} {text}</span>
      {#if !d.remote}<button type="button" class="app-link" onclick={() => (app.eventsDeviceId = d.id)}>{t('Turn on events')}</button>{/if}
    </div>
  </div>
{/each}

<style>
  .eo > div { display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-1); }
  .eo--compact { padding: var(--space-2) var(--space-3); }
</style>
