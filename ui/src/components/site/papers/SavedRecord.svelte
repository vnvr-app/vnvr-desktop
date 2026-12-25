<script lang="ts">
  // A signed record: read, printed or deleted, never edited.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { paperText, passed } from '../../../lib/site/papers.svelte.ts';
  import { cleanAcceptance } from '../../../lib/site/papers.ts';
  import { acceptanceHtml } from '../../../lib/installer-shared/papers/html.ts';
  import type { Doc } from '../../../lib/installer-shared/records/types.ts';
  import Editor from './Editor.svelte';
  import PaperActions from './PaperActions.svelte';
  import Confirm, { type Ask } from './Confirm.svelte';

  let { doc, onclose, ondeleted }: { doc: Doc; onclose: () => void; ondeleted: () => void } = $props();
  let ask = $state<Ask | null>(null);
  const a = $derived(cleanAcceptance(doc.data));
  const html = $derived(acceptanceHtml(a, paperText()));

  const remove = () =>
    (ask = {
      title: t('Delete this signed record?'),
      lines: [`${t('Customer')}: ${a.customer.name}`, `${t('Project')}: ${a.project.name}`, paperText().date(a.at)],
      risk: t('The record and its signatures cannot be brought back.'),
      tick: t('I no longer need this record'),
      ok: t('Delete record'),
      danger: true,
      run: async () => {
        await site.call('doc.delete', { id: doc.id });
        ondeleted();
      },
    });
</script>

<Editor title={t('Acceptance record')} {html} onback={onclose}>
  <section class="vn-card">
  <h3 class="vn-card__title">{a.customer.name} · {paperText().date(a.at)}</h3>
  <p>{t('{ok} of {count} items passed', { ok: a.items.filter((i) => i.ok).length, count: a.items.length })}</p>
  <ul>{#each a.items as i, k (k)}<li>{i.label}: {i.ok ? passed() : t('Not passed')}</li>{/each}</ul>
  </section>
  <div class="actions">
    <PaperActions {html} name={`${t('Acceptance record')} ${a.customer.name}`} />
    <button class="vn-btn vn-btn--danger vn-btn--lg" onclick={remove}>{t('Delete record')}</button>
  </div>
</Editor>
<Confirm {ask} onclose={() => (ask = null)} />

<style>
  p, h3 { margin: 0; }
  ul { margin: 0; padding-left: var(--space-5); color: var(--ink-muted); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
</style>
