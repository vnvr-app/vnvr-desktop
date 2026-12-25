<script lang="ts" module>
  import type { SortValue } from '../lib/dashboard.ts';
  export interface Column<T> {
    id: string;
    label: () => string;
    /** What the column is ordered by. */
    sort: (row: T) => SortValue;
    /** What the cell says (default: the sort value). */
    text?: (row: T) => string;
    num?: boolean;
    /** A picture shown instead of words ('' : none). */
    img?: (row: T) => string;
  }
</script>

<script lang="ts" generics="T">
  // A table ordered by clicking a heading; long lists open a step at a time.
  // Nothing is cut short: cells wrap, and a narrow window scrolls sideways.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { sortRows } from '../lib/dashboard.ts';
  import ArrowUp from '@lucide/svelte/icons/arrow-up';
  import ArrowDown from '@lucide/svelte/icons/arrow-down';
  import Play from '@lucide/svelte/icons/play';

  interface Props {
    label: string;
    rows: T[];
    columns: Column<T>[];
    rowKey: (row: T) => string | number;
    /** The column it starts ordered by, newest or largest first. */
    by: string;
    empty: string;
    /** Opens a row's recording; a row it refuses has no button. */
    onopen?: (row: T) => void;
    canOpen?: (row: T) => boolean;
  }
  let { label, rows, columns, rowKey, by, empty, onopen, canOpen = () => true }: Props = $props();

  const STEP = 8;
  let picked = $state<{ id: string; desc: boolean } | null>(null);
  let shown = $state(STEP);
  const order = $derived(picked ?? { id: by, desc: true });
  const column = $derived(columns.find((c) => c.id === order.id) ?? columns[0]);
  const sorted = $derived(sortRows(rows, column.sort, order.desc, currentLanguage()));

  function pick(c: Column<T>) {
    picked = { id: c.id, desc: order.id === c.id ? !order.desc : !!c.num };
  }
</script>

{#if !rows.length}
  <p class="dt-empty">{empty}</p>
{:else}
  <div class="dt-scroll">
    <table class="dt" aria-label={label}>
      <thead>
        <tr>
          {#each columns as c (c.id)}
            <th class:dt-num={c.num} aria-sort={order.id === c.id ? (order.desc ? 'descending' : 'ascending') : 'none'}>
              <button onclick={() => pick(c)}>{c.label()}{#if order.id === c.id}{#if order.desc}<ArrowDown size={12} />{:else}<ArrowUp size={12} />{/if}{/if}</button>
            </th>
          {/each}
          {#if onopen}<th><span class="app-visually-hidden">{t('Play')}</span></th>{/if}
        </tr>
      </thead>
      <tbody>
        {#each sorted.slice(0, shown) as r (rowKey(r))}
          <tr>
            {#each columns as c (c.id)}<td class:dt-num={c.num}>{#if c.img}{@const src = c.img(r)}{#if src}<img data-zoom class="dt-img" {src} alt={c.label()} />{/if}{:else}{c.text ? c.text(r) : c.sort(r)}{/if}</td>{/each}
            {#if onopen}
              <td class="dt-act">{#if canOpen(r)}<button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Open this camera in Playback')} aria-label={t('Open this camera in Playback')} onclick={() => onopen(r)}><Play /></button>{/if}</td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  {#if sorted.length > shown}
    <button class="vn-btn vn-btn--ghost vn-btn--sm dt-more" onclick={() => (shown += STEP * 4)}>{t('Show more ({n} left)', { n: sorted.length - shown })}</button>
  {/if}
{/if}

<style>
  .dt-scroll { overflow-x: auto; }
  .dt { width: 100%; border-collapse: collapse; font-size: 13px; font-variant-numeric: tabular-nums; }
  .dt th, .dt td { text-align: left; padding: 6px var(--space-3) 6px 0; border-bottom: 1px solid var(--line-100); vertical-align: middle; }
  .dt th { font-size: 12px; font-weight: 600; color: var(--ink-muted); }
  .dt th button { display: inline-flex; align-items: center; gap: 4px; padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: inherit; cursor: pointer; }
  .dt th button:hover { color: var(--ink); }
  .dt .dt-num { text-align: right; }
  .dt .dt-act { width: 1%; padding-right: 0; text-align: right; }
  .dt tbody tr:hover { background: var(--bg-200); }
  .dt-img { display: block; width: 96px; aspect-ratio: 4 / 3; object-fit: contain; background: var(--bg-200); border-radius: var(--radius-sm, 4px); }
  .dt-empty { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .dt-more { align-self: flex-start; }
</style>
