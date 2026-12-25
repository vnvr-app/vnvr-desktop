<script lang="ts">
  // The floor plan of a project. Keyed by project: the editor keeps its own copy while open.
  import PlanEditor from './plan/PlanEditor.svelte';

  let { projectId }: { projectId: string } = $props();
</script>

{#key projectId}
  <PlanEditor {projectId} />
{/key}
