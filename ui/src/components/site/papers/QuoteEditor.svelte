<script lang="ts">
  // A quote: lines from the price list with their quantities, the total, the
  // paper. A saved quote keeps its own prices.
  import { t, currentLanguage } from '../../../lib/i18n.svelte.ts';
  import { errorText } from '../../../lib/errors.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { siteNav } from '../../../lib/site/nav.svelte.ts';
  import { mine, paperText, stateOf, totalWord, type Draft } from '../../../lib/site/papers.svelte.ts';
  import { quoteHtml } from '../../../lib/installer-shared/papers/html.ts';
  import { money, total, type Quote } from '../../../lib/installer-shared/papers/model.ts';
  import type { Doc, Project } from '../../../lib/installer-shared/records/types.ts';
  import Editor from './Editor.svelte';
  import PaperActions from './PaperActions.svelte';
  import Installer from './Installer.svelte';
  import Confirm, { type Ask } from './Confirm.svelte';

  let { draft = $bindable(), project, onclose, onchanged }: { draft: Draft; project: Project; onclose: () => void; onchanged: () => Promise<void> } = $props();
  let ask = $state<Ask | null>(null);
  let busy = $state(false);
  const customer = $derived(site.data.customers.find((c) => c.id === project.customerId));
  const sum = $derived(money(total(draft.lines), currentLanguage()));
  const ready = $derived(!!draft.lines.length && !!draft.name.trim());

  const paper = (): Quote => ({
    installer: { name: draft.name.trim(), phone: draft.phone.trim() || undefined, address: draft.address.trim() || undefined },
    customer: { name: customer?.name ?? '', phone: customer?.phone },
    project: { name: project.name, address: project.address || customer?.address },
    lines: draft.lines.map((l) => ({ ...l })),
    note: draft.note.trim(),
  });
  const html = $derived(quoteHtml(paper(), draft.at, paperText()));

  function add(e: Event) {
    const select = e.currentTarget as HTMLSelectElement;
    const p = site.data.prices.find((x) => x.id === select.value);
    if (p) draft.lines.push({ name: p.name, unit: p.unit, price: p.price, qty: 1 });
    select.value = '';
  }
  function setQty(i: number, e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const qty = Math.min(99999, Math.max(1, Math.round(Number(input.value)) || 1));
    draft.lines[i].qty = qty;
    input.value = String(qty);
  }

  async function save() {
    busy = true;
    try {
      await mine.fill({ name: draft.name, phone: draft.phone, address: draft.address }).catch(() => {});
      const d = await site.call<Doc>('doc.save', { id: draft.docId, projectId: project.id, kind: 'quote', data: paper() });
      draft.docId = d.id;
      draft.at = d.at;
      draft.clean = stateOf(draft);
      await onchanged();
      toast(t('Saved to the project.'));
    } catch (e) {
      toast(t(errorText(e)), { kind: 'danger' });
    } finally {
      busy = false;
    }
  }

  function back() {
    if (stateOf(draft) === draft.clean) return onclose();
    ask = { title: t('Leave without saving?'), lines: [`${totalWord()}: ${sum}`], risk: t('What you changed on this quote is lost.'), ok: t('Leave'), danger: true, run: onclose };
  }
  const remove = () =>
    (ask = {
      title: t('Delete this quote?'),
      lines: [`${t('Customer')}: ${customer?.name ?? ''}`, `${totalWord()}: ${sum}`],
      risk: t('The quote cannot be brought back.'),
      ok: t('Delete quote'),
      danger: true,
      run: async () => {
        await site.call('doc.delete', { id: draft.docId });
        onclose();
        await onchanged();
      },
    });

  function toPrices() {
    siteNav.projectId = null;
    siteNav.tab = 'prices';
  }
</script>

<Editor title={t('Quote')} {html} onback={back}>
  <section class="vn-card">
  <h3 class="vn-card__title">{t('Items')}</h3>
  {#if !draft.lines.length}<p class="muted">{t('No items yet.')}</p>{/if}
  {#if draft.lines.length}
    <table>
      <thead><tr><th>{t('Item')}</th><th>{t('Quantity')}</th><th class="n">{t('Amount')}</th><th></th></tr></thead>
      <tbody>
        {#each draft.lines as l, i (i)}
          <tr>
            <td>{l.name}<br /><span class="muted">{money(l.price, currentLanguage())}{l.unit ? ` / ${l.unit}` : ''}</span></td>
            <td><input class="vn-input qty" type="number" min="1" max="99999" aria-label="{t('Quantity')}: {l.name}" value={l.qty} onchange={(e) => setQty(i, e)} /></td>
            <td class="n">{money(l.price * l.qty, currentLanguage())}</td>
            <td class="n"><button class="vn-btn vn-btn--ghost vn-btn--sm" aria-label={t('Take out: {name}', { name: l.name })} onclick={() => draft.lines.splice(i, 1)}>{t('Remove')}</button></td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
  {#if site.data.prices.length}
    <select class="vn-input" aria-label={t('Add from the price list')} onchange={add}>
      <option value="">{t('Add from the price list')}</option>
      {#each site.data.prices as p (p.id)}
        <option value={p.id}>{p.name} — {money(p.price, currentLanguage())}{p.unit ? ` / ${p.unit}` : ''}</option>
      {/each}
    </select>
  {:else}
    <p class="muted">{t('Your price list is empty. Add items to it first.')}</p>
    <div><button class="vn-btn" onclick={toPrices}>{t('Edit price list')}</button></div>
  {/if}
  <p class="total">{totalWord()}: <b>{sum}</b></p>
  </section>
  <section class="vn-card">
    <h3 class="vn-card__title">{t('Handed over by')}</h3>
    <Installer bind:draft />
  </section>
  <div class="actions">
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={!ready || busy} onclick={() => void save()}>{t('Save quote')}</button>
    <PaperActions {html} name={`${t('Quote')} ${customer?.name ?? ''}`} disabled={!ready} />
    {#if draft.docId}<button class="vn-btn vn-btn--danger vn-btn--lg" onclick={remove}>{t('Delete quote')}</button>{/if}
  </div>
</Editor>
<Confirm {ask} onclose={() => (ask = null)} />

<style>
  h3 { margin: 0; }
  .muted { margin: 0; color: var(--ink-muted); }
  table { width: 100%; border-collapse: collapse; font-size: 14px; }
  th, td { text-align: left; padding: var(--space-2) var(--space-1); border-bottom: 1px solid var(--line-100); overflow-wrap: anywhere; }
  th { font-size: 12px; color: var(--ink-subtle); }
  .n { text-align: right; white-space: nowrap; }
  .qty { width: 90px; }
  .total { margin: 0; font-size: 18px; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
</style>
