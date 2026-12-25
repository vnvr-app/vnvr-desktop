<script lang="ts">
  // The installer's price list, used by quotes.
  import { t, currentLanguage } from '../../lib/i18n.svelte.ts';
  import { errorText } from '../../lib/errors.ts';
  import { toast } from '../../lib/toast.svelte.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { money, parsePrice } from '../../lib/installer-shared/papers/model.ts';
  import type { Price } from '../../lib/installer-shared/records/types.ts';
  import Confirm, { type Ask } from './papers/Confirm.svelte';

  let editing = $state<Price | null>(null);
  let name = $state('');
  let unit = $state('');
  let price = $state('');
  let ask = $state<Ask | null>(null);

  const each = (p: { price: number; unit?: string }) => [money(p.price, currentLanguage()), p.unit].filter(Boolean).join(' / ');
  const fail = (e: unknown) => toast(t(errorText(e)), { kind: 'danger' });

  function fill(p: Price | null) {
    editing = p;
    name = p?.name ?? '';
    unit = p?.unit ?? '';
    price = p ? String(p.price) : '';
  }
  async function write() {
    await site.call('price.save', { id: editing?.id, name: name.trim(), unit: unit.trim(), price: parsePrice(price) });
    fill(null);
    toast(t('Saved.'));
  }
  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!name.trim() || !price.trim()) return;
    if (!editing) return void write().catch(fail);
    ask = {
      title: t('Change this price?'),
      lines: [`${editing.name} → ${name.trim()}`, `${each(editing)} → ${each({ price: parsePrice(price), unit: unit.trim() })}`],
      risk: t('Quotes already saved keep their prices. New quotes use this one.'),
      ok: t('Change'),
      run: write,
    };
  }
  const remove = (p: Price) =>
    (ask = {
      title: t('Delete this item?'),
      lines: [p.name, each(p)],
      risk: t('It leaves your price list. Quotes already saved keep it.'),
      ok: t('Delete item'),
      danger: true,
      run: async () => {
        await site.call('price.delete', { id: p.id });
        if (editing?.id === p.id) fill(null);
      },
    });

</script>

  <section class="vn-section">
    <div class="vn-section__head"><h2>{t('Price list')}</h2></div>
    <form class="vn-card add" onsubmit={submit}>
      <div class="vn-field grow">
        <label for="price-name">{t('Item name')}</label>
        <input id="price-name" class="vn-input" bind:value={name} maxlength="100" />
      </div>
      <div class="vn-field unit">
        <label for="price-unit">{t('Unit')}</label>
        <input placeholder={t('Optional')} id="price-unit" class="vn-input" bind:value={unit} maxlength="20" />
      </div>
      <div class="vn-field price">
        <label for="price-value">{t('Unit price')}</label>
        <input id="price-value" class="vn-input" bind:value={price} inputmode="numeric" maxlength="20" />
        {#if price}<span class="vn-field__help">{money(parsePrice(price), currentLanguage())}</span>{/if}
      </div>
      <div class="add__actions">
        <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" disabled={!name.trim() || !price.trim()}>{editing ? t('Save changes') : t('Add item')}</button>
        {#if editing}<button class="vn-btn vn-btn--ghost vn-btn--lg" type="button" onclick={() => fill(null)}>{t('Cancel')}</button>{/if}
      </div>
    </form>
    {#if !site.data.prices.length}
      <p class="muted">{t('No items yet.')}</p>
    {:else}
      <div class="vn-card">
      <table>
        <thead><tr><th>{t('Item')}</th><th>{t('Unit')}</th><th class="n">{t('Unit price')}</th><th></th></tr></thead>
        <tbody>
          {#each site.data.prices as p (p.id)}
            <tr>
              <td>{p.name}</td>
              <td>{p.unit ?? ''}</td>
              <td class="n">{money(p.price, currentLanguage())}</td>
              <td class="n">
                <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={() => fill(p)}>{t('Edit')}</button>
                <button class="vn-btn vn-btn--ghost vn-btn--sm" onclick={() => remove(p)}>{t('Delete')}</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
      </div>
    {/if}
  </section>

<Confirm {ask} onclose={() => (ask = null)} />

<style>
  .add { display: flex; flex-direction: row; flex-wrap: wrap; gap: var(--space-3); align-items: flex-start; }
  .grow { flex: 1 1 220px; }
  .unit { flex: 0 1 120px; }
  .price { flex: 0 1 180px; }
  .add__actions { display: flex; gap: var(--space-2); margin-top: 26px; }
  .muted { margin: 0; color: var(--ink-muted); }
  table { width: 100%; border-collapse: collapse; font-size: 14px; }
  th, td { text-align: left; padding: var(--space-2); border-bottom: 1px solid var(--line-100); overflow-wrap: anywhere; }
  th { font-size: 12px; color: var(--ink-subtle); }
  .n { text-align: right; white-space: nowrap; }
</style>
