<script lang="ts">
  // The paper as it will print. It holds customer text: no allow-scripts, so nothing in it runs.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { sealPaper } from '../../../lib/site/papers.ts';

  let { html }: { html: string } = $props();
</script>

<iframe sandbox="allow-same-origin" title={t('Preview')} srcdoc={sealPaper(html)}></iframe>

<style>
  iframe { width: 100%; height: 75vh; min-height: 420px; background: #fff; border: 1px solid var(--line-200); border-radius: var(--radius-md); }
</style>
