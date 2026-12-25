<script lang="ts">
  // Who the paper is from, as written on this paper.
  import { t } from '../../../lib/i18n.svelte.ts';
  import type { Draft } from '../../../lib/site/papers.svelte.ts';

  let { draft = $bindable() }: { draft: Draft } = $props();
</script>

<div class="vn-field">
  <label for="paper-name">{t('Shop name or your name')}</label>
  <input id="paper-name" class="vn-input" bind:value={draft.name} maxlength="100" />
</div>
<div class="vn-field">
  <label for="paper-phone">{t('Phone')}</label>
  <input placeholder={t('Optional')} id="paper-phone" class="vn-input" type="tel" bind:value={draft.phone} maxlength="32" />
</div>
<div class="vn-field">
  <label for="paper-address">{t('Shop address')}</label>
  <input placeholder={t('Optional')} id="paper-address" class="vn-input" bind:value={draft.address} maxlength="200" />
</div>
<div class="vn-field">
  <label for="paper-note">{t('Note')}</label>
  <textarea placeholder={t('Optional')} id="paper-note" class="vn-input" rows="3" bind:value={draft.note} maxlength="1000"></textarea>
</div>

<style>
  textarea.vn-input { height: auto; padding: var(--space-2) var(--space-3); resize: vertical; }
</style>
