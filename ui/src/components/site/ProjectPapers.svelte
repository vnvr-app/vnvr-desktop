<script lang="ts">
  // A project's papers: the saved quotes and acceptance records, and the one
  // being written or read. A saved record is kept as signed.
  import { t, currentLanguage } from '../../lib/i18n.svelte.ts';
  import { app } from '../../lib/app.svelte.ts';
  import { errorText } from '../../lib/errors.ts';
  import { toast } from '../../lib/toast.svelte.ts';
  import { startSheet } from '../../lib/installer-shared/papers/checklist.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { drafts, mine, paperText, stateOf, type Draft, builtInItems } from '../../lib/site/papers.svelte.ts';
  import { cleanAcceptance, cleanQuote } from '../../lib/site/papers.ts';
  import { money, total } from '../../lib/installer-shared/papers/model.ts';
  import type { Doc } from '../../lib/installer-shared/records/types.ts';
  import QuoteEditor from './papers/QuoteEditor.svelte';
  import AcceptEditor from './papers/AcceptEditor.svelte';
  import SavedRecord from './papers/SavedRecord.svelte';

  let { projectId }: { projectId: string } = $props();
  let docs = $state.raw<Doc[] | null>(null);
  const draft = $derived(drafts[projectId]);
  const papers = $derived((docs ?? []).filter((d) => d.kind === 'quote' || d.kind === 'acceptance'));
  /** A saved record is read, never edited. */
  const record = $derived(draft?.kind === 'acceptance' && draft.docId ? docs?.find((d) => d.id === draft.docId) : undefined);

  async function reload() {
    try {
      docs = (await app.core!.site<{ documents: Doc[] }>('doc.list', { projectId })).documents;
    } catch (e) {
      toast(t(errorText(e)), { kind: 'danger' });
    }
  }

  $effect(() => {
    void projectId;
    docs = null;
    if (app.core) void reload();
  });

  async function open(kind: Draft['kind'], doc?: Doc) {
    try {
      await mine.load();
    } catch (e) {
      toast(t(errorText(e)), { kind: 'danger' });
      return;
    }
    const q = doc?.kind === 'quote' ? cleanQuote(doc.data) : null;
    const d: Draft = {
      kind,
      docId: doc?.id,
      at: doc?.at ?? Date.now(),
      lines: q?.lines ?? [],
      name: q?.installer.name ?? mine.profile.name,
      phone: q ? (q.installer.phone ?? '') : mine.profile.phone,
      address: q ? (q.installer.address ?? '') : mine.profile.address,
      note: q?.note ?? '',
      ...startSheet(site.data.checklists, builtInItems()),
      withPlan: true,
      customerSign: [],
      installerSign: null,
      remember: true,
      clean: '',
    };
    d.clean = stateOf(d);
    drafts[projectId] = d;
  }

  function close() {
    drafts[projectId] = undefined;
  }

  const title = (d: Doc) => (d.kind === 'quote' ? t('Quote') : t('Acceptance record'));
  function detail(d: Doc): string {
    if (d.kind === 'quote') return money(total(cleanQuote(d.data).lines), currentLanguage());
    const items = cleanAcceptance(d.data).items;
    return t('{ok} of {count} items passed', { ok: items.filter((i) => i.ok).length, count: items.length });
  }
  const project = $derived(site.data.projects.find((p) => p.id === projectId));
</script>

{#if !project}
  <p>{t('This project was removed.')}</p>
{:else if record}
  <SavedRecord doc={record} onclose={close} ondeleted={() => { close(); void reload(); }} />
{:else if draft?.kind === 'quote'}
  <QuoteEditor bind:draft={() => drafts[projectId]!, (v) => (drafts[projectId] = v)} {project} onclose={close} onchanged={reload} />
{:else if draft?.kind === 'acceptance' && !draft.docId}
  <AcceptEditor bind:draft={() => drafts[projectId]!, (v) => (drafts[projectId] = v)} {project} onclose={close} onsaved={async (id) => { await reload(); draft.docId = id; }} />
{:else}
  <section class="vn-card">
    <div class="bar">
      <button class="vn-btn vn-btn--primary" onclick={() => void open('quote')}>{t('New quote')}</button>
      <button class="vn-btn" onclick={() => void open('acceptance')}>{t('New acceptance record')}</button>
    </div>
    {#if docs === null}
      <p class="muted">{t('Loading')}</p>
    {:else if !papers.length}
      <p class="muted">{t('No documents yet.')}</p>
    {:else}
      <ul>
        {#each papers as d (d.id)}
          <li>
            <button onclick={() => void open(d.kind === 'quote' ? 'quote' : 'acceptance', d)}>
              <b>{title(d)}</b>
              <span class="muted">{paperText().date(d.at)}</span>
              <span>{detail(d)}</span>
            </button>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
{/if}

<style>
  .bar { display: flex; flex-wrap: wrap; gap: var(--space-3); }
  .muted { margin: 0; color: var(--ink-muted); }
  ul { list-style: none; margin: 0; padding: 0; }
  li { border-bottom: 1px solid var(--line-100); }
  li button { display: grid; grid-template-columns: 2fr 1fr 2fr; gap: var(--space-3); width: 100%; padding: var(--space-3) var(--space-2); font: inherit; font-size: 14px; text-align: left; background: none; border: 0; color: var(--ink); cursor: pointer; }
  li button:hover { background: var(--bg-200); }
</style>
