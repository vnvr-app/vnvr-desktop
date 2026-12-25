<script lang="ts">
  // Beside the drawing: the selected thing, the legend of the floor and the general note.
  import { t } from '../../../lib/i18n.svelte.ts';
  import {
    LENSES, LENS_ANGLE, MAX_RANGE, ROTATE_STEP, noteLetter, removeItem, updateCamera, type Selection,
  } from '../../../lib/installer-shared/plan/geometry.ts';
  import type { PlanCamera } from '../../../lib/installer-shared/plan/types.ts';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import RotateCw from '@lucide/svelte/icons/rotate-cw';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Stepper from './Stepper.svelte';
  import type { PlanSession } from './session.svelte.ts';

  let { session }: { session: PlanSession } = $props();

  const floor = $derived(session.floor!);
  const sel = $derived(session.sel);
  const fieldKey = $derived(sel ? `${session.floorIndex}-${sel.t}-${sel.i}` : '');
  const cam = $derived(sel?.t === 'cam' ? floor.cams[sel.i] : undefined);
  const note = $derived(sel?.t === 'note' ? floor.notes[sel.i] : undefined);
  const label = $derived(sel?.t === 'label' ? floor.labels[sel.i] : undefined);

  const set = (i: number, patch: Partial<PlanCamera>) => session.commit(session.withFloor(updateCamera(floor, i, patch)));
  function remove() {
    session.commit(session.withFloor(removeItem(floor, sel!)));
    session.sel = null;
  }
  function select(next: Selection) {
    session.setMode('pick');
    session.sel = next;
  }
</script>

{#snippet del(text: string)}
  <button type="button" class="vn-btn vn-btn--danger" onclick={remove}><Trash2 />{text}</button>
{/snippet}

{#if sel && cam}
  {@const i = sel.i}
  <div class="vn-card">
    <div class="vn-card__title">{t('Camera {n}', { n: i + 1 })}</div>
    <div class="buttons">
      <button type="button" class="vn-btn" onclick={() => set(i, { dir: cam.dir - ROTATE_STEP })}><RotateCcw />{t('Turn −{deg}°', { deg: ROTATE_STEP })}</button>
      <button type="button" class="vn-btn" onclick={() => set(i, { dir: cam.dir + ROTATE_STEP })}><RotateCw />{t('Turn +{deg}°', { deg: ROTATE_STEP })}</button>
    </div>
    <div class="vn-field">
      <span class="vn-text-label">{t('Lens')}</span>
      <div class="vn-seg" role="group" aria-label={t('Lens')}>
        {#each LENSES as lens (lens)}
          <button type="button" aria-pressed={cam.lens === lens} onclick={() => set(i, { lens })}>{lens} mm</button>
        {/each}
      </div>
    </div>
    <Stepper label={t('Drawn range (m)')} value={cam.range} min={1} max={MAX_RANGE} onchange={(range) => set(i, { range })} />
    <label class="vn-field">
      <span class="vn-text-label">{t('Note for this camera')}</span>
      <textarea class="vn-input" rows="3" value={cam.note} placeholder={t('Mounted 3 m high, cable through the ceiling…')}
        oninput={(e) => session.type(session.withFloor(updateCamera(floor, i, { note: e.currentTarget.value })), fieldKey)}></textarea>
    </label>
    {@render del(t('Delete camera'))}
  </div>
{:else if sel && note}
  {@const i = sel.i}
  <div class="vn-card">
    <div class="vn-card__title">{t('Note {letter}', { letter: noteLetter(i) })}</div>
    <label class="vn-field">
      <span class="vn-text-label">{t('Text')}</span>
      <textarea class="vn-input" rows="3" value={note.text} placeholder={t('Power socket here, brick wall…')}
        oninput={(e) => session.type(session.withFloor({ ...floor, notes: floor.notes.map((n, k) => (k === i ? { ...n, text: e.currentTarget.value } : n)) }), fieldKey)}></textarea>
    </label>
    {@render del(t('Delete note'))}
  </div>
{:else if sel && label}
  {@const i = sel.i}
  <div class="vn-card">
    <label class="vn-field">
      <span class="vn-text-label">{t('Area name')}</span>
      <input class="vn-input" value={label[2]} onfocus={(e) => e.currentTarget.select()}
        oninput={(e) => session.type(session.withFloor({ ...floor, labels: floor.labels.map((l, k) => (k === i ? [l[0], l[1], e.currentTarget.value] : l)) }), fieldKey)} />
    </label>
    {@render del(t('Delete area name'))}
  </div>
{:else if sel?.t === 'wall' || sel?.t === 'road'}
  <div class="vn-card">
    <div class="vn-card__title">{sel.t === 'wall' ? t('Wall') : t('Road')}</div>
    <p class="muted">{t('Drag it or use the arrow keys to move it.')}</p>
    {@render del(sel.t === 'wall' ? t('Delete wall') : t('Delete road'))}
  </div>
{/if}

<div class="vn-card">
  <div class="vn-card__title">{t('Legend')}</div>
  <div>
    {#each floor.cams as c, i (i)}
      <div class="vn-row">
        <div class="vn-row__main">
          <b>{t('Camera {n}', { n: i + 1 })}</b>
          <span>{t('{lens} mm, {angle}° view, {range} m', { lens: c.lens, angle: LENS_ANGLE[c.lens], range: c.range })}</span>
          {#if c.note}<span class="text">{c.note}</span>{/if}
        </div>
        <button type="button" class="vn-btn vn-btn--soft vn-btn--sm" aria-label={t('Select camera {n}', { n: i + 1 })} onclick={() => select({ t: 'cam', i })}>{t('Select')}</button>
      </div>
    {/each}
    {#each floor.notes as n, i (i)}
      <div class="vn-row">
        <div class="vn-row__main">
          <b>{t('Note {letter}', { letter: noteLetter(i) })}</b>
          <span class="text">{n.text || t('Nothing written yet')}</span>
        </div>
        <button type="button" class="vn-btn vn-btn--soft vn-btn--sm" aria-label={t('Select note {letter}', { letter: noteLetter(i) })} onclick={() => select({ t: 'note', i })}>{t('Select')}</button>
      </div>
    {/each}
    {#if !floor.cams.length && !floor.notes.length}<p class="muted">{t('No cameras or notes yet.')}</p>{/if}
  </div>
  {#if floor.cams.length}<p class="muted">{t('The view areas are estimates: walls, mounting height and light are not taken into account.')}</p>{/if}
</div>

<label class="vn-field">
  <span class="vn-text-label">{t('General note for the plan')}</span>
  <textarea class="vn-input" rows="3" value={session.plan!.note} placeholder={t('Cable runs, power supply, things to watch during the work…')}
    oninput={(e) => session.type({ ...session.plan!, note: e.currentTarget.value }, 'plan')}></textarea>
</label>

<style>
  .buttons { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  textarea.vn-input { height: auto; padding-block: var(--space-2); resize: vertical; line-height: 20px; }
  .vn-seg { align-self: flex-start; }
  .muted { margin: 0; font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .text { white-space: pre-wrap; overflow-wrap: anywhere; }
  .vn-row__main { overflow-wrap: anywhere; }
</style>
