<script lang="ts" module>
  import type { Component } from 'svelte';
  export interface SubTab { id: string; label: () => string; badge?: () => string }
  export interface MenuTab extends SubTab { icon?: Component; subs?: SubTab[] }
</script>

<script lang="ts">
  // A page's menu with two levels: the open tab and the row under it share
  // one background, and the sub-items sit centred under that tab. A tab
  // without sub-items has no second row. Short of room, the icons go first;
  // if the tabs still need two lines, the row under them becomes a block of
  // its own. Nothing is ever cut short.
  import { subLeft } from '../lib/tabmenu.ts';

  interface Props {
    label: string;
    tabs: MenuTab[];
    value: string;
    /** The open sub-item of the open tab. */
    sub?: string;
    /** Tab n has the id "<prefix>-<id>" and controls panel. */
    prefix: string;
    panel: string;
    onselect: (id: string) => void;
    onsub?: (id: string) => void;
  }
  let { label, tabs, value, sub = '', prefix, panel, onselect, onsub }: Props = $props();

  const open = $derived(tabs.find((x) => x.id === value));
  const subs = $derived(open?.subs ?? []);

  let root = $state<HTMLElement>();
  let row = $state<HTMLElement>();
  let inner = $state<HTMLElement>();
  let left = $state(0);
  let split = $state(false);
  /** The open tab touches the band's left or right end: no inner corner there. */
  let atStart = $state(false);
  let atEnd = $state(false);
  let ready = $state(false);

  function place() {
    const tab = row?.querySelector<HTMLElement>('[aria-selected="true"]');
    if (!root || !row || !tab) return;
    const all = [...row.children] as HTMLElement[];
    // Short of room: first without icons and closer together, then two lines.
    const wraps = () => all.some((x) => x.offsetTop !== all[0].offsetTop);
    root.removeAttribute('data-compact');
    if (wraps()) root.setAttribute('data-compact', '');
    split = wraps();
    atStart = tab.offsetLeft < 10;
    atEnd = tab.offsetLeft + tab.offsetWidth > root.clientWidth - 10;
    if (inner) left = split ? subLeft(0, root.clientWidth, inner.offsetWidth, root.clientWidth) : subLeft(tab.offsetLeft, tab.offsetWidth, inner.offsetWidth, root.clientWidth);
  }
  $effect(() => {
    // Again whenever the words, badges, open tab or room change.
    void [value, sub, tabs.map((x) => `${x.label()}${x.badge?.() ?? ''}`).join(), subs.map((x) => `${x.label()}${x.badge?.() ?? ''}`).join()];
    place();
    const f = requestAnimationFrame(() => (ready = true)); // no sliding in at first
    return () => cancelAnimationFrame(f);
  });
  $effect(() => {
    const o = new ResizeObserver(place);
    for (const el of [root, row, inner]) if (el) o.observe(el);
    return () => o.disconnect();
  });

  function onKey(e: KeyboardEvent, list: SubTab[], at: string, go?: (id: string) => void) {
    const d = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0;
    if (!d) return;
    e.preventDefault();
    const box = e.currentTarget as HTMLElement;
    const i = (list.findIndex((x) => x.id === at) + d + list.length) % list.length;
    go?.(list[i].id);
    requestAnimationFrame(() => (box.children[i] as HTMLElement | undefined)?.focus());
  }
</script>

