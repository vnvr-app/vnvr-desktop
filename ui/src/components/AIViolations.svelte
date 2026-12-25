<script lang="ts">
  // Violations found by AI rules, to review: the
  // whole frame with the object outlined (the picture itself is unaltered),
  // when, which rule, what it measured, and Confirm / Dismiss. Confirmed ones
  // are kept until deleted; the others go after 30 days like AI events.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { boxStyle, ruleTypeLabel, violationDetail, violationStatusLabel } from '../lib/ai-rules.ts';
  import type { AIViolation, AIViolationStatus } from '../core/index.ts';
  import Siren from '@lucide/svelte/icons/siren';
  import Check from '@lucide/svelte/icons/check';
  import X from '@lucide/svelte/icons/x';
  import Undo from '@lucide/svelte/icons/undo-2';
  import Play from '@lucide/svelte/icons/play';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    /** Opens the camera in Playback at the violation. */
    onplay?: (v: AIViolation) => void;
  }
  let { onplay }: Props = $props();

  type Filter = AIViolationStatus | 'all';
  let filter = $state<Filter>('new');
  let list = $state<AIViolation[]>([]);
  let unreviewed = $state(0);
  let loading = $state(false);
  let error = $state('');
  let busy = $state<number | null>(null);
  let pics = $state<Record<number, string>>({});

  const filters: { id: Filter; label: () => string }[] = [
    { id: 'new', label: () => t('To review') },
    { id: 'confirmed', label: () => t('Confirmed') },
    { id: 'dismissed', label: () => t('Dismissed') },
    { id: 'all', label: () => t('All') },
  ];
  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { day: 'numeric', month: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' }));

  async function load() {
    if (!app.core) return;
    loading = true;
    error = '';
    try {
      const r = await app.core.aiViolations({ ...(filter === 'all' ? {} : { status: filter }), limit: 60 });
      list = r.violations;
      unreviewed = r.unreviewed;
    } catch (e) {
      error = errorText(e);
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    void filter;
    void load();
  });

  // Pictures, one by one as the rows come. `asked` is plain (not state) so
  // that the effect does not re-run on its own writes.
  const asked = new Set<number>();
  let gone = false;
  $effect(() => () => { gone = true; });
  $effect(() => {
    const core = app.core;
    if (!core) return;
    for (const v of list) {
      if (asked.has(v.id) || !(v.pictures & 1)) continue;
      asked.add(v.id);
      core.violationPicture(v.id).then(
        (s) => { if (!gone) pics[v.id] = `data:${s.mime};base64,${s.data}`; },
        () => {},
      );
    }
  });

  async function review(v: AIViolation, status: AIViolationStatus) {
    if (!app.core) return;
    busy = v.id;
    error = '';
    try {
      const r = await app.core.reviewViolation(v.id, status);
      const was = v.status;
      list = filter === 'all' || filter === status ? list.map((x) => (x.id === r.id ? r : x)) : list.filter((x) => x.id !== r.id);
      if (was === 'new' && status !== 'new') unreviewed = Math.max(0, unreviewed - 1);
      if (was !== 'new' && status === 'new') unreviewed++;
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = null;
    }
  }

  function camera(v: AIViolation): { name: string; known: boolean } {
    const d = app.device(v.deviceId);
    const c = d?.channels.find((x) => x.index === v.channel);
    return c ? { name: c.name || t('Channel {n}', { n: v.channel }), known: true } : { name: t('Removed camera'), known: false };
  }
</script>

<section class="vn-section" aria-labelledby="viol-title">
  <div class="vn-section__head">
    <Siren class="vn-ico--lg" />
    <h2 id="viol-title">{t('Violations')}</h2>
    {#if unreviewed > 0}<span class="vn-badge vn-badge--danger">{t('{count} to review', { count: unreviewed })}</span>{/if}
    <span class="app-spacer"></span>
    <div class="vn-seg" role="group" aria-label={t('Show')}>
      {#each filters as f (f.id)}<button aria-pressed={filter === f.id} onclick={() => (filter = f.id)}>{f.label()}</button>{/each}
    </div>
  </div>
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  {#if loading && !list.length}
    <div class="app-viol__empty" role="status"><LoaderCircle class="app-spin" />{t('Loading…')}</div>
  {:else if !list.length}
    <div class="vn-card"><p class="app-viol__empty">
      {filter === 'new' ? t('Nothing to review. Violations appear here when a camera’s rule finds one; set rules in the camera’s AI settings.') : t('No violations here.')}
    </p></div>
  {:else}
    <ul class="app-viol">
      {#each list as v (v.id)}
        {@const cam = camera(v)}
        {@const box = boxStyle(v)}
        <li class="app-viol__item">
          <div class="app-viol__pic">
            {#if pics[v.id]}
              <img data-zoom src={pics[v.id]} alt={t('{rule} on {camera}', { rule: ruleTypeLabel(v.ruleType), camera: cam.name })} />
              {#if box}<span class="app-viol__box" style={box} aria-hidden="true"></span>{/if}
            {:else if !(v.pictures & 1)}
              <ImageOff />
            {/if}
          </div>
          <div class="app-viol__body">
            <div class="app-viol__top">
              <span class="vn-badge vn-badge--danger">{ruleTypeLabel(v.ruleType)}</span>
              {#if v.status !== 'new'}<span class="vn-badge {v.status === 'confirmed' ? 'vn-badge--ok' : ''}">{violationStatusLabel(v.status)}</span>{/if}
            </div>
            <b class="app-viol__name">{v.ruleName || ruleTypeLabel(v.ruleType)}</b>
            <span class="app-viol__meta">{cam.name} · <span class="vn-mono">{timeFmt.format(new Date(v.at))}</span></span>
            {#if violationDetail(v)}<span class="app-viol__meta">{violationDetail(v)}</span>{/if}
            <div class="app-viol__actions">
              {#if v.status === 'new'}
                <button class="vn-btn vn-btn--primary" disabled={busy === v.id} onclick={() => void review(v, 'confirmed')}><Check />{t('Confirm')}</button>
                <button class="vn-btn" disabled={busy === v.id} onclick={() => void review(v, 'dismissed')}><X />{t('Dismiss')}</button>
              {:else}
                <button class="vn-btn vn-btn--ghost" disabled={busy === v.id} onclick={() => void review(v, 'new')}><Undo />{t('Back to review')}</button>
              {/if}
              {#if onplay && cam.known}
                <span class="app-spacer"></span>
                <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Open this camera in Playback')} aria-label={t('Open this camera in Playback')} onclick={() => onplay?.(v)}><Play /></button>
              {/if}
            </div>
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .app-viol { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: var(--space-3); }
  .app-viol__item { display: flex; flex-direction: column; gap: var(--space-2); padding: var(--space-2); border: 1px solid var(--line-100); border-radius: var(--radius-md); background: var(--surface-0, transparent); }
  .app-viol__pic { position: relative; aspect-ratio: 16 / 9; background: var(--line-100); border-radius: var(--radius-sm); overflow: hidden; display: grid; place-items: center; color: var(--ink-muted); }
  .app-viol__pic img { width: 100%; height: 100%; object-fit: cover; display: block; }
  .app-viol__box { position: absolute; border: 2px solid #ff4d3d; border-radius: 3px; box-shadow: 0 0 0 1px rgb(0 0 0 / 0.5); pointer-events: none; }
  .app-viol__body { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .app-viol__top { display: flex; gap: var(--space-1); flex-wrap: wrap; }
  .app-viol__name { font-size: 14px; font-weight: 500; overflow-wrap: anywhere; }
  .app-viol__meta { font-size: 13px; color: var(--ink-muted); }
  .app-viol__actions { display: flex; align-items: center; gap: var(--space-2); margin-top: auto; padding-top: var(--space-2); flex-wrap: wrap; }
  .app-viol__body { flex: 1; }
  .app-viol__empty { display: flex; align-items: center; gap: var(--space-2); font-size: 13px; color: var(--ink-muted); margin: 0; }
</style>
