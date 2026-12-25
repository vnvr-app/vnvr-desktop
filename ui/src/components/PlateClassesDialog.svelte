<script lang="ts">
  // Plate classes: what a plate's background colour means where the cameras
  // are (Vietnam: red military, blue state, white private, yellow service).
  // Nothing is built in: pick a country, write your own classes (a colour
  // and/or a text pattern each), or turn classes off. Saving asks first,
  // with exactly what will change.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { plateClassName, plateColorLabel, presetName } from '../lib/plates.ts';
  import { PLATE_COLORS, type AIPlateClassesResult, type PlateClass, type PlateColor, type PlateScheme } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import ArrowUp from '@lucide/svelte/icons/arrow-up';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    open: boolean;
    onclose: () => void;
    onsaved?: (r: AIPlateClassesResult) => void;
  }
  let { open, onclose, onsaved }: Props = $props();

  const SWATCH: Record<PlateColor, string> = { white: '#f4f4f0', yellow: '#f2c230', blue: '#1f4fa8', red: '#c0281f', green: '#2e8b45', black: '#151515' };

  let loaded = $state<AIPlateClassesResult | null>(null);
  let scheme = $state<PlateScheme>('off');
  let rows = $state<PlateClass[]>([]);
  let error = $state('');
  let busy = $state(false);
  let confirm = $state(false);

  $effect(() => {
    if (!open || !app.core) return;
    error = '';
    app.core.plateClasses().then(
      (r) => {
        loaded = r;
        scheme = r.scheme;
        rows = structuredClone(r.scheme === 'custom' ? (r.classes ?? []) : r.effective);
      },
      (e) => (error = errorText(e)),
    );
  });

  const presets = $derived(loaded?.presets ?? []);
  const preset = $derived(presets.find((p) => p.scheme === scheme));
  /** The classes that will apply after saving. */
  const after = $derived(scheme === 'custom' ? rows : (preset?.classes ?? []));

  function pick(s: PlateScheme) {
    scheme = s;
    // A custom list starts from what was shown, so a preset can be tweaked.
    // Preset names are English keys: a custom list keeps them in the user's language.
    if (s === 'custom') rows = $state.snapshot(rows.length ? rows : (presets[0]?.classes ?? [])).map((k) => ({ ...k, name: plateClassName(k.name) }));
    if (s !== 'custom') rows = $state.snapshot(presets.find((p) => p.scheme === s)?.classes ?? []);
  }

  const slug = (name: string, i: number) =>
    name.normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/gi, 'd').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 24) || `class-${i + 1}`;

  function addRow() {
    rows.push({ id: '', name: '', colors: [] });
  }
  /** The first type that fits wins: a type with a pattern goes above the colour-only ones. */
  function up(i: number) {
    if (i > 0) [rows[i - 1], rows[i]] = [rows[i], rows[i - 1]];
  }
  function toggle(k: PlateClass, c: PlateColor) {
    const cs = k.colors ?? [];
    k.colors = cs.includes(c) ? cs.filter((x) => x !== c) : [...cs, c];
  }

  /** A type that can never be shown: an earlier type takes every plate it would fit. */
  const shadowed = $derived.by(() => {
    if (scheme !== 'custom') return '';
    for (let i = 0; i < rows.length; i++) {
      const k = rows[i];
      const cs = k.colors?.length ? k.colors : PLATE_COLORS;
      const taken = (c: PlateColor) => rows.slice(0, i).some((e) => !e.pattern?.trim() && (!e.colors?.length || e.colors.includes(c)));
      // A pattern type loses the plates of any colour taken above it; a colour type only when all its colours are.
      const hidden = k.pattern?.trim() ? cs.some(taken) : cs.every(taken);
      if (k.name.trim() && hidden) return t('{name} is below a type that already takes some of its plates, so those are never named {name}: move it up.', { name: k.name });
    }
    return '';
  });

  const problem = $derived.by(() => {
    if (scheme !== 'custom') return '';
    if (rows.length > 16) return t('At most 16 classes.');
    for (const k of rows) {
      if (!k.name.trim()) return t('Every class needs a name.');
      if (!k.colors?.length && !k.pattern?.trim()) return t('{name}: pick a plate colour or write a pattern.', { name: k.name });
    }
    return '';
  });

  async function save() {
    if (!app.core) return;
    busy = true;
    error = '';
    try {
      const used = new Set<string>();
      const classes = rows.map((k, i) => {
        let id = k.id || slug(k.name, i);
        while (used.has(id)) id = `${id.slice(0, 21)}-${i + 1}`;
        used.add(id);
        return { id, name: k.name.trim(), ...(k.colors?.length ? { colors: k.colors } : {}), ...(k.pattern?.trim() ? { pattern: k.pattern.trim() } : {}) };
      });
      const r = await app.core.setPlateClasses(scheme === 'custom' ? { scheme, classes } : { scheme });
      confirm = false;
      onsaved?.(r);
      onclose();
    } catch (e) {
      error = errorText(e);
      confirm = false;
    } finally {
      busy = false;
    }
  }

  const describe = (k: PlateClass) =>
    [k.colors?.length ? k.colors.map((c) => plateColorLabel(c)).join(', ') : '', k.pattern ? t('pattern {p}', { p: k.pattern }) : ''].filter(Boolean).join(' · ');
</script>

