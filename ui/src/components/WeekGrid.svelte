<script lang="ts">
  // A week of hours painted on or off, the grid of the recording schedule
  // (lib/schedule.ts) with two colours: used for the hours an alert rule
  // may send. value is 168 cells of 'c' (on) or '-' (off).
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { cellAt, dayNames, DAYS, HOURS, paint, type Cell } from '../lib/schedule.ts';

  interface Props {
    value: string;
    label: string;
    onLabel: string;
    offLabel: string;
    onchange: (v: string) => void;
  }
  let { value, label, onLabel, offLabel, onchange }: Props = $props();

  let brush = $state<Cell>('c');
  const days = $derived(dayNames(currentLanguage()));
  const hh = (h: number) => String(h).padStart(2, '0');
  const word = (c: Cell) => (c === 'c' ? onLabel : offLabel);

  let anchor = $state<{ day: number; hour: number; base: string } | null>(null);
  function down(e: PointerEvent, day: number, hour: number) {
    if (e.button !== 0) return;
    e.preventDefault();
    anchor = { day, hour, base: value };
    onchange(paint(value, anchor, anchor, brush));
  }
  function move(e: PointerEvent) {
    if (!anchor) return;
    const el = document.elementFromPoint(e.clientX, e.clientY) as HTMLElement | null;
    const day = Number(el?.dataset.day);
    const hour = Number(el?.dataset.hour);
    if (el?.dataset.day === undefined || !Number.isInteger(day) || !Number.isInteger(hour)) return;
    onchange(paint(anchor.base, anchor, { day, hour }, brush));
  }
  function key(e: KeyboardEvent, day: number, hour: number) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onchange(paint(value, { day, hour }, { day, hour }, brush));
    }
  }
</script>

<svelte:window onpointerup={() => (anchor = null)} onpointercancel={() => (anchor = null)} />

<div class="app-week">
  <div class="app-week__tools">
    <span class="app-week__label" id="wk-paint">{t('Paint')}</span>
    <div class="vn-seg" role="group" aria-labelledby="wk-paint">
      {#each ['c', '-'] as const as c (c)}
        <button type="button" aria-pressed={brush === c} onclick={() => (brush = c)}><i class="app-week__key app-week__key--{c === '-' ? 'off' : 'on'}"></i>{word(c)}</button>
      {/each}
    </div>
  </div>
  <div class="app-week__grid" role="grid" tabindex="-1" aria-label={label} style:--hours={HOURS} onpointermove={move}>
    <div class="app-week__row" role="row">
      <span role="columnheader"></span>
      {#each Array(HOURS) as _, h (h)}<span role="columnheader" class="app-week__hour">{h % 3 === 0 ? hh(h) : ''}</span>{/each}
    </div>
    {#each Array(DAYS) as _, d (d)}
      <div class="app-week__row" role="row">
        <span role="rowheader" class="app-week__day">{days[d]}</span>
        {#each Array(HOURS) as _, h (h)}
          {@const c = cellAt(value, d, h)}
          <button
            type="button"
            role="gridcell"
            class="app-week__cell app-week__cell--{c === '-' ? 'off' : 'on'}"
            aria-label={`${days[d]} ${hh(h)}:00–${hh(h + 1)}:00, ${word(c)}`}
            data-day={d}
            data-hour={h}
            onpointerdown={(e) => down(e, d, h)}
            onkeydown={(e) => key(e, d, h)}
          ></button>
        {/each}
      </div>
    {/each}
  </div>
</div>

<style>
  .app-week { display: flex; flex-direction: column; gap: var(--space-2); }
  .app-week__tools { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
  .app-week__tools .vn-seg button { display: inline-flex; align-items: center; gap: 6px; }
  .app-week__label { font-size: 13px; color: var(--ink-muted); }
  .app-week__grid { display: flex; flex-direction: column; gap: 2px; user-select: none; touch-action: none; }
  .app-week__row { display: grid; grid-template-columns: 44px repeat(var(--hours), minmax(0, 1fr)); gap: 2px; }
  .app-week__day { font-size: 12px; color: var(--ink-muted); align-self: center; }
  .app-week__hour { font: 11px var(--font-mono); color: var(--ink-subtle); white-space: nowrap; }
  .app-week__cell { height: 18px; padding: 0; border: 0; border-radius: 3px; cursor: pointer; background: var(--bg-200); }
  .app-week__cell:focus-visible { outline: 2px solid var(--focus); outline-offset: 1px; }
  .app-week__cell--on, .app-week__key--on { background: var(--brand); opacity: .8; }
  .app-week__key { display: inline-block; width: 10px; height: 10px; border-radius: 2px; }
  .app-week__key--off { background: var(--bg-300); border: 1px solid var(--line-200); }
</style>
