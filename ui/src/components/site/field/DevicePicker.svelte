<script lang="ts">
  // One device of the site book, grouped by project.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { addressOf } from './text.ts';

  let { value = $bindable(''), id, disabled = false }: { value?: string; id: string; disabled?: boolean } = $props();

  const groups = $derived.by(() => {
    const live = site.data.devices.filter((d) => !d.removedAt);
    const of = (projectId: string) => live.filter((d) => (d.projectId ?? '') === projectId);
    const out = site.data.projects.map((p) => ({
      label: [site.data.customers.find((c) => c.id === p.customerId)?.name, p.name].filter(Boolean).join(' · '),
      devices: of(p.id),
    }));
    out.push({ label: t('Not in a project'), devices: of('') });
    return out.filter((g) => g.devices.length);
  });
</script>

<select {id} class="vn-input" bind:value {disabled}>
  <option value="">{t('Choose a device')}</option>
  {#each groups as g (g.label)}
    <optgroup label={g.label}>
      {#each g.devices as d (d.id)}<option value={d.id}>{d.name} ({addressOf(d)})</option>{/each}
    </optgroup>
  {/each}
</select>
