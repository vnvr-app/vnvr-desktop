<script lang="ts">
  // CPU, RAM and GPU of the running app, at the foot of the left rail or in the top bar,
  // in the look picked in Settings. Press them for what is counted.
  import { isMac } from '../lib/zoom.svelte.ts';
  import { tick } from 'svelte';
  import { app } from '../lib/app.svelte.ts';
  import { t } from '../lib/i18n.svelte.ts';
  import { formatPercent, formatMemory, meters, readUsage, usageTotal, type Usage } from '../lib/usage.ts';
  import type { UsageStyle } from '../lib/usage-style.svelte.ts';
  import UsageMeters from './UsageMeters.svelte';

  import Cpu from '@lucide/svelte/icons/cpu';
  import Gpu from '@lucide/svelte/icons/gpu';
  import Settings from '@lucide/svelte/icons/settings';
  import MemoryStick from '@lucide/svelte/icons/memory-stick';

  let { look }: { look: Exclude<UsageStyle, 'off'> } = $props();

  const ICON = { CPU: Cpu, RAM: MemoryStick, GPU: Gpu };
  const EVERY_MS = 3000;
  let usage = $state<Usage | null>(null);
  let open = $state(false);
  let root = $state<HTMLElement>();

  $effect(() => {
    let busy = false;
    let stopped = false;
    async function sample() {
      // Nothing to measure for while the window is hidden.
      if (busy || document.hidden) return;
      busy = true;
      try {
        const u = await readUsage();
        if (!stopped) usage = u;
      } catch {
        if (!stopped) usage = null;
      }
      busy = false;
    }
    void sample();
    const id = setInterval(() => void sample(), EVERY_MS);
    return () => {
      stopped = true;
      clearInterval(id);
    };
  });

  /** Straight to the choice of looks, wherever it is on the Settings page. */
  async function change() {
    open = false;
    app.openSettings('general');
    await tick();
    document.getElementById('usage-label')?.scrollIntoView({ block: 'center' });
    document.querySelector<HTMLElement>('input[name="usage-style"]:checked')?.focus({ preventScroll: true });
  }

  const total = $derived(usage ? usageTotal(usage) : null);
  const gpu = $derived(total?.gpu ?? null);
  const title = $derived(gpu === null ? t('Processor and memory used by VNVR') : t('Processor, memory and graphics used by VNVR'));
  const bars = $derived(usage ? meters(usage) : []);
  const numbers = $derived(bars.map((m) => `${m.name} ${m.text}`).join(' · '));
  const parts = $derived(
    usage
      ? [
          { name: t('App window'), ...usage.app },
          { name: t('VNVR service'), ...usage.service },
          { name: t('Video and AI helpers'), ...usage.helpers },
        ]
      : [],
  );
</script>

<svelte:window
  onpointerdown={(e) => {
    if (open && !root?.contains(e.target as Node)) open = false;
  }}
  onkeydown={(e) => {
    if (open && e.key === 'Escape') open = false;
  }}
/>

{#if total}
  <div class="app-usage" class:app-usage--top={look === 'top'} bind:this={root}>
    <button class="app-usage__btn" aria-expanded={open} aria-label="{title}: {numbers}" title={numbers} onclick={() => (open = !open)}>
      <UsageMeters {look} {bars} />
    </button>
    {#if open}
      <div class="app-usage__panel" role="dialog" aria-label={title}>
        <b>{title}</b>
        <table>
          <thead><tr><th></th>{#each bars as m (m.name)}{@const Icon = ICON[m.name]}<th scope="col"><span class="app-usage__head"><Icon />{m.name}</span></th>{/each}</tr></thead>
          <tbody>
            {#each parts as p (p.name)}
              <tr><th scope="row">{p.name}</th><td>{formatPercent(p.cpu)}</td><td>{formatMemory(p.memory)}</td>{#if gpu !== null}<td>{formatPercent(p.gpu ?? 0)}</td>{/if}</tr>
            {/each}
          </tbody>
          <tfoot><tr><th scope="row">{t('Total')}</th><td>{formatPercent(total.cpu)}</td><td>{formatMemory(total.memory)}</td>{#if gpu !== null}<td>{formatPercent(gpu)}</td>{/if}</tr></tfoot>
        </table>
        <small>{t('CPU is the share of this whole computer. Other apps are not counted.')}</small>
        {#if gpu !== null}<small>{isMac ? t('GPU is the share of the graphics chip. AI on the Apple Neural Engine and video decoding are not in it.') : t('GPU is the share of the busiest part of the graphics card, such as 3D or video decoding.')}</small>{/if}
        <button class="vn-btn vn-btn--sm app-usage__change" onclick={() => void change()}><Settings />{t('Change the look or turn it off')}</button>
      </div>
    {/if}
  </div>
{/if}
