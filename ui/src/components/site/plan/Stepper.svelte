<script lang="ts">
  // A number changed with − and +, the arrow keys, or typed. The label wraps; it is never cut.
  import { t } from '../../../lib/i18n.svelte.ts';
  import Minus from '@lucide/svelte/icons/minus';
  import Plus from '@lucide/svelte/icons/plus';
  import { formatNumber } from './number.ts';

  let { label, value, onchange, step = 1, min = 0, max = 999, decimals = 0 }: {
    label: string; value: number; onchange: (v: number) => void; step?: number; min?: number; max?: number; decimals?: number;
  } = $props();

  const id = $props.id();
  /** What is being typed, kept as written ("2," on the way to "2,5"). */
  let typed = $state<string | null>(null);
  const limit = (v: number) => Math.min(max, Math.max(min, Number(v.toFixed(decimals))));
  function set(v: number) {
    typed = null;
    onchange(limit(v));
  }
  function input(s: string) {
    typed = s;
    const n = Number(s.replace(',', '.'));
    if (s.trim() && Number.isFinite(n)) onchange(limit(n));
  }
  function keydown(e: KeyboardEvent) {
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
    e.preventDefault();
    set(value + (e.key === 'ArrowUp' ? step : -step));
  }
</script>

<div class="stepper">
  <label for={id}>{label}</label>
  <button type="button" class="vn-btn vn-btn--icon" aria-label={t('Less: {name}', { name: label })} disabled={value <= min} onclick={() => set(value - step)}><Minus /></button>
  <input
    {id}
    class="vn-input vn-input--mono"
    inputmode={decimals ? 'decimal' : 'numeric'}
    value={typed ?? formatNumber(value, decimals).replace(/[.,]0+$/, '')}
    oninput={(e) => input(e.currentTarget.value)}
    onblur={() => (typed = null)}
    onfocus={(e) => e.currentTarget.select()}
    onkeydown={keydown}
  />
  <button type="button" class="vn-btn vn-btn--icon" aria-label={t('More: {name}', { name: label })} disabled={value >= max} onclick={() => set(value + step)}><Plus /></button>
</div>

<style>
  .stepper { display: flex; align-items: center; gap: var(--space-2); }
  label { flex: 1; min-width: 0; font-size: 14px; font-weight: 500; line-height: 20px; }
  .stepper input { width: 72px; text-align: center; flex: none; }
</style>
