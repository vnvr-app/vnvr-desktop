<script lang="ts">
  // Floor plan with the cameras' fields of view, the same Project.plan as the phone.
  import { onDestroy } from 'svelte';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { errorText } from '../../../lib/errors.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { ROTATE_STEP, SNAP, clampX, clampY, planSize, removeItem, updateCamera, type Mode } from '../../../lib/installer-shared/plan/geometry.ts';
  import { emptyFloor, makePlan, type TemplateId } from '../../../lib/installer-shared/plan/templates.ts';
  import type { Plan } from '../../../lib/installer-shared/plan/types.ts';
  import MousePointer2 from '@lucide/svelte/icons/mouse-pointer-2';
  import Cctv from '@lucide/svelte/icons/cctv';
  import BrickWall from '@lucide/svelte/icons/brick-wall';
  import Route from '@lucide/svelte/icons/route';
  import Type from '@lucide/svelte/icons/type';
  import StickyNote from '@lucide/svelte/icons/sticky-note';
  import Undo2 from '@lucide/svelte/icons/undo-2';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import LayoutTemplate from '@lucide/svelte/icons/layout-template';
  import Dialog from '../../Dialog.svelte';
  import PlanCanvas from './PlanCanvas.svelte';
  import PlanSide from './PlanSide.svelte';
  import TemplatePicker from './TemplatePicker.svelte';
  import { PlanSession } from './session.svelte.ts';
  import { arrow, arrowStep, cycle, nudge } from './keys.ts';

  let { projectId }: { projectId: string } = $props();

  const project = () => site.data.projects.find((p) => p.id === projectId);

  // Saves run one after another, so an older plan never lands on a newer one.
  let chain: Promise<unknown> = Promise.resolve();
  function save(plan: Plan) {
    const p = project();
    // A removed project must not come back.
    if (!p) return;
    p.plan = plan;
    const params = { ...$state.snapshot(p), plan };
    chain = chain.then(() => site.call('project.save', params)).catch((e) => toast(errorText(e), { kind: 'danger' }));
  }

  // Read once: the component is keyed by project.
  const session = new PlanSession($state.snapshot(project()?.plan) as Plan | undefined, save);
  onDestroy(() => session.flush());

  const MODES: { id: Mode; key: string; icon: typeof Cctv; label: () => string; hint: () => string }[] = [
    { id: 'pick', key: 'v', icon: MousePointer2, label: () => t('Select'), hint: () => t('Click to select, drag to move. Drag a camera’s blue dot to turn it.') },
    { id: 'cam', key: 'c', icon: Cctv, label: () => t('Camera'), hint: () => t('Click the plan to place a camera.') },
    { id: 'wall', key: 'w', icon: BrickWall, label: () => t('Wall'), hint: () => t('Drag to draw a wall.') },
    { id: 'road', key: 'r', icon: Route, label: () => t('Road'), hint: () => t('Drag from one corner to the other to draw a road.') },
    { id: 'label', key: 'a', icon: Type, label: () => t('Area'), hint: () => t('Click where the area name goes.') },
    { id: 'note', key: 'n', icon: StickyNote, label: () => t('Note'), hint: () => t('Click the spot to note.') },
  ];
  const current = $derived(MODES.find((m) => m.id === session.mode)!);

  let choosing = $state(false);
  let asking = $state<'template' | 'floor' | null>(null);
  let svg = $state<SVGSVGElement>();
  let cursor = $state({ x: 150, y: 180 });
  let keyboard = $state(false);
  const picking = $derived(!session.plan || choosing);

  function pick(id: TemplateId) {
    session.cancel();
    session.commit(makePlan(id, t, session.plan?.note));
    choosing = false;
    session.floorAt = 0;
    session.sel = null;
    session.mode = id === 'free' ? 'wall' : 'pick';
  }
  function askReplace() {
    const n = planSize(session.plan!.floors);
    if (!n.cams && !n.walls && !n.notes) choosing = true;
    else asking = 'template';
  }
  function addFloor() {
    const plan = session.plan!;
    let n = plan.floors.length + 1;
    while (plan.floors.some((f) => f.name === t('Floor {n}', { n }))) n++;
    session.commit({ ...plan, floors: [...plan.floors, emptyFloor(n, t)] });
    session.goFloor(plan.floors.length);
    session.mode = 'wall';
  }
  function confirm() {
    if (asking === 'template') choosing = true;
    else {
      const at = session.floorIndex;
      session.commit({ ...session.plan!, floors: session.plan!.floors.filter((_, i) => i !== at) });
      session.goFloor(Math.max(0, at - 1));
    }
    asking = null;
  }

  /** Keys on the drawing: everything the mouse does. */
  function drawingKey(e: KeyboardEvent): boolean {
    const floor = session.floor!;
    const sel = session.sel;
    const dir = arrow(e.key);
    if (dir) {
      if (session.mode !== 'pick' || session.busy) {
        const step = session.mode === 'wall' || session.mode === 'road' ? (e.shiftKey ? SNAP * 2 : SNAP) : e.shiftKey ? 20 : 5;
        cursor = { x: clampX(cursor.x + dir[0] * step), y: clampY(cursor.y + dir[1] * step) };
        keyboard = true;
        session.update(cursor.x, cursor.y);
      } else if (sel) {
        const step = arrowStep(sel.t, e.shiftKey);
        session.type(session.withFloor(nudge(floor, sel, dir[0] * step, dir[1] * step)), `move-${session.floorIndex}-${sel.t}-${sel.i}`);
      } else return false;
      return true;
    }
    if (e.key === 'Enter' || e.key === ' ') {
      if (session.busy) session.finish();
      else if (session.mode !== 'pick') {
        keyboard = true;
        // A wall or road now follows the arrows until the next Enter.
        session.begin(cursor.x, cursor.y, t('Area'));
        if (session.mode !== 'wall' && session.mode !== 'road') session.finish();
      }
      return true;
    }
    if (e.key === ',' || e.key === '.') {
      session.setMode('pick');
      session.sel = cycle(session.floor!, sel, e.key === '.' ? 1 : -1);
      return true;
    }
    if (session.busy || !sel) return false;
    if (e.key === 'Delete' || e.key === 'Backspace') {
      session.commit(session.withFloor(removeItem(floor, sel)));
      session.sel = null;
      return true;
    }
    if (sel.t !== 'cam') return false;
    const cam = floor.cams[sel.i];
    // e.code: the bracket keys stay put when Shift changes what they type.
    const turn = e.code === 'BracketLeft' ? -1 : e.code === 'BracketRight' ? 1 : 0;
    const reach = e.key === '-' ? -1 : e.key === '=' || e.key === '+' ? 1 : 0;
    if (!turn && !reach) return false;
    const patch = turn ? { dir: cam.dir + turn * (e.shiftKey ? 1 : ROTATE_STEP) } : { range: cam.range + reach };
    session.type(session.withFloor(updateCamera(floor, sel.i, patch)), `${turn ? 'turn' : 'range'}-${session.floorIndex}-${sel.i}`);
    return true;
  }

  function keydown(e: KeyboardEvent) {
    if (picking || asking || e.defaultPrevented || e.altKey) return;
    const target = e.target as Element;
    // Text fields keep their own keys, their own undo included.
    if (target.closest('input, textarea, select, dialog')) return;
    const onDrawing = target === svg;
    let used = false;
    if (e.ctrlKey || e.metaKey) {
      if (e.key.toLowerCase() === 'z' && !e.shiftKey) {
        session.undo();
        used = true;
      }
    } else if (e.key === 'Escape') {
      if (session.busy) session.cancel();
      else if (session.sel) session.sel = null;
      else session.setMode('pick');
      used = true;
    } else {
      const tool = MODES.find((m) => m.key === e.key.toLowerCase());
      if (tool) {
        session.setMode(tool.id);
        used = true;
      } else if (onDrawing) used = drawingKey(e);
    }
    if (used) {
      e.preventDefault();
      e.stopPropagation();
    }
  }
