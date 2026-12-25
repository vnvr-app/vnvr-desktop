<script lang="ts">
  // Search by colour: the people and vehicles
  // VNVR AI saw go past, by a vehicle's colour or a person's clothes. White
  // also finds silver cars and silver white ones, because cameras often
  // cannot tell them apart; those results say "near colour", and one switch
  // keeps only the exact colour. A result opens the recording 5 s before.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { keyOf, parseKey } from '../lib/wall.ts';
  import { clock, DAY_MS, type View } from '../lib/timeline.ts';
  import { colorLabel, outfitLabel } from '../lib/colors.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import type { AIObject, ColorName } from '../core/index.ts';
  import ColorChips from './ColorChips.svelte';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import User from '@lucide/svelte/icons/user';
  import Car from '@lucide/svelte/icons/car';

  interface Props {
    keys: string[];
    day: number;
    view: View;
    onjump: (k: string, at: number) => void;
  }
  let { keys, day, view, onjump }: Props = $props();

  let kind = $state<'vehicle' | 'person'>('vehicle');
  let colors = $state<ColorName[]>([]);
  let colors2 = $state<ColorName[]>([]);
  let exact = $state(false);
  let span = $state<'day' | 'view'>('day');
  let busy = $state(false);
  let error = $state('');
  let results = $state<AIObject[]>([]);
  let next = $state<string | undefined>();
  let searched = $state(false);

  const zoomed = $derived(view.len < DAY_MS);
  const ok = $derived(keys.length > 0 && (colors.length > 0 || colors2.length > 0));
  /** White and silver are searched together for vehicles unless asked not to. */
  const nearAsked = $derived(kind === 'vehicle' && colors.some((c) => c === 'white' || c === 'grey') && !(colors.includes('white') && colors.includes('grey')));

  $effect(() => {
    void keys.join();
    void day;
    results = [];
    next = undefined;
    searched = false;
    error = '';
  });

  async function search(more = false) {
    if (!app.core || !ok) return;
    busy = true;
    error = '';
    try {
      const from = span === 'view' ? view.start : day;
      const to = span === 'view' ? view.start + view.len : day + DAY_MS;
      const r = await app.core.aiObjects({
        channels: keys.map((k) => parseKey(k)),
        from: new Date(from).toISOString(),
        to: new Date(Math.min(to, Date.now())).toISOString(),
        kinds: [kind],
        ...(colors.length ? { colors } : {}),
        ...(kind === 'person' && colors2.length ? { colors2 } : {}),
        ...(nearAsked && exact ? { exactColor: true } : {}),
        ...(more && next ? { cursor: next } : {}),
      });
      results = more ? [...results, ...r.objects] : r.objects;
      next = r.next;
      searched = true;
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  const camName = (o: AIObject) => app.lookup(keyOf(o.deviceId, o.channel)).channel?.name ?? `CH${o.channel}`;
  const img = (b64?: string) => (b64 ? `data:image/jpeg;base64,${b64}` : '');
  const asked = $derived(colors.map((c) => colorLabel(c).toLocaleLowerCase()).join(', '));
</script>

<div class="app-cs">
  <form class="app-cs__form" onsubmit={(e) => { e.preventDefault(); void search(); }}>
    <div class="vn-seg" role="group" aria-label={t('Find')}>
      <button type="button" aria-pressed={kind === 'vehicle'} onclick={() => (kind = 'vehicle')}><Car size={14} />{t('Vehicles')}</button>
      <button type="button" aria-pressed={kind === 'person'} onclick={() => (kind = 'person')}><User size={14} />{t('People')}</button>
    </div>
    {#if kind === 'vehicle'}
      <ColorChips bind:selected={colors} label={t('Vehicle colour')} />
      {#if nearAsked}
        <label class="app-cs__check">
          <input type="checkbox" bind:checked={exact} />
          {t('Only this exact colour (by default white and silver are found together: cameras often mix them up)')}
        </label>
      {/if}
    {:else}
      <ColorChips bind:selected={colors} label={t('Top')} />
      <ColorChips bind:selected={colors2} label={t('Bottom')} />
    {/if}
    <div class="vn-seg" role="group" aria-label={t('When')}>
      <button type="button" aria-pressed={span === 'day'} onclick={() => (span = 'day')}>{t('Whole day')}</button>
      <button type="button" aria-pressed={span === 'view'} disabled={!zoomed} onclick={() => (span = 'view')} title={zoomed ? '' : t('Zoom in on the timeline to pick a shorter time.')}>{t('Time on the timeline')}</button>
    </div>
    <button class="vn-btn vn-btn--primary" type="submit" disabled={busy || !ok}>
      {#if busy}<LoaderCircle class="app-spin" />{t('Searching…')}{:else}<ScanSearch />{t('Find by colour')}{/if}
    </button>
    {#if !colors.length && !colors2.length}<p class="app-cs__hint">{t('Pick one or more colours.')}</p>{/if}
  </form>

  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}

  {#if searched}
    <div class="app-cs__count">{t('{count, plural, =0 {Nothing found.} one {# found} other {# found}}', { count: results.length })}{next ? '+' : ''}</div>
    {#if !results.length}
      <p class="app-cs__hint">{t('Only people and vehicles seen while VNVR AI was on for these cameras are searchable; at night in infrared colours are unknown.')}</p>
    {/if}
    <ul class="app-cs__list">
      {#each results as o (o.id)}
        <li>
          <button class="app-cs__item" onclick={() => onjump(keyOf(o.deviceId, o.channel), Date.parse(o.first) - 5000)}>
            <span class="app-cs__pic">{#if o.thumb}<img data-zoom src={img(o.thumb)} alt="" />{:else}<ImageOff />{/if}</span>
            <span class="app-cs__text">
              <span class="app-cs__top">
                <b>{outfitLabel(o.kind, o.color, o.color2)}</b>
                {#if o.near}<span class="app-cs__near" title={t('Found because white and silver are searched together. Tick Only this exact colour to leave these out.')}>{t('Near {color}', { color: asked })}</span>{/if}
              </span>
              <span class="app-cs__meta">{clock(Date.parse(o.first))} · {classLabel(o.class)}{keys.length > 1 ? ` · ${camName(o)}` : ''}</span>
            </span>
          </button>
        </li>
      {/each}
    </ul>
    {#if next}
      <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={() => void search(true)}>{t('Show more')}</button>
    {/if}
    {#if results.length}
      <p class="app-cs__hint">{t('Colours are judged by the computer from the video and may be wrong, more so in poor light. Watch the video before drawing conclusions.')}</p>
    {/if}
  {/if}
</div>

<style>
  .app-cs { display: flex; flex-direction: column; gap: var(--space-3); }
  .app-cs__form { display: flex; flex-direction: column; gap: var(--space-2); }
  .app-cs .vn-seg { align-self: flex-start; }
  .app-cs .vn-seg button { display: inline-flex; align-items: center; gap: 5px; }
  .app-cs__check { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; }
  .app-cs__check input { margin-top: 3px; }
  .app-cs__hint { margin: 0; font-size: 12px; color: var(--ink-muted); }
  .app-cs__count { color: var(--ink-muted); font-size: 13px; }
  .app-cs__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
  .app-cs__item { display: flex; gap: var(--space-2); width: 100%; padding: 6px; border: 0; border-radius: var(--radius-md); background: none; color: inherit; font: inherit; text-align: left; cursor: pointer; }
  .app-cs__item:hover { background: var(--bg-200); }
  .app-cs__pic { display: grid; place-items: center; flex: none; width: 64px; height: 64px; border-radius: 4px; overflow: hidden; background: var(--bg-200); color: var(--ink-muted); }
  .app-cs__pic img { width: 100%; height: 100%; object-fit: cover; }
  .app-cs__pic :global(svg) { width: 16px; height: 16px; }
  .app-cs__text { display: flex; flex-direction: column; gap: 2px; min-width: 0; font-size: 13px; }
  .app-cs__top { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .app-cs__near { padding: 0 6px; border-radius: 999px; font-size: 11px; line-height: 18px; white-space: nowrap; border: 1px dashed currentColor; color: var(--ink-muted); }
  .app-cs__meta { color: var(--ink-muted); font-size: 12px; }
</style>
