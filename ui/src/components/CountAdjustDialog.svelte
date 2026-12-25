<script lang="ts">
  // Today's in/out numbers of one camera, corrected by hand or started again
  // from zero (ai.counts.adjust). Only the numbers change: the objects and
  // their pictures stay, and the correction can be taken back.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { adjusted, sumClasses, VEHICLES } from '../lib/counting.ts';
  import type { CountGroup } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    deviceId: string;
    channel: number;
    name: string;
  }
  let { deviceId, channel, name }: Props = $props();

  type Numbers = { in: number; out: number };
  type Rows = Partial<Record<CountGroup, Numbers>>;

  let now = $state.raw<Rows | null>(null);
  let draft = $state<Rows>({});
  let corrected = $state(false);
  /** What the confirmation asks about. */
  let asking = $state<'save' | 'clear' | null>(null);
  let busy = $state(false);
  let error = $state('');

  const midnight = () => {
    const d = new Date();
    d.setHours(0, 0, 0, 0);
    return d.toISOString();
  };
  const copy = (r: Rows): Rows => Object.fromEntries(Object.entries(r).map(([g, n]) => [g, { ...n }]));

  async function load() {
    if (!app.core) return;
    try {
      const r = await app.core.aiStats({ channels: [{ deviceId, channel }], from: midnight(), to: new Date().toISOString(), utcOffsetMin: -new Date().getTimezoneOffset() });
      const v = adjusted(sumClasses(r.totals, VEHICLES.classes), r.adjust?.vehicle);
      const p = adjusted(sumClasses(r.totals, ['person']), r.adjust?.person);
      const rows: Rows = { vehicle: { in: v.in, out: v.out } };
      if (p.in || p.out || r.adjust?.person) rows.person = { in: p.in, out: p.out };
      now = rows;
      draft = copy(rows);
      corrected = !!r.adjust;
    } catch (e) {
      error = errorText(e);
    }
  }
  void load();

  const groups = $derived(Object.keys(now ?? {}) as CountGroup[]);
  const label = (g: CountGroup) => (g === 'vehicle' ? t('Vehicles') : t('People'));
  const valid = (n: unknown) => typeof n === 'number' && Number.isInteger(n) && n >= 0 && n <= 1_000_000;
  const ok = $derived(groups.every((g) => valid(draft[g]?.in) && valid(draft[g]?.out)));
  const changed = $derived(groups.filter((g) => draft[g]?.in !== now?.[g]?.in || draft[g]?.out !== now?.[g]?.out));

  function zero() {
    draft = Object.fromEntries(groups.map((g) => [g, { in: 0, out: 0 }]));
    asking = 'save';
  }
  function back() {
    asking = null;
    draft = copy(now ?? {});
  }

  const close = () => (app.countAdjust = null);

  async function apply() {
    if (!app.core || !asking) return;
    busy = true;
    error = '';
    try {
      const change = asking === 'clear' ? { clear: true } : Object.fromEntries(changed.map((g) => [g, { in: draft[g]!.in, out: draft[g]!.out }]));
      await app.core.adjustCounts({ deviceId, channel, from: midnight(), ...change });
      app.countsVersion++;
      close();
    } catch (e) {
      error = errorText(e);
      asking = null;
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open size="sm" title={t('Correct the count')} onclose={close}>
  <div class="ca">
    <p class="ca-cam">{name} · {t('Today')}</p>
    {#if now && asking}
      <div class="vn-banner vn-banner--warn" role="alert">
        <TriangleAlert />
        <div>
          {#if asking === 'clear'}
            <b>{t("Take back today's corrections?")}</b>
            <p>{t('The numbers go back to what VNVR counted today.')}</p>
          {:else}
            <b>{t("Change today's numbers?")}</b>
            {#each changed as g (g)}
              <p>{t('{what}: in {in} → {newIn}, out {out} → {newOut}', { what: label(g), in: now[g]!.in, newIn: draft[g]!.in, out: now[g]!.out, newOut: draft[g]!.out })}</p>
            {/each}
            <p>{t('Only the numbers shown change. The log and pictures are kept, new passes are added on top, and you can take this back today.')}</p>
          {/if}
        </div>
      </div>
    {:else if now}
      {#each groups as g (g)}
        {#if draft[g]}
          <fieldset>
            <legend>{label(g)}</legend>
            <label>{t('In')}<input class="vn-input" type="number" min="0" step="1" bind:value={draft[g].in} /></label>
            <label>{t('Out')}<input class="vn-input" type="number" min="0" step="1" bind:value={draft[g].out} /></label>
          </fieldset>
        {/if}
      {/each}
    {/if}
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  </div>
  {#snippet footer()}
    {#if asking}
      <button class="vn-btn" onclick={back}>{t('Back')}</button>
      <button class="vn-btn vn-btn--primary" disabled={busy} onclick={apply}>{t('Confirm')}</button>
    {:else}
      {#if corrected}<button class="vn-btn vn-btn--ghost" onclick={() => (asking = 'clear')}>{t('Undo corrections')}</button>{/if}
      <button class="vn-btn" disabled={!now} onclick={zero}>{t('Set to 0')}</button>
      <button class="vn-btn vn-btn--primary" disabled={!ok || !changed.length} onclick={() => (asking = 'save')}>{t('Save')}</button>
    {/if}
  {/snippet}
</Dialog>

<style>
  .ca { display: flex; flex-direction: column; gap: var(--space-3); }
  .ca p { margin: 0; }
  .ca-cam { color: var(--color-text-muted); }
  fieldset { display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-3); border: 0; margin: 0; padding: 0; }
  legend { font-weight: 600; margin-bottom: var(--space-1); }
  label { display: flex; flex-direction: column; gap: 4px; }
</style>