</script>

<svelte:window onkeydown={keydown} onpagehide={() => session.flush()} />

<section class="vn-section">
  {#if picking}
    <p class="muted">{t('Pick a template and adjust it, or draw from scratch.')}</p>
    <TemplatePicker onpick={pick} />
    {#if session.plan}
      <button type="button" class="vn-btn keep" onclick={() => (choosing = false)}>{t('Keep the current plan')}</button>
    {/if}
  {:else}
    <div class="bar">
      {#if session.plan!.floors.length > 1}
        <div class="vn-seg floors" role="group" aria-label={t('Floors')}>
          {#each session.plan!.floors as f, i (i)}
            <button type="button" aria-pressed={i === session.floorIndex} onclick={() => session.goFloor(i)}>{f.name}</button>
          {/each}
        </div>
      {/if}
      <button type="button" class="vn-btn" onclick={addFloor}><Plus />{t('Add floor')}</button>
      {#if session.plan!.floors.length > 1}
        <button type="button" class="vn-btn vn-btn--danger" onclick={() => (asking = 'floor')}><Trash2 />{t('Delete floor')}</button>
      {/if}
      <button type="button" class="vn-btn" onclick={askReplace}><LayoutTemplate />{t('Change template')}</button>
    </div>
    <div class="bar" role="toolbar" aria-label={t('Drawing tools')}>
      {#each MODES as m (m.id)}
        {@const Icon = m.icon}
        <button type="button" class="vn-btn" class:vn-btn--primary={m.id === session.mode} aria-pressed={m.id === session.mode} aria-keyshortcuts={m.key.toUpperCase()}
          title={t('Key: {key}', { key: m.key.toUpperCase() })}
          onclick={(e) => { session.setMode(m.id); if (e.detail) svg?.focus({ preventScroll: true }); }}>
          <Icon />{m.label()}
        </button>
      {/each}
      <button type="button" class="vn-btn" disabled={!session.history.length} title={t('Key: {key}', { key: 'Ctrl/⌘ Z' })} onclick={() => session.undo()}><Undo2 />{t('Undo')}</button>
    </div>
    <p class="muted" aria-live="polite">{current.hint()} {t('One grid square is 1 m.')}</p>
    <div class="editor">
      <div class="drawing">
        <PlanCanvas {session} bind:svg cursor={keyboard && (session.mode !== 'pick' || session.busy) ? cursor : null} onpointer={() => (keyboard = false)} />
        <details>
          <summary>{t('Keyboard shortcuts')}</summary>
          <ul>
            <li>{t('V select, C camera, W wall, R road, A area name, N note.')}</li>
            <li>{t('With a drawing tool: arrows move the crosshair, Enter places. For a wall or road, Enter starts and Enter ends.')}</li>
            <li>{t('Comma and period select the previous or next item. Arrows move it, Shift moves further.')}</li>
            <li>{t('Camera: [ and ] turn it (Shift for 1°), − and + change the drawn range.')}</li>
            <li>{t('Delete removes the selected item, Esc cancels, Ctrl/⌘ Z undoes.')}</li>
          </ul>
          <p class="muted">{t('Except the tool letters, Esc and undo, these keys work while the drawing has focus.')}</p>
        </details>
      </div>
      <div class="side"><PlanSide {session} /></div>
    </div>
  {/if}
</section>

<Dialog open={asking !== null} size="sm" onclose={() => (asking = null)}
  title={asking === 'floor' ? t('Delete {name}?', { name: session.floor?.name ?? '' }) : t('Replace this plan?')}>
  {#if asking === 'floor'}
    <p>{t('Its {cams, plural, one {# camera} other {# cameras}}, walls and notes are removed from the plan. Undo brings them back until you close this screen.', planSize([session.floor!]))}</p>
  {:else if asking === 'template'}
    <p>{t('A new template replaces {floors, plural, one {# floor} other {# floors}} with {cams, plural, one {# camera} other {# cameras}}, {walls, plural, one {# wall or road} other {# walls and roads}} and {notes, plural, one {# note} other {# notes}}, and their camera notes. The general note is kept.', planSize(session.plan!.floors))}</p>
  {/if}
  {#snippet footer()}
    <button type="button" class="vn-btn" onclick={() => (asking = null)}>{t('Cancel')}</button>
    <button type="button" class="vn-btn vn-btn--danger" onclick={confirm}>{asking === 'floor' ? t('Delete') : t('Choose another template')}</button>
  {/snippet}
</Dialog>

<style>
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .floors { flex-wrap: wrap; border-radius: var(--radius-lg); }
  .keep { align-self: flex-start; }
  .editor { display: flex; flex-wrap: wrap; align-items: flex-start; gap: var(--space-5); }
  /* As large as the window allows with the whole drawing in view. */
  .drawing { flex: 1 1 360px; max-width: max(360px, calc((100vh - 220px) * 0.85)); display: flex; flex-direction: column; gap: var(--space-3); }
  .side { flex: 1 1 320px; min-width: 0; display: flex; flex-direction: column; gap: var(--space-4); }
  .muted { margin: 0; font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  details { font-size: 13px; line-height: 20px; color: var(--ink-muted); }
  summary { cursor: pointer; }
  ul { padding-left: var(--space-5); margin: var(--space-2) 0; }
</style>
