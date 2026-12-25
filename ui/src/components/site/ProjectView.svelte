<script lang="ts">
  // One project: its devices, plan, checks, papers and handover.
  import { t } from '../../lib/i18n.svelte.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { siteNav, type ProjectTab } from '../../lib/site/nav.svelte.ts';
  import ProjectHeader from './records/ProjectHeader.svelte';
  import ProjectDevices from './ProjectDevices.svelte';
  import ProjectPlan from './ProjectPlan.svelte';
  import ProjectCheck from './ProjectCheck.svelte';
  import ProjectPapers from './ProjectPapers.svelte';
  import ProjectHandover from './ProjectHandover.svelte';

  let { projectId }: { projectId: string } = $props();
  const project = $derived(site.data.projects.find((p) => p.id === projectId));

  const tabs: { id: ProjectTab; label: () => string }[] = [
    { id: 'devices', label: () => t('Devices') },
    { id: 'plan', label: () => t('Floor plan') },
    { id: 'check', label: () => t('Checks') },
    { id: 'papers', label: () => t('Documents') },
    { id: 'handover', label: () => t('Handover') },
  ];
  const Views = { devices: ProjectDevices, plan: ProjectPlan, check: ProjectCheck, papers: ProjectPapers, handover: ProjectHandover };
  const View = $derived(Views[siteNav.projectTab]);
</script>

<ProjectHeader {projectId} />
<div class="vn-tabs" role="tablist" aria-label={project?.name ?? ''}>
  {#each tabs as tab (tab.id)}
    <button role="tab" aria-selected={siteNav.projectTab === tab.id} onclick={() => (siteNav.projectTab = tab.id)}>{tab.label()}</button>
  {/each}
</div>
{#if project}<View {projectId} />{/if}

