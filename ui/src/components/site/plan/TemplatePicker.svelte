<script lang="ts">
  import { t } from '../../../lib/i18n.svelte.ts';
  import { TEMPLATE_IDS, templateName, type TemplateId } from '../../../lib/installer-shared/plan/templates.ts';
  import Building2 from '@lucide/svelte/icons/building-2';
  import House from '@lucide/svelte/icons/house';
  import Layers from '@lucide/svelte/icons/layers';
  import Store from '@lucide/svelte/icons/store';
  import Route from '@lucide/svelte/icons/route';
  import Warehouse from '@lucide/svelte/icons/warehouse';
  import PencilRuler from '@lucide/svelte/icons/pencil-ruler';

  let { onpick }: { onpick: (id: TemplateId) => void } = $props();
  const ICONS = { tube: Building2, single: House, two: Layers, shop: Store, street: Route, depot: Warehouse, free: PencilRuler };
</script>

<div class="templates">
  {#each TEMPLATE_IDS as id (id)}
    {@const Icon = ICONS[id]}
    <button type="button" onclick={() => onpick(id)}>
      <span><Icon size={20} /></span>
      {templateName(id, t)}
    </button>
  {/each}
</div>

<style>
  .templates { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: var(--space-4); }
  button {
    display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-3);
    min-height: 104px; padding: var(--space-4); text-align: left;
    font: inherit; font-size: 15px; font-weight: 600; color: var(--ink); cursor: pointer;
    border: 1px solid var(--line-100); border-radius: var(--radius-lg); background: var(--bg-100);
  }
  button:hover { background: var(--bg-200); }
  span { display: grid; place-items: center; width: 36px; height: 36px; border-radius: var(--radius-md); background: var(--tone-teal); color: var(--on-tone); }
</style>
