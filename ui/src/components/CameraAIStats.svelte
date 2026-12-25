<script lang="ts">
  // The camera detail's AI tab, above the AI switch: what VNVR AI saw on this camera today, and the latest detections.
  // Read only; every change still goes through the AI section's own dialogs.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { colorLabel, SWATCHES } from '../lib/colors.ts';
  import type { AIStatsResult, AICounts, AIObject } from '../core/index.ts';
  import type { ChannelKey } from '../lib/wall.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ArrowRight from '@lucide/svelte/icons/arrow-right';
  import ArrowDownToLine from '@lucide/svelte/icons/arrow-down-to-line';
  import ArrowUpFromLine from '@lucide/svelte/icons/arrow-up-from-line';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import RectangleHorizontal from '@lucide/svelte/icons/rectangle-horizontal';
  import Footprints from '@lucide/svelte/icons/footprints';
  import History from '@lucide/svelte/icons/history';

  let { channelKey, onplay }: { channelKey: ChannelKey; onplay?: (at: number) => void } = $props();
  const target = $derived(app.lookup(channelKey));

  type Stats = { totals: Record<string, AICounts>; adjust?: AIStatsResult['adjust']; violations: number; unreviewed: number; plates: number; objects: AIObject[] };
  let stats = $state<Stats | null>(null);
  let loading = $state(false);
  let failed = $state(false);

  const RECENT = 12;
  async function load(deviceId: string, channel: number, gone: () => boolean) {
    const core = app.core;
    if (!core) return;
    const ch = [{ deviceId, channel }];
    const to = new Date();
    const from = new Date(to);
    from.setHours(0, 0, 0, 0);
    const range = { from: from.toISOString(), to: to.toISOString() };
    // Each part on its own: an older core or a Hub may lack one of them.
    const [s, v, p, o] = await Promise.allSettled([
      core.aiStats({ channels: ch, ...range, bucket: 'day', utcOffsetMin: -to.getTimezoneOffset() }),
      core.aiViolations({ channels: ch, ...range, limit: 200 }),
      core.aiPlatesSearch({ channels: ch, ...range, plate: { text: '', mode: 'all' }, limit: 200 }),
      core.aiObjects({ channels: ch, from: new Date(to.getTime() - 864e5).toISOString(), to: range.to, limit: RECENT }),
    ]);
    if (gone()) return;
    failed = [s, v, p, o].every((x) => x.status === 'rejected');
    stats = {
      totals: s.status === 'fulfilled' ? s.value.totals : {},
      adjust: s.status === 'fulfilled' ? s.value.adjust : undefined,
      violations: v.status === 'fulfilled' ? v.value.violations.length : 0,
      unreviewed: v.status === 'fulfilled' ? Math.max(0, v.value.unreviewed) : 0,
      plates: p.status === 'fulfilled' ? p.value.results.length : 0,
      objects: o.status === 'fulfilled' ? o.value.objects : [],
    };
  }
  $effect(() => {
    const d = target.device?.id;
    const ch = target.channel?.index;
    stats = null;
    failed = false;
    if (!d || !ch || !app.core) return;
    let gone = false;
    loading = true;
    void load(d, ch, () => gone).finally(() => { if (!gone) loading = false; });
    // Keep today's numbers fresh while the tab is open.
    const id = setInterval(() => void load(d, ch, () => gone), 30_000);
    return () => { gone = true; clearInterval(id); };
  });

  const sum = (k: keyof AICounts) =>
    Math.max(0, [...Object.values(stats?.totals ?? {}), ...Object.values(stats?.adjust ?? {})].reduce((a, c) => a + (c?.[k] ?? 0), 0));
  const classes = $derived(
    Object.entries(stats?.totals ?? {})
      .map(([c, n]) => ({ c, n: n.in + n.out + n.pass }))
      .filter((x) => x.n > 0)
      .sort((a, b) => b.n - a.n),
  );

  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit' }));
  const nf = $derived(new Intl.NumberFormat(currentLanguage()));
  function play(o: AIObject) {
    if (onplay) return onplay(Date.parse(o.first) - 5000);
    app.openPlayback(channelKey, Date.parse(o.first) - 5000);
  }
  function openVehicles(tab: 'counting' | 'rules' | 'history') {
    app.aiVehicleTab = tab;
    app.openAI('vehicles');
  }
</script>

