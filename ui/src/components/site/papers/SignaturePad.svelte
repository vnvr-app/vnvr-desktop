<script lang="ts">
  // A white box to sign in with the mouse (or a pen or finger).
  import { t } from '../../../lib/i18n.svelte.ts';
  import { SIGN_H, SIGN_W, strokePath, type Signature } from '../../../lib/installer-shared/papers/model.ts';
  import { MAX_POINTS, MAX_STROKES, signPoint } from '../../../lib/site/papers.ts';

  let { label, value, onchange }: { label: string; value: Signature; onchange: (v: Signature) => void } = $props();
  let points: [number, number][] | null = null;

  function at(e: PointerEvent): [number, number] {
    const r = (e.currentTarget as SVGElement).getBoundingClientRect();
    return signPoint(e.clientX - r.left, e.clientY - r.top, r.width, r.height);
  }
  function down(e: PointerEvent) {
    if (e.button !== 0 || value.length >= MAX_STROKES) return;
    e.preventDefault();
    (e.currentTarget as SVGElement).setPointerCapture(e.pointerId);
    points = [at(e)];
    onchange([...value, strokePath(points)]);
  }
  function move(e: PointerEvent) {
    if (!points || points.length >= MAX_POINTS) return;
    points.push(at(e));
    onchange([...value.slice(0, -1), strokePath(points)]);
  }
  const up = () => (points = null);
</script>

<div class="sign">
  <div class="sign__head">
    <span class="vn-field__label">{label}</span>
    <button type="button" class="vn-btn vn-btn--ghost vn-btn--sm" disabled={!value.length} onclick={() => onchange([])}>{t('Clear')}</button>
  </div>
  <svg viewBox="0 0 {SIGN_W} {SIGN_H}" role="img" aria-label={label} onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up}>
    {#each value as d, i (i)}<path {d} />{/each}
  </svg>
  <span class="vn-field__help">{t('Sign inside the white box: hold the mouse button and draw.')}</span>
</div>

<style>
  .sign { display: flex; flex-direction: column; gap: 6px; max-width: 420px; }
  .sign__head { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); }
  svg { width: 100%; aspect-ratio: 2 / 1; background: #fff; border: 1px solid var(--line-200); border-radius: var(--radius-md); touch-action: none; cursor: crosshair; }
  path { fill: none; stroke: #000; stroke-width: 4; stroke-linecap: round; stroke-linejoin: round; }
</style>
