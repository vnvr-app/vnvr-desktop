<script lang="ts">
  // Colour filter for search panels: one chip per
  // colour name with its swatch; any number may be on. Nothing on means any
  // colour. Pair two of these for people: "upper" and "lower" clothes.
  import { t } from '../lib/i18n.svelte.ts';
  import { SWATCHES, colorLabel } from '../lib/colors.ts';
  import { COLOR_NAMES, type ColorName } from '../core/types.ts';

  interface Props {
    /** The colours on. */
    selected?: ColorName[];
    /** Shown before the chips, e.g. "Top" or "Vehicle colour". */
    label?: string;
    disabled?: boolean;
    onchange?: (selected: ColorName[]) => void;
  }
  let { selected = $bindable([]), label = '', disabled = false, onchange }: Props = $props();

  function toggle(c: ColorName) {
    selected = selected.includes(c) ? selected.filter((x) => x !== c) : COLOR_NAMES.filter((x) => x === c || selected.includes(x));
    onchange?.(selected);
  }

  function clear() {
    selected = [];
    onchange?.(selected);
  }
</script>

<div class="app-colors" role="group" aria-label={label || t('Colour')}>
  {#if label}<span class="app-colors__label">{label}</span>{/if}
  {#each COLOR_NAMES as c (c)}
    <button
      type="button"
      class="app-colors__chip"
      class:app-colors__chip--on={selected.includes(c)}
      aria-pressed={selected.includes(c)}
      title={colorLabel(c)}
      {disabled}
      onclick={() => toggle(c)}
    >
      <span class="app-colors__swatch" style:background={SWATCHES[c]}></span>{colorLabel(c)}
    </button>
  {/each}
  {#if selected.length}
    <button type="button" class="app-colors__clear" {disabled} onclick={clear}>{t('Any colour')}</button>
  {/if}
</div>

<style>
  .app-colors { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .app-colors__label { font-size: 13px; color: var(--ink-muted); margin-right: 2px; }
  .app-colors__chip { display: inline-flex; align-items: center; gap: 6px; padding: 3px 10px 3px 6px; border: 1px solid var(--line-100); border-radius: 999px; background: none; color: inherit; font: inherit; font-size: 13px; cursor: pointer; }
  .app-colors__chip:hover:not(:disabled) { border-color: var(--ink-subtle); }
  .app-colors__chip--on { border-color: var(--brand); color: var(--brand); }
  .app-colors__chip:disabled { opacity: 0.5; cursor: default; }
  .app-colors__swatch { width: 12px; height: 12px; border-radius: 50%; box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.2); }
  .app-colors__clear { padding: 3px 8px; border: none; background: none; color: var(--ink-muted); font: inherit; font-size: 13px; text-decoration: underline; cursor: pointer; }
</style>
