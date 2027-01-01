<script lang="ts">
  // The CPU, RAM and GPU readout in one of its looks (lib/usage-style.svelte.ts): in the
  // left rail, in the top bar, and as the samples in Settings.
  import { steps, type Meter } from '../lib/usage.ts';
  import type { UsageStyle } from '../lib/usage-style.svelte.ts';
  import Cpu from '@lucide/svelte/icons/cpu';
  import Gpu from '@lucide/svelte/icons/gpu';
  import MemoryStick from '@lucide/svelte/icons/memory-stick';

  let { look, bars }: { look: Exclude<UsageStyle, 'off'>; bars: Meter[] } = $props();
  const ICON = { CPU: Cpu, RAM: MemoryStick, GPU: Gpu };
</script>

<span class="um um--{look}">
  {#each bars as m (m.name)}
    {@const Icon = ICON[m.name]}
    <span class="um-stat um-stat--{m.tone || 'ok'}">
      {#if look === 'bars'}
        <b>{m.short}</b><small>{m.unit}</small><span class="um-meter"><i style:height="{steps(m.level) * 3}px"></i></span><Icon />
      {:else if look === 'mini'}
        <span class="um-pillar"><i style:height="{Math.max(12, m.level)}%"></i></span>
      {:else}
        <small>{m.name}</small><b>{m.short}<span class="um-unit">{m.unit}</span></b>
        {#if look === 'tracks'}<span class="um-track"><i style:width="{Math.max(4, m.level)}%"></i></span>{/if}
      {/if}
    </span>
  {/each}
</span>

<style>
  .um { display: flex; justify-content: center; color: var(--ink-muted); font-variant-numeric: tabular-nums; }
  .um-stat { --level: var(--brand); }
  .um-stat--warn { --level: var(--warn-dot); }
  .um-stat--danger { --level: var(--danger); }
  .um b { font-weight: 700; white-space: nowrap; color: var(--ink); }
  .um small { font-weight: 600; }
  .um i { position: absolute; background: var(--level); transition: height .4s ease-out, width .4s ease-out; }

  .um--bars .um-stat { width: 17px; display: flex; flex-direction: column; align-items: center; }
  /* No graphics card to measure: two meters, a little further apart. */
  .um--bars .um-stat:nth-last-child(2):first-child { margin-right: 6px; }
  .um--bars b { font-size: 10px; line-height: 11px; letter-spacing: -.04em; }
  .um--bars small { font-size: 8px; line-height: 9px; margin-bottom: 3px; }
  .um--bars :global(svg) { width: 12px; height: 12px; margin-top: 4px; }
  .um-meter { position: relative; width: 8px; height: 23px; border-radius: 1px; overflow: hidden; background: color-mix(in srgb, var(--ink-subtle) 30%, transparent); -webkit-mask: repeating-linear-gradient(to top, #000 0 2px, transparent 2px 3px); mask: repeating-linear-gradient(to top, #000 0 2px, transparent 2px 3px); }
  .um-meter i { left: 0; right: 0; bottom: 0; }

  .um--lines, .um--tracks { flex-direction: column; width: 48px; margin: 0 auto; padding: 2px 0; }
  .um--lines { gap: 4px; }
  .um--tracks { gap: 6px; }
  .um--lines .um-stat, .um--tracks .um-stat { display: grid; grid-template-columns: auto auto; align-items: baseline; justify-content: space-between; }
  .um--lines small, .um--tracks small { font-size: 8px; line-height: 12px; letter-spacing: -.02em; }
  .um--lines .um-unit, .um--tracks .um-unit { font-size: 7.5px; letter-spacing: -.02em; }
  .um--lines b, .um--tracks b { font-size: 9.5px; line-height: 12px; letter-spacing: -.04em; }
  .um-track { position: relative; grid-column: 1 / -1; height: 3px; margin-top: 1px; border-radius: 2px; overflow: hidden; background: color-mix(in srgb, var(--ink-subtle) 30%, transparent); }
  .um-track i { left: 0; top: 0; bottom: 0; border-radius: 2px; }

  .um--mini { gap: 5px; }
  .um-pillar { position: relative; display: block; width: 6px; height: 20px; border-radius: 3px; overflow: hidden; background: color-mix(in srgb, var(--ink-subtle) 30%, transparent); }
  .um-pillar i { left: 0; right: 0; bottom: 0; border-radius: 3px; }

  .um--top { gap: 12px; }
  .um--top .um-stat { display: inline-flex; align-items: baseline; gap: 4px; }
  .um--top small { font-size: 11px; line-height: 16px; }
  .um--top b { font-size: 12px; line-height: 16px; min-width: 26px; text-align: left; }

  /* Little is left for anything else: the numbers say so too where no bar does. */
  .um--lines .um-stat--warn b, .um--top .um-stat--warn b { color: var(--warn); }
  .um--lines .um-stat--danger b, .um--top .um-stat--danger b { color: var(--danger); }
  @media (prefers-reduced-motion: reduce) { .um i { transition: none; } }
</style>
