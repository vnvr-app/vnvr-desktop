<script lang="ts">
  // Recording schedule of one channel: a week of hours painted off,
  // continuous or events only, and the event settings when events matter.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { kindLabel } from '../lib/event-labels.ts';
  import { EVENT_KINDS, type EventKind, type LocalRecordingPatch, type LocalRecordingSettings } from '../core/index.ts';
  import { cellAt, counts, dayNames, DAYS, HOURS, MAX_POST_SECONDS, MAX_PRE_SECONDS, normalize, paint, PRESETS, seconds, usesEvents, type Cell, type Preset } from '../lib/schedule.ts';
  import Dialog from './Dialog.svelte';
  import { untrack } from 'svelte';

  interface Props {
    open: boolean;
    /** The grid is shown for a schedule; events-only shows the event settings alone. */
    mode: 'schedule' | 'events';
    settings: LocalRecordingSettings;
    busy?: boolean;
    error?: string;
    onclose: () => void;
    onsave: (patch: LocalRecordingPatch) => void;
  }
  let { open, mode, settings, busy = false, error = '', onclose, onsave }: Props = $props();

  // Kinds offered: the ones that make sense to record around.
  const KINDS: readonly EventKind[] = EVENT_KINDS.filter((k) => k !== 'other');

  let sched = $state('');
  let kinds = $state<EventKind[]>([]);
  let pre = $state('');
  let post = $state('');
  let brush = $state<Cell>('c');
  // The draft is taken when the dialog opens; the Inspector refreshes the
  // settings every few seconds, which must not undo what is being painted.
  $effect(() => {
    if (!open) return;
    untrack(() => {
      sched = normalize(settings.schedule);
      kinds = [...settings.eventKinds];
      pre = String(settings.preSeconds);
      post = String(settings.postSeconds);
      brush = 'c';
    });
  });

  const days = $derived(dayNames(currentLanguage()));
  // In schedule mode the event settings stay visible, so the dialog does not
  // move under the pointer when the first events-only hour is painted.
  const showEvents = $derived(mode === 'schedule' || usesEvents({ mode, schedule: sched }));
  const eventHours = $derived(usesEvents({ mode, schedule: sched }));
  const preN = $derived(seconds(pre, MAX_PRE_SECONDS));
  const postN = $derived(seconds(post, MAX_POST_SECONDS));
  const total = $derived(counts(sched));
  const invalid = $derived(showEvents && (preN === null || postN === null));

  // Drag to paint a rectangle from the cell pressed first.
  let anchor = $state<{ day: number; hour: number; base: string } | null>(null);
  function down(e: PointerEvent, day: number, hour: number) {
    if (e.button !== 0) return;
    e.preventDefault();
    anchor = { day, hour, base: sched };
    sched = paint(sched, anchor, anchor, brush);
  }
  // Follows the pointer by position, so touch (which keeps the pointer on
  // the first cell) paints as well as a mouse.
  function move(e: PointerEvent) {
    if (!anchor) return;
    const el = document.elementFromPoint(e.clientX, e.clientY) as HTMLElement | null;
    const day = Number(el?.dataset.day);
    const hour = Number(el?.dataset.hour);
    if (el?.dataset.day === undefined || !Number.isInteger(day) || !Number.isInteger(hour)) return;
    sched = paint(anchor.base, anchor, { day, hour }, brush);
  }
  function key(e: KeyboardEvent, day: number, hour: number) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      sched = paint(sched, { day, hour }, { day, hour }, brush);
    }
  }

  const cellWord = (c: Cell) => (c === 'c' ? t('Continuous') : c === 'e' ? t('Events only') : t('Off'));
  const hh = (h: number) => String(h).padStart(2, '0');

  function setKind(k: EventKind, on: boolean) {
    kinds = on ? [...kinds.filter((x) => x !== k), k] : kinds.filter((x) => x !== k);
  }

  function save() {
    if (invalid) return;
    const patch: LocalRecordingPatch = {};
    if (mode === 'schedule') {
      patch.mode = 'schedule';
      patch.schedule = sched;
    }
    if (showEvents) {
      patch.eventKinds = KINDS.filter((k) => kinds.includes(k));
      patch.preSeconds = preN!;
      patch.postSeconds = postN!;
    }
    onsave(patch);
  }

  const presets: { id: Preset; label: () => string }[] = [
    { id: 'always', label: () => t('Always') },
    { id: 'working', label: () => t('Working hours') },
    { id: 'offHours', label: () => t('Nights and weekends') },
  ];
</script>

<svelte:window onpointerup={() => (anchor = null)} onpointercancel={() => (anchor = null)} />