<Dialog {open} title={t('Plate types')} {onclose}>
  <div class="app-pcl">
    <p class="app-pcl__lead">{t('In many countries the colour of a plate tells what kind of vehicle it is. Pick your country, or write your own types: each is a plate colour, a pattern of the plate number, or both. The first type that fits a plate is the one shown.')}</p>
    <div class="vn-seg" role="group" aria-label={t('Plate types')}>
      <button type="button" aria-pressed={scheme === 'off'} onclick={() => pick('off')}>{t('Off')}</button>
      {#each presets as p (p.scheme)}
        <button type="button" aria-pressed={scheme === p.scheme} onclick={() => pick(p.scheme)}>{presetName(p.name)}</button>
      {/each}
      <button type="button" aria-pressed={scheme === 'custom'} onclick={() => pick('custom')}>{t('Custom')}</button>
    </div>

    {#if scheme === 'off'}
      <p class="app-pcl__note">{t('Plates show their colour only. Use this where plate colours do not mean anything in particular.')}</p>
    {:else if scheme !== 'custom'}
      <ul class="app-pcl__list">
        {#each preset?.classes ?? [] as k (k.id)}
          <li class="app-pcl__row">
            {#each k.colors ?? [] as c (c)}<span class="app-pcl__sw" style:background={SWATCH[c]} aria-hidden="true"></span>{/each}
            <b>{plateClassName(k.name)}</b><span class="app-pcl__muted">{describe(k)}</span>
          </li>
        {/each}
      </ul>
      <p class="app-pcl__note">{t('To change a type or add one, choose Custom: it starts from this list.')}</p>
    {:else}
      <ul class="app-pcl__list">
        {#each rows as k, i (i)}
          <li class="app-pcl__edit">
            <input class="vn-input" bind:value={k.name} placeholder={t('Type name, e.g. Taxi')} maxlength="40" aria-label={t('Type name')} />
            <div class="app-pcl__colors" role="group" aria-label={t('Plate colours')}>
              {#each PLATE_COLORS as c (c)}
                <button type="button" class="app-pcl__chip" aria-pressed={k.colors?.includes(c) ?? false} title={plateColorLabel(c)} onclick={() => toggle(k, c)}>
                  <span class="app-pcl__sw" style:background={SWATCH[c]} aria-hidden="true"></span><span class="app-visually-hidden">{plateColorLabel(c)}</span>
                </button>
              {/each}
            </div>
            <input class="vn-input app-pcl__pat" bind:value={k.pattern} placeholder={t('Pattern, e.g. *NG*')} maxlength="16" aria-label={t('Plate number pattern')} />
            <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" disabled={i === 0} aria-label={t('Move {name} up', { name: k.name || i + 1 })} title={t('Move up: the first type that fits a plate is the one shown')} onclick={() => up(i)}><ArrowUp /></button>
            <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Remove type {name}', { name: k.name || i + 1 })} onclick={() => rows.splice(i, 1)}><Trash2 /></button>
          </li>
        {/each}
      </ul>
      <button type="button" class="vn-btn vn-btn--ghost app-pcl__add" disabled={rows.length >= 16} onclick={addRow}><Plus />{t('Add type')}</button>
      <p class="app-pcl__note">{t('In a pattern, ? is one character and * any number: *NG* finds plates with NG in them.')}</p>
    {/if}

    <p class="app-pcl__note">{t('Plate colours are read by the computer: at night in infrared every plate looks white, so its colour is unknown. Types apply to every search, also of plates read earlier.')}</p>
    {#if shadowed}<div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{shadowed}</div></div>{/if}
    {#if problem}<p class="app-pcl__err">{problem}</p>{/if}
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={onclose}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={!loaded || !!problem || busy} onclick={() => (confirm = true)}>{t('Save')}</button>
  {/snippet}
</Dialog>

<Dialog open={confirm} size="sm" title={t('Change plate types?')} onclose={() => (confirm = false)}>
  <div class="app-pcl">
    {#if after.length}
      <p>{t('Plate search will name plates by these types, on every camera, also for plates read earlier:')}</p>
      <ul class="app-pcl__list">
        {#each after as k, i (i)}<li class="app-pcl__row"><b>{plateClassName(k.name)}</b><span class="app-pcl__muted">{describe(k)}</span></li>{/each}
      </ul>
    {:else}
      <p>{t('Plate search will no longer name plate types; plates show their colour only.')}</p>
    {/if}
    <p class="app-pcl__note">{t('Nothing stored is deleted: you can change this again at any time. The change is written to the audit log.')}</p>
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (confirm = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void save()}>{t('Save plate types')}</button>
  {/snippet}
</Dialog>

<style>
  .app-pcl { display: flex; flex-direction: column; gap: var(--space-3); }
  .app-pcl__lead { margin: 0; }
  .app-pcl .vn-seg { align-self: flex-start; flex-wrap: wrap; }
  .app-pcl__note { margin: 0; font-size: 12px; color: var(--ink-muted); }
  .app-pcl__err { margin: 0; font-size: 13px; color: var(--danger, #c62828); }
  .app-pcl__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
  .app-pcl__row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .app-pcl__muted { color: var(--ink-muted); font-size: 13px; }
  .app-pcl__sw { display: inline-block; width: 18px; height: 12px; border-radius: 2px; border: 1px solid var(--line-200, #888); }
  .app-pcl__edit { display: grid; grid-template-columns: minmax(120px, 1fr) auto minmax(100px, 0.8fr) auto auto; gap: 8px; align-items: center; }
  .app-pcl__colors { display: flex; gap: 4px; }
  .app-pcl__chip { display: grid; place-items: center; width: 30px; height: 26px; padding: 0; border: 1px solid var(--line-100); border-radius: 6px; background: none; cursor: pointer; }
  .app-pcl__chip[aria-pressed='true'] { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); }
  .app-pcl__pat { font-family: var(--font-mono, ui-monospace, monospace); text-transform: uppercase; }
  .app-pcl__pat::placeholder { font-family: var(--font-sans, inherit); text-transform: none; }
  .app-pcl__add { align-self: flex-start; }
  @media (max-width: 640px) {
    .app-pcl__edit { grid-template-columns: 1fr auto auto; }
  }
</style>