<div class="tm" class:tm--two={subs.length > 0} class:tm--split={split} class:tm--start={atStart} class:tm--end={atEnd} bind:this={root}>
  <div class="tm-row" role="tablist" aria-label={label} tabindex="-1" bind:this={row} onkeydown={(e) => onKey(e, tabs, value, onselect)}>
    {#each tabs as x (x.id)}
      <button id="{prefix}-{x.id}" class="tm-tab" role="tab" aria-selected={value === x.id} aria-controls={panel} tabindex={value === x.id ? 0 : -1} onclick={() => onselect(x.id)}>
        {#if x.icon}<x.icon />{/if}{x.label()}{#if x.badge?.()}<span class="tm-n">{x.badge()}</span>{/if}
      </button>
    {/each}
  </div>
  {#if subs.length}
    <div class="tm-band">
      <div class="tm-subs" class:tm-subs--slide={ready} role="tablist" aria-label={open?.label()} tabindex="-1" bind:this={inner} style:transform="translateX({left}px)" onkeydown={(e) => onKey(e, subs, sub, onsub)}>
        {#each subs as x (x.id)}
          <button class="tm-sub" role="tab" aria-selected={sub === x.id} aria-controls={panel} tabindex={sub === x.id ? 0 : -1} onclick={() => onsub?.(x.id)}>
            {x.label()}{#if x.badge?.()}<span class="tm-n">{x.badge()}</span>{/if}
          </button>
        {/each}
      </div>
    </div>
  {/if}
</div>

<style>
  .tm { --tm-bg: var(--brand-soft); --tm-r: 10px; position: relative; }
  .tm-row { position: relative; display: flex; flex-wrap: wrap; gap: 4px; outline: none; }
  .tm-tab { position: relative; display: inline-flex; align-items: center; gap: 7px; min-height: 42px; padding: 8px 16px; border: 0; border-radius: var(--tm-r); background: none; color: var(--ink-muted); font: inherit; font-size: 14px; font-weight: 600; line-height: 20px; white-space: nowrap; cursor: pointer; }
  .tm-tab :global(svg) { width: 16px; height: 16px; flex: none; }
  .tm-tab:hover { color: var(--ink); }
  .tm-tab:not([aria-selected='true']):hover { background: var(--bg-300); }
  .tm-tab[aria-selected='true'] { background: var(--tm-bg); color: var(--ink); }
  .tm-tab[aria-selected='true'] :global(svg) { color: var(--brand); }
  .tm-tab:focus-visible, .tm-sub:focus-visible { outline: 2px solid var(--focus); outline-offset: -2px; }

  :global(.tm[data-compact]) .tm-tab { padding: 8px 10px; gap: 5px; }
  :global(.tm[data-compact]) .tm-tab :global(svg) { display: none; }

  /* The open tab runs into the band below. */
  .tm--two:not(.tm--split) .tm-tab[aria-selected='true'] { border-radius: var(--tm-r) var(--tm-r) 0 0; }
  .tm--two:not(.tm--split) .tm-tab[aria-selected='true']::before,
  .tm--two:not(.tm--split) .tm-tab[aria-selected='true']::after { content: ''; position: absolute; bottom: 0; width: var(--tm-r); height: var(--tm-r); pointer-events: none; }
  .tm--two .tm-tab[aria-selected='true']::before { right: 100%; background: radial-gradient(circle at 0 0, transparent calc(var(--tm-r) - .5px), var(--tm-bg) var(--tm-r)); }
  .tm--two .tm-tab[aria-selected='true']::after { left: 100%; background: radial-gradient(circle at 100% 0, transparent calc(var(--tm-r) - .5px), var(--tm-bg) var(--tm-r)); }
  .tm--start .tm-tab[aria-selected='true']::before, .tm--end .tm-tab[aria-selected='true']::after { display: none; }

  .tm-band { background: var(--tm-bg); border-radius: var(--tm-r); padding: 7px 0; overflow: hidden; }
  .tm--start:not(.tm--split) .tm-band { border-top-left-radius: 0; }
  .tm--end:not(.tm--split) .tm-band { border-top-right-radius: 0; }
  .tm--split .tm-band { margin-top: 6px; }
  .tm-subs { display: inline-flex; flex-wrap: wrap; justify-content: center; gap: 4px; max-width: 100%; box-sizing: border-box; padding: 0 2px; outline: none; vertical-align: top; }
  .tm-subs--slide { transition: transform .18s ease; }
  .tm-sub { display: inline-flex; align-items: center; gap: 6px; min-height: 30px; padding: 4px 14px; border: 0; border-radius: var(--radius-full); background: none; color: var(--ink-muted); font: inherit; font-size: 13px; font-weight: 600; line-height: 18px; white-space: nowrap; cursor: pointer; }
  .tm-sub:hover { color: var(--ink); }
  .tm-sub[aria-selected='true'] { background: var(--bg-100); color: var(--brand); box-shadow: 0 1px 2px rgb(0 0 0 / .10); }
  .tm-n { min-width: 18px; padding: 0 5px; box-sizing: border-box; border-radius: 9px; background: var(--brand-fill); color: var(--on-brand-fill); font-size: 11px; font-weight: 700; line-height: 18px; text-align: center; }
  @media (prefers-reduced-motion: reduce) { .tm-subs--slide { transition: none; } }
</style>