<section class="vn-section">
  <div class="vn-section__head"><History class="vn-ico--lg" /><h2>{t('Today on this camera')}</h2></div>
  {#if !stats && loading}
    <p class="cs-note"><LoaderCircle class="app-spin" size={14} />{t('Loading…')}</p>
  {:else if failed}
    <p class="cs-note">{t('AI figures are not available for this camera.')}</p>
  {:else if stats}
    <div class="cs-tiles">
      <button class="cs-tile" onclick={() => openVehicles('counting')} title={t('Open Vehicle counting')}>
        <span class="cs-tile__label"><ArrowDownToLine />{t('In')}</span><b>{nf.format(sum('in'))}</b>
      </button>
      <button class="cs-tile" onclick={() => openVehicles('counting')} title={t('Open Vehicle counting')}>
        <span class="cs-tile__label"><ArrowUpFromLine />{t('Out')}</span><b>{nf.format(sum('out'))}</b>
      </button>
      <button class="cs-tile" onclick={() => openVehicles('counting')} title={t('Open Vehicle counting')}>
        <span class="cs-tile__label"><Footprints />{t('Passed by')}</span><b>{nf.format(sum('pass'))}</b>
      </button>
      <button class="cs-tile" class:cs-tile--warn={stats.unreviewed > 0} onclick={() => openVehicles('rules')} title={t('Open Violations')}>
        <span class="cs-tile__label"><TriangleAlert />{t('Violations')}</span><b>{nf.format(stats.violations)}</b>
        {#if stats.unreviewed > 0}<span class="cs-tile__sub">{t('{count} not reviewed', { count: stats.unreviewed })}</span>{/if}
      </button>
      <button class="cs-tile" onclick={() => openVehicles('history')} title={t('Open Vehicle history')}>
        <span class="cs-tile__label"><RectangleHorizontal />{t('Plates read')}</span><b>{nf.format(stats.plates)}{stats.plates >= 200 ? '+' : ''}</b>
      </button>
    </div>
    {#if classes.length}
      <div class="cs-classes">
        {#each classes as x (x.c)}<span class="vn-badge">{classLabel(x.c)} · {nf.format(x.n)}</span>{/each}
      </div>
    {/if}
  {/if}
</section>

{#if stats && stats.objects.length}
  <section class="vn-section">
    <div class="vn-section__head"><History class="vn-ico--lg" /><h2>{t('Latest detections')}</h2></div>
    <ul class="cs-recent">
      {#each stats.objects as o (o.id)}
        <li>
          <button class="cs-shot" onclick={() => play(o)} title={t('Open this camera in Playback')}>
            {#if o.thumb}<img data-zoom src="data:image/jpeg;base64,{o.thumb}" alt="" />{:else}<span class="cs-shot__none"></span>{/if}
            <span class="cs-shot__cap">
              <span class="cs-shot__what">
                {#if o.color && o.color !== 'unknown'}<span class="cs-swatch" style:background={SWATCHES[o.color]} title={colorLabel(o.color)}></span>{/if}
                {classLabel(o.class)}
              </span>
              <span class="vn-mono">{timeFmt.format(new Date(o.first))}</span>
            </span>
          </button>
        </li>
      {/each}
    </ul>
    <button class="vn-btn vn-btn--ghost vn-btn--sm cs-more" onclick={() => app.openAI('cameras')}>{t('More on the Monitoring page')}<ArrowRight /></button>
  </section>
{/if}

<style>
  .cs-note { display: flex; align-items: center; gap: var(--space-2); margin: 0; font-size: 13px; color: var(--ink-subtle); }
  .cs-tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: var(--space-3); }
  .cs-tile { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; padding: var(--space-3) var(--space-4); border: 1px solid var(--line-100); border-radius: var(--radius-lg); background: var(--bg-100); color: inherit; font: inherit; text-align: left; cursor: pointer; }
  .cs-tile:hover { border-color: var(--brand); }
  .cs-tile--warn { border-color: var(--warn); }
  .cs-tile__label { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--ink-muted); }
  .cs-tile__label :global(svg) { width: 14px; height: 14px; }
  .cs-tile b { font-size: 24px; font-weight: 600; font-variant-numeric: tabular-nums; }
  .cs-tile__sub { font-size: 12px; color: var(--warn); }
  .cs-classes { display: flex; flex-wrap: wrap; gap: var(--space-2); margin-top: var(--space-3); }
  .cs-recent { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: var(--space-2); margin: 0; padding: 0; list-style: none; }
  .cs-shot { position: relative; display: block; width: 100%; aspect-ratio: 4 / 3; padding: 0; border: 0; border-radius: var(--radius-md); overflow: hidden; background: var(--bg-200); cursor: pointer; }
  .cs-shot:hover { outline: 2px solid var(--brand); outline-offset: -2px; }
  .cs-shot img, .cs-shot__none { display: block; width: 100%; height: 100%; object-fit: cover; }
  .cs-shot__cap { position: absolute; left: 0; right: 0; bottom: 0; display: flex; justify-content: space-between; align-items: center; gap: 6px; padding: 4px 6px; background: linear-gradient(transparent, rgb(0 0 0 / .7)); color: #fff; font-size: 12px; }
  .cs-shot__what { display: inline-flex; align-items: center; gap: 5px; }
  .cs-swatch { width: 10px; height: 10px; border-radius: 50%; border: 1px solid rgb(255 255 255 / .7); }
  .cs-more { margin-top: var(--space-2); }
  .cs-more :global(svg) { width: 14px; height: 14px; }
</style>