<Dialog {open} title={mode === 'schedule' ? t('Recording schedule') : t('Event recording')} {onclose}>
  {#if mode === 'schedule'}
    <p>{t('Choose what to paint, then click or drag over the hours. Times follow this computer’s clock.')}</p>
    <div class="app-sched__tools">
      <span class="app-sched__label" id="sched-presets">{t('Start from')}</span>
      <div class="app-sched__presets" role="group" aria-labelledby="sched-presets">
        {#each presets as p (p.id)}
          <button type="button" class="vn-btn vn-btn--soft" onclick={() => (sched = PRESETS[p.id])}>{p.label()}</button>
        {/each}
      </div>
    </div>
    <div class="app-sched__tools">
      <span class="app-sched__label" id="sched-paint">{t('Paint')}</span>
      <div class="vn-seg" role="group" aria-labelledby="sched-paint">
        {#each ['c', 'e', '-'] as const as c (c)}
          <button type="button" aria-pressed={brush === c} onclick={() => (brush = c)}><i class="app-sched__key app-sched__key--{c === '-' ? 'off' : c}"></i>{cellWord(c)}</button>
        {/each}
      </div>
    </div>
    <div class="app-sched" role="grid" tabindex="-1" aria-label={t('Recording schedule')} style:--hours={HOURS} onpointermove={move}>
      <div class="app-sched__row app-sched__row--head" role="row">
        <span role="columnheader"></span>
        {#each Array(HOURS) as _, h (h)}<span role="columnheader" class="app-sched__hour">{h % 3 === 0 ? hh(h) : ''}</span>{/each}
      </div>
      {#each Array(DAYS) as _, d (d)}
        <div class="app-sched__row" role="row">
          <span role="rowheader" class="app-sched__day">{days[d]}</span>
          {#each Array(HOURS) as _, h (h)}
            {@const c = cellAt(sched, d, h)}
            <button
              type="button"
              role="gridcell"
              class="app-sched__cell app-sched__cell--{c === '-' ? 'off' : c}"
              aria-label={`${days[d]} ${hh(h)}:00–${hh(h + 1)}:00, ${cellWord(c)}`}
              data-day={d}
              data-hour={h}
              onpointerdown={(e) => down(e, d, h)}
              onkeydown={(e) => key(e, d, h)}
            ></button>
          {/each}
        </div>
      {/each}
    </div>
    <p class="app-sched__sum">{t('{continuous} h continuous and {events} h events only a week.', { continuous: total.c, events: total.e })}</p>
  {:else}
    <p>{t('Records only around events, all week. The video before an event is kept in memory, so the stream stays open.')}</p>
  {/if}

  {#if showEvents}
    <fieldset class="app-sched__set">
      <legend>{t('Events that start recording')}</legend>
      <div class="app-sched__checks">
        {#each KINDS as k (k)}
          <label class="app-sched__check">
            <input type="checkbox" checked={kinds.includes(k)} onchange={(e) => setKind(k, e.currentTarget.checked)} />
            <span>{kindLabel(k)}</span>
          </label>
        {/each}
      </div>
      {#if !kinds.length && eventHours}<p>{t('With no event chosen, nothing is recorded in event hours.')}</p>
      {:else if mode === 'schedule'}<p>{t('Used in hours painted events only.')}</p>{/if}
    </fieldset>
    <div class="vn-grid app-sched__secs">
      <div class="vn-field" class:vn-field--error={preN === null}>
        <label for="sched-pre">{t('Before the event (seconds)')}</label>
        <input id="sched-pre" class="vn-input vn-input--mono" type="number" min="0" max={MAX_PRE_SECONDS} step="1" bind:value={pre} aria-invalid={preN === null} aria-describedby="sched-pre-help" />
        <span class="vn-field__help" id="sched-pre-help">{t('Up to {max}. Starts at the picture before, so it can be a little longer.', { max: MAX_PRE_SECONDS })}</span>
      </div>
      <div class="vn-field" class:vn-field--error={postN === null}>
        <label for="sched-post">{t('After the event ends (seconds)')}</label>
        <input id="sched-post" class="vn-input vn-input--mono" type="number" min="0" max={MAX_POST_SECONDS} step="1" bind:value={post} aria-invalid={postN === null} aria-describedby="sched-post-help" />
        <span class="vn-field__help" id="sched-post-help">{t('Up to {max}. Events close together go into one file.', { max: MAX_POST_SECONDS })}</span>
      </div>
    </div>
  {/if}
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}

  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={onclose}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy || invalid} onclick={save}>{t('Save')}</button>
  {/snippet}
</Dialog>

<style>
  .app-sched__tools { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
  .app-sched__label { font-size: 13px; color: var(--ink-muted); min-width: 72px; }
  .app-sched__presets { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .app-sched__tools .vn-seg button { display: inline-flex; align-items: center; gap: 6px; }
  .app-sched { display: flex; flex-direction: column; gap: 2px; user-select: none; touch-action: none; }
  .app-sched__row { display: grid; grid-template-columns: 44px repeat(var(--hours), minmax(0, 1fr)); gap: 2px; }
  .app-sched__day { font-size: 12px; color: var(--ink-muted); align-self: center; }
  .app-sched__hour { font: 11px var(--font-mono); color: var(--ink-subtle); white-space: nowrap; }
  .app-sched__cell { height: 22px; padding: 0; border: 0; border-radius: 3px; cursor: pointer; background: var(--bg-200); }
  .app-sched__cell:focus-visible { outline: 2px solid var(--focus); outline-offset: 1px; }
  .app-sched__cell--c, .app-sched__key--c { background: var(--ok); opacity: .8; }
  .app-sched__cell--e, .app-sched__key--e { background: var(--warn); opacity: .95; }
  .app-sched__key { display: inline-block; width: 10px; height: 10px; border-radius: 2px; }
  .app-sched__key--off { background: var(--bg-300); border: 1px solid var(--line-200); }
  .app-sched__sum { font-size: 13px; }
  .app-sched__set { border: 0; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .app-sched__set legend { font-size: 14px; font-weight: 500; padding: 0; margin-bottom: var(--space-2); }
  .app-sched__checks { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-5); }
  .app-sched__check { display: inline-flex; align-items: center; gap: var(--space-2); font-size: 14px; cursor: pointer; }
  .app-sched__secs { grid-template-columns: repeat(2, minmax(0, 1fr)); }
</style>
