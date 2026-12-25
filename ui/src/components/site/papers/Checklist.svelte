<script lang="ts">
  // What an acceptance record checks: tick, add, change or remove items, and keep
  // them as a named list for the next records.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { errorText } from '../../../lib/errors.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { builtInItems, type Draft } from '../../../lib/site/papers.svelte.ts';
  import { changedFrom, unticked, withItem } from '../../../lib/installer-shared/papers/checklist.ts';
  import type { Checklist } from '../../../lib/installer-shared/records/types.ts';
  import Confirm, { type Ask } from './Confirm.svelte';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Plus from '@lucide/svelte/icons/plus';

  let { draft = $bindable() }: { draft: Draft } = $props();
  let ask = $state<Ask | null>(null);
  let added = $state('');
  let editing = $state<{ at: number; label: string } | null>(null);
  let name = $state<string | null>(null);

  const lists = $derived(site.data.checklists);
  const current = $derived(lists.find((l) => l.id === draft.listId));
  const changed = $derived(changedFrom(draft.items, current?.items ?? builtInItems()));
  const fail = (e: unknown) => toast(t(errorText(e)), { kind: 'danger' });
  const refused = () => toast(t('That item is empty, already there, or the list is full.'), { kind: 'danger' });

  function pick(list: Checklist | undefined) {
    if ((list?.id ?? '') === (current?.id ?? '')) return;
    const go = () => {
      editing = null;
      draft.listId = list?.id ?? '';
      draft.items = unticked(list?.items ?? builtInItems());
    };
    if (!changed && !draft.items.some((i) => i.ok)) return go();
    ask = { title: t('Switch to another list?'), lines: [list?.name ?? t('Default list')], risk: t('The ticks and unsaved items on this record are lost.'), ok: t('Switch'), run: go };
  }
  function add(e: SubmitEvent) {
    e.preventDefault();
    const next = withItem(draft.items, added);
    if (!next) return refused();
    draft.items = next;
    added = '';
  }
  function rename(e: SubmitEvent) {
    e.preventDefault();
    const next = editing && withItem(draft.items, editing.label, editing.at);
    if (!next) return refused();
    draft.items = next;
    editing = null;
  }
  function remove(at: number) {
    editing = null;
    draft.items = draft.items.filter((_, i) => i !== at);
  }
  async function keep(id: string | undefined, listName: string) {
    const saved = await site.call<Checklist>('checklist.save', { id, name: listName, items: draft.items.map((i) => i.label) });
    draft.listId = saved.id;
    name = null;
    toast(t('Saved.'));
  }
  function saveNew(e: SubmitEvent) {
    e.preventDefault();
    if (name?.trim()) void keep(undefined, name.trim()).catch(fail);
  }
  const update = (l: Checklist) =>
    (ask = {
      title: t('Change this list?'),
      lines: [l.name, t('{count, plural, one {# item} other {# items}}', { count: draft.items.length })],
      risk: t('New records use the changed list. Records already saved keep their items.'),
      ok: t('Change'),
      run: () => keep(l.id, l.name),
    });
  const drop = (l: Checklist) =>
    (ask = {
      title: t('Delete this list?'),
      lines: [l.name, ...l.items],
      risk: t('The list is removed. Records already saved keep their items.'),
      ok: t('Delete list'),
      danger: true,
      run: async () => {
        await site.call('checklist.delete', { id: l.id });
        draft.listId = '';
      },
    });
</script>

{#if lists.length}
  <div class="row" role="group" aria-label={t('List name')}>
    <button class="vn-btn" class:vn-btn--primary={!current} aria-pressed={!current} onclick={() => pick(undefined)}>{t('Default list')}</button>
    {#each lists as l (l.id)}
      <button class="vn-btn" class:vn-btn--primary={l.id === current?.id} aria-pressed={l.id === current?.id} onclick={() => pick(l)}>{l.name}</button>
    {/each}
  </div>
{/if}
{#each draft.items as item, i (i)}
  {#if editing?.at === i}
    <form class="row" onsubmit={rename}>
      <input class="vn-input grow" aria-label={t('Checklist item')} maxlength="100" bind:value={editing.label} />
      <button class="vn-btn vn-btn--primary" type="submit">{t('Change')}</button>
      <button class="vn-btn vn-btn--ghost" type="button" onclick={() => (editing = null)}>{t('Cancel')}</button>
    </form>
  {:else}
    <div class="item">
      <label class="tick"><input type="checkbox" bind:checked={item.ok} />{item.label}</label>
      <button class="vn-btn vn-btn--ghost" aria-label={t('Change {name}', { name: item.label })} title={t('Change {name}', { name: item.label })} onclick={() => (editing = { at: i, label: item.label })}><Pencil /></button>
      <button class="vn-btn vn-btn--ghost" aria-label={t('Remove {name}', { name: item.label })} title={t('Remove {name}', { name: item.label })} onclick={() => remove(i)}><Trash2 /></button>
    </div>
  {/if}
{:else}
  <p class="muted">{t('Add at least one item.')}</p>
{/each}
<form class="row" onsubmit={add}>
  <input class="vn-input grow" aria-label={t('New item')} placeholder={t('New item')} maxlength="100" bind:value={added} />
  <button class="vn-btn" type="submit" disabled={!added.trim()}><Plus />{t('Add checklist item')}</button>
</form>
{#if name === null}
  <div class="row">
    {#if current && changed}<button class="vn-btn" disabled={!draft.items.length} onclick={() => update(current)}>{t('Save changes to this list')}</button>{/if}
    <button class="vn-btn" disabled={!draft.items.length} onclick={() => (name = '')}>{t('Save as a new list')}</button>
    {#if current}<button class="vn-btn vn-btn--ghost" onclick={() => drop(current)}>{t('Delete list')}</button>{/if}
  </div>
{:else}
  <form class="row" onsubmit={saveNew}>
    <input class="vn-input grow" aria-label={t('List name')} placeholder={t('List name')} maxlength="100" bind:value={name} />
    <button class="vn-btn vn-btn--primary" type="submit" disabled={!name.trim()}>{t('Save list')}</button>
    <button class="vn-btn vn-btn--ghost" type="button" onclick={() => (name = null)}>{t('Cancel')}</button>
  </form>
{/if}
<Confirm {ask} onclose={() => (ask = null)} />

<style>
  .row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .grow { flex: 1 1 200px; width: auto; }
  .item { display: flex; align-items: center; gap: var(--space-1); }
  .tick { flex: 1; min-width: 0; display: flex; gap: var(--space-2); align-items: center; font-size: 14px; cursor: pointer; overflow-wrap: anywhere; }
  .muted { margin: 0; color: var(--ink-muted); }
</style>
