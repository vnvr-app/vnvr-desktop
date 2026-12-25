<script lang="ts">
  // The installer's own notes on device models. Nothing comes with the app or is downloaded.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { errorText } from '../../../lib/errors.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import type { ModelNote } from '../../../lib/installer-shared/records/types.ts';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Dialog from '../../Dialog.svelte';
  import { formatNumber, parseNumber } from './number.ts';

  const EMPTY = { name: '', brand: '', resolutionMp: '', hfovDeg: '', watts: '', note: '' };
  let id = $state<string | undefined>(undefined);
  let form = $state({ ...EMPTY });
  let asking = $state<'change' | 'delete' | null>(null);
  let busy = $state(false);
  const models = $derived(site.data.models);
  const editing = $derived(models.find((m) => m.id === id));

  const shown = (n: number | undefined) => (n ? formatNumber(n, Number.isInteger(n) ? 0 : 1) : '');
  const specs = (m: ModelNote) =>
    [m.brand, m.resolutionMp ? `${shown(m.resolutionMp)} MP` : '', m.hfovDeg ? `${shown(m.hfovDeg)}°` : '', m.watts ? `${shown(m.watts)} W` : ''].filter(Boolean).join(' · ');

  function fill(m?: ModelNote) {
    id = m?.id;
    form = m
      ? { name: m.name, brand: m.brand ?? '', resolutionMp: shown(m.resolutionMp), hfovDeg: shown(m.hfovDeg), watts: shown(m.watts), note: m.note ?? '' }
      : { ...EMPTY };
  }

  async function run(job: () => Promise<unknown>) {
    busy = true;
    try {
      await job();
      asking = null;
      fill();
    } catch (e) {
      toast(errorText(e), { kind: 'danger' });
    } finally {
      busy = false;
    }
  }
  const write = () =>
    run(async () => {
      await site.call('model.save', {
        id: editing?.id, name: form.name.trim(), brand: form.brand.trim(), resolutionMp: parseNumber(form.resolutionMp),
        hfovDeg: parseNumber(form.hfovDeg), watts: parseNumber(form.watts), note: form.note.trim(),
      });
      toast(t('Saved.'));
    });
  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (busy || !form.name.trim()) return;
    if (editing) asking = 'change';
    else void write();
  }
  const remove = () => run(() => site.call('model.delete', { id: editing!.id }));
</script>

<div class="vn-card">
  <h2 class="vn-card__title">{t('Model notes')}</h2>
  <p class="muted">{t('Figures you wrote down for device models')}</p>
  <div class="columns">
    <form onsubmit={submit}>
      <h3 class="vn-text-heading">{editing ? t('Change model') : t('Add model')}</h3>
      <label class="vn-field"><span class="vn-text-label">{t('Model name')}</span><input class="vn-input" maxlength="100" bind:value={form.name} /></label>
      <label class="vn-field"><span class="vn-text-label">{t('Brand')}</span><input placeholder={t('Optional')} class="vn-input" maxlength="100" bind:value={form.brand} /></label>
      <label class="vn-field"><span class="vn-text-label">{t('Resolution in MP')}</span><input placeholder={t('Optional')} class="vn-input" inputmode="decimal" bind:value={form.resolutionMp} /></label>
      <label class="vn-field"><span class="vn-text-label">{t('Horizontal view angle in degrees')}</span><input placeholder={t('Optional')} class="vn-input" inputmode="decimal" bind:value={form.hfovDeg} /></label>
      <label class="vn-field"><span class="vn-text-label">{t('Power in watts')}</span><input placeholder={t('Optional')} class="vn-input" inputmode="decimal" bind:value={form.watts} /></label>
      <label class="vn-field"><span class="vn-text-label">{t('Note')}</span><input placeholder={t('Optional')} class="vn-input" maxlength="500" bind:value={form.note} /></label>
      <div class="buttons">
        <button type="submit" class="vn-btn vn-btn--primary" disabled={busy || !form.name.trim()}>{editing ? t('Save changes') : t('Add model')}</button>
        {#if editing}
          <button type="button" class="vn-btn" onclick={() => fill()}>{t('Cancel')}</button>
          <button type="button" class="vn-btn vn-btn--danger" onclick={() => (asking = 'delete')}><Trash2 />{t('Delete model')}</button>
        {/if}
      </div>
    </form>
    <div class="list">
      <h3 class="vn-text-heading">{t('Your models')}</h3>
      {#if !models.length}<p class="muted">{t('No models yet.')}</p>{/if}
      <div>
        {#each models as m (m.id)}
          <div class="vn-row">
            <div class="vn-row__main">
              <b>{m.name}</b>
              {#if specs(m)}<span>{specs(m)}</span>{/if}
              {#if m.note}<span>{m.note}</span>{/if}
            </div>
            <button type="button" class="vn-btn vn-btn--soft vn-btn--sm" aria-label={t('Change {name}', { name: m.name })} onclick={() => fill(m)}>{t('Change')}</button>
          </div>
        {/each}
      </div>
    </div>
  </div>
</div>

<Dialog open={asking !== null && !!editing} size="sm" onclose={() => (asking = null)}
  title={asking === 'delete' ? t('Delete this model?') : t('Change this model?')}>
  {#if asking === 'delete'}
    <p>{editing?.name}</p>
    <p>{t('It is deleted from your notes and cannot be brought back.')}</p>
  {:else}
    <p>{editing?.name} → {form.name.trim()}</p>
    <p>{t('The old figures are replaced.')}</p>
  {/if}
  {#snippet footer()}
    <button type="button" class="vn-btn" onclick={() => (asking = null)}>{t('Cancel')}</button>
    {#if asking === 'delete'}
      <button type="button" class="vn-btn vn-btn--danger" disabled={busy} onclick={remove}>{t('Delete model')}</button>
    {:else}
      <button type="button" class="vn-btn vn-btn--primary" disabled={busy} onclick={write}>{t('Change')}</button>
    {/if}
  {/snippet}
</Dialog>

<style>
  h2, h3, p { margin: 0; }
  .muted { font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .columns { display: flex; flex-wrap: wrap; align-items: flex-start; gap: var(--space-6); }
  form, .list { flex: 1 1 300px; min-width: 0; display: flex; flex-direction: column; gap: var(--space-3); }
  .buttons { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .vn-row__main { overflow-wrap: anywhere; }
</style>
