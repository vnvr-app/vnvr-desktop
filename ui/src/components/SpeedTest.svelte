<script lang="ts">
  // Tools → Internet speed: round trip, download and upload of this site's
  // line, measured by the core against Cloudflare,
  // drawn like the phone app's speed test, and what it means for viewing the
  // cameras from outside.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { speedRun } from '../lib/speed-run.svelte.ts';
  import { fmtMbps, fmtMs, remoteGrade, STREAM_MBPS, streamsFor } from '../lib/speed.ts';
  import type { SpeedErrorCode, SpeedPhase } from '../core/index.ts';
  import SpeedGauge, { gaugeAccent, PHASE_COLORS } from './SpeedGauge.svelte';
  import Gauge from '@lucide/svelte/icons/gauge';
  import Play from '@lucide/svelte/icons/play';
  import Square from '@lucide/svelte/icons/square';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import ArrowDown from '@lucide/svelte/icons/arrow-down';
  import ArrowUp from '@lucide/svelte/icons/arrow-up';
  import Activity from '@lucide/svelte/icons/activity';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Globe from '@lucide/svelte/icons/globe';
  import { untrack, type Component } from 'svelte';

  $effect(() => speedRun.bind(app.core));

  const PHASE_SECONDS = 10;
  const PING_COUNT = 10;

  const p = $derived(speedRun.progress);
  const r = $derived(speedRun.result);
  const running = $derived(speedRun.running);
  const phase = $derived(running ? (p?.phase ?? 'ping') : null);
  const idle = $derived(!running && !r);

  // Live speeds are low-passed (dial and number); a new phase starts afresh.
  let smooth = $state({ key: '', v: 0 });
  $effect(() => {
    const v = running && phase !== 'ping' ? (p?.value ?? 0) : 0;
    const key = `${running}-${phase}`;
    untrack(() => {
      smooth = smooth.key !== key ? { key, v } : { key, v: smooth.v + 0.35 * (v - smooth.v) };
    });
  });
  const live = $derived(smooth.v);

  const tone = $derived(running && phase === 'upload' ? 'upload' : 'download');
  const gaugeMbps = $derived(running ? (phase === 'ping' ? 0 : live) : (r?.downMbps ?? 0));
  const reading = $derived(running ? (phase === 'ping' ? fmtMs(p?.value || undefined) : live.toFixed(2)) : r ? r.downMbps.toFixed(2) : '0.00');
  const unit = $derived(running && phase === 'ping' ? 'ms' : 'Mbps');
  const ReadingIcon = $derived(running && phase === 'ping' ? Activity : tone === 'upload' ? ArrowUp : ArrowDown);
  const readingColor = $derived(idle ? 'var(--ink-subtle)' : gaugeAccent(tone));

  const status = $derived(
    phase === 'ping' ? t('Measuring the round trip…') : phase === 'download' ? t('Measuring download…') : phase === 'upload' ? t('Measuring upload…') : r ? t('Download') : t('Not measured yet'),
  );
  const left = $derived(
    !running || !phase
      ? ''
      : phase === 'ping'
        ? `${Math.min(PING_COUNT, Math.round((p?.fraction ?? 0) * PING_COUNT))}/${PING_COUNT}`
        : t('{seconds} s left', { seconds: Math.max(0, Math.ceil((1 - (p?.fraction ?? 0)) * PHASE_SECONDS)) }),
  );

  const ORDER: SpeedPhase[] = ['ping', 'download', 'upload'];
  function stateOf(id: SpeedPhase): 'pending' | 'active' | 'done' {
    if (r && !running) return 'done';
    if (!running || !phase) return 'pending';
    const i = ORDER.indexOf(id);
    const j = ORDER.indexOf(phase);
    return i < j ? 'done' : i === j ? 'active' : 'pending';
  }
  const values = $derived({
    ping: r?.pingMs ?? p?.pingMs,
    jitter: r?.jitterMs ?? p?.jitterMs,
    download: r ? r.downMbps : phase === 'download' ? live : p?.downMbps,
    upload: r ? r.upMbps : phase === 'upload' ? live : p?.upMbps,
  });
  const PHASES: { id: SpeedPhase; icon: Component<any>; label: () => string }[] = [
    { id: 'ping', icon: Activity, label: () => t('Round trip') },
    { id: 'download', icon: ArrowDown, label: () => t('Download') },
    { id: 'upload', icon: ArrowUp, label: () => t('Upload') },
  ];

  const server = $derived(r?.server ?? p?.server);
  const grade = $derived(r ? remoteGrade(r.upMbps, r.pingMs) : null);
  const GRADE = {
    good: { badge: 'vn-badge--ok', label: () => t('Good'), detail: () => t('Remote viewing should be smooth, main stream included.') },
    fair: { badge: 'vn-badge--warn', label: () => t('Fair'), detail: () => t('View from outside on the sub stream; main stream for one camera at a time.') },
    weak: { badge: 'vn-badge--danger', label: () => t('Weak'), detail: () => t('Remote viewing will struggle. Ask for a faster upload or a different line.') },
  };

  function errText(e: SpeedErrorCode | ''): string {
    switch (e) {
      case 'offline':
        return t('No internet connection. Check this computer’s network cable or Wi-Fi.');
      case 'timeout':
        return t('The line stopped answering during the test. Try again.');
      case 'server':
        return t('The test server refused this test. Try again in a few minutes.');
      default:
        return '';
    }
  }

  const when = (iso: string) => new Intl.DateTimeFormat(currentLanguage(), { timeStyle: 'short', dateStyle: 'short' }).format(new Date(iso));
  const mb = (b: number) => Math.round(b / 1e6);
</script>

<section class="vn-section">
  <div class="vn-section__head"><Gauge class="vn-ico--lg" /><h2>{t('Internet speed')}</h2></div>
  <p class="app-settings__note">{t('Measures this site’s internet line: the round trip, and how fast it downloads and uploads. Upload decides how many cameras can be watched from outside at once. The test runs against Cloudflare’s public speed service and uses a few hundred MB.')}</p>

  <div class="vn-card sp">
    <div class="sp-main">
      <SpeedGauge size={300} mbps={gaugeMbps} {tone} pulse={running && phase === 'ping'} wobble={running && phase !== 'ping' && live > 0.5} reading={readingView} />
      {#snippet readingView()}
        <div class="sp-reading" aria-live="polite" aria-label="{reading} {unit}">
          <span class="sp-reading__num" class:sp-reading__num--idle={idle}>{reading}</span>
          <span class="sp-reading__unit"><span class="sp-reading__ico" style:border-color={readingColor} style:color={readingColor}><ReadingIcon /></span>{unit}</span>
        </div>
      {/snippet}
      <div class="sp-progress" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow={running ? Math.round((p?.fraction ?? 0) * 100) : undefined}>
        <div class="sp-progress__row" class:sp-progress__row--run={running}><span>{status}</span>{#if running && left}<span class="sp-progress__left">{left}</span>{/if}</div>
        <div class="sp-progress__bar" class:sp-progress__bar--on={running}><span style:width="{running ? (p?.fraction ?? 0) * 100 : 0}%" style:background={readingColor}></span></div>
      </div>
      {#if running}
        <button class="vn-btn vn-btn--lg" onclick={() => app.core && void speedRun.cancel(app.core)}><Square />{t('Stop')}</button>
      {:else}
        <button class="vn-btn vn-btn--primary vn-btn--lg sp-go" disabled={!app.core} onclick={() => app.core && void speedRun.start(app.core)}>
          {#if r || speedRun.error}<RotateCcw />{t('Test again')}{:else}<Play />{t('Start the test')}{/if}
        </button>
      {/if}
      {#if speedRun.error}
        <div class="vn-banner vn-banner--danger sp-err" role="alert"><TriangleAlert /><div>{errText(speedRun.error)}</div></div>
      {/if}
    </div>

    <div class="sp-side">
      <div class="sp-phases">
        {#each PHASES as ph (ph.id)}
          {@const st = stateOf(ph.id)}
          {@const col = PHASE_COLORS[ph.id]}
          {@const v = values[ph.id]}
          <div class="sp-ph sp-ph--{st}" style:--acc={col.accent} style:--wash="linear-gradient(135deg, {col.gradient.map((c, k) => `color-mix(in srgb, ${c} ${st === 'pending' ? 5 : 16 - (8 * k) / (col.gradient.length - 1)}%, transparent) ${(k / (col.gradient.length - 1)) * 100}%`).join(', ')})">
            <span class="sp-ph__label"><ph.icon />{ph.label()}{#if ph.id === 'ping' && values.jitter !== undefined}<small title={t('Jitter')}>(~{fmtMs(values.jitter)} ms)</small>{/if}</span>
            <b>{ph.id === 'ping' ? fmtMs(v) : v === undefined ? '—' : fmtMbps(v)}<small>{ph.id === 'ping' ? 'ms' : 'Mbps'}</small></b>
          </div>
        {/each}
      </div>

      {#if r && grade}
        <div class="sp-remote">
          <div class="sp-remote__head"><b>{t('Viewing from outside')}</b><span class="vn-badge {GRADE[grade].badge}">{GRADE[grade].label()}</span></div>
          <p>{GRADE[grade].detail()}</p>
          <p>{t('The upload carries about {main} main streams (1080p) or {sub} sub streams at once.', { main: streamsFor(r.upMbps, STREAM_MBPS.main), sub: streamsFor(r.upMbps, STREAM_MBPS.sub) })}</p>
          <p class="sp-note">{t('An estimate: 2 Mbps per main stream, 0.5 Mbps per sub stream, with a fifth of the upload kept free.')}{r.pingMs > 150 ? ` ${t('The round trip is slow, so live video may lag.')}` : ''}</p>
        </div>
      {/if}

      {#if server || r}
        <dl class="sp-info">
          <div><dt>{t('Test server')}</dt><dd><Globe />Cloudflare{server?.city ? ` · ${server.city}` : ''}</dd></div>
          {#if server?.publicIp}<div><dt>{t('Public address')}</dt><dd class="vn-mono">{server.publicIp}</dd></div>{/if}
          {#if r?.localIp}<div><dt>{t('This computer')}</dt><dd class="vn-mono">{r.localIp}</dd></div>{/if}
          {#if r}<div><dt>{t('Data used')}</dt><dd class="vn-mono">{mb(r.bytes)} MB</dd></div>{/if}
        </dl>
      {/if}
    </div>
  </div>

  {#if speedRun.history.length > 1}
    <div class="vn-card">
      <table class="sp-hist">
        <thead><tr><th>{t('Time')}</th><th>{t('Round trip')}</th><th>{t('Download')}</th><th>{t('Upload')}</th><th>{t('Data used')}</th></tr></thead>
        <tbody>
          {#each speedRun.history as h (h.at)}
            <tr><td>{when(h.at)}</td><td>{fmtMs(h.pingMs)} ms</td><td>{fmtMbps(h.downMbps)} Mbps</td><td>{fmtMbps(h.upMbps)} Mbps</td><td>{mb(h.bytes)} MB</td></tr>
          {/each}
        </tbody>
      </table>
      <p class="sp-note">{t('The last tests, kept until VNVR closes.')}</p>
    </div>
  {/if}
</section>

<style>
  .sp { display: grid; grid-template-columns: minmax(300px, 380px) minmax(0, 1fr); gap: var(--space-6); align-items: start; }
  .sp-main { display: flex; flex-direction: column; align-items: center; gap: var(--space-3); }
  .sp-reading { display: flex; flex-direction: column; align-items: center; gap: 2px; }
  .sp-reading__num { font-size: 45px; line-height: 54px; letter-spacing: -1px; font-variant-numeric: tabular-nums; color: var(--ink); }
  .sp-reading__num--idle { color: var(--ink-subtle); }
  .sp-reading__unit { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: var(--ink-muted); }
  .sp-reading__ico { display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: 50%; border: 1.5px solid; }
  .sp-reading__ico :global(svg) { width: 12px; height: 12px; stroke-width: 2.25; }
  .sp-progress { align-self: stretch; display: flex; flex-direction: column; gap: var(--space-2); }
  .sp-progress__row { display: flex; justify-content: center; gap: var(--space-3); font-size: 13px; color: var(--ink-muted); }
  .sp-progress__row--run { justify-content: space-between; }
  .sp-progress__left { font-variant-numeric: tabular-nums; }
  .sp-progress__bar { height: 6px; border-radius: 3px; background: var(--bg-200); overflow: hidden; opacity: 0; }
  .sp-progress__bar--on { opacity: 1; }
  .sp-progress__bar span { display: block; height: 100%; border-radius: 3px; transition: width .25s linear; }
  .sp-go { min-width: 200px; justify-content: center; }
  .sp-err { align-self: stretch; }
  .sp-side { display: flex; flex-direction: column; gap: var(--space-4); }
  .sp-phases { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-3); }
  .sp-ph { position: relative; display: flex; flex-direction: column; align-items: center; gap: 4px; padding: var(--space-4) var(--space-2); border-radius: var(--radius-lg); border: 1px solid var(--line-100); background: var(--wash), var(--bg-100); }
  .sp-ph--active { border: 2px solid var(--acc); padding: calc(var(--space-4) - 1px) calc(var(--space-2) - 1px); }
  .sp-ph__label { display: inline-flex; align-items: center; gap: 5px; font-size: 11.5px; font-weight: 600; letter-spacing: .04em; text-transform: uppercase; color: var(--ink-muted); }
  .sp-ph__label :global(svg) { width: 14px; height: 14px; stroke-width: 2; color: var(--acc); }
  .sp-ph--pending .sp-ph__label :global(svg) { color: var(--ink-subtle); }
  .sp-ph__label small { font-size: 10.5px; font-weight: 500; letter-spacing: 0; text-transform: none; color: var(--ink-subtle); }
  .sp-ph b { font-size: 26px; font-weight: 600; font-variant-numeric: tabular-nums; color: var(--ink); }
  .sp-ph--pending b { color: var(--ink-subtle); }
  .sp-ph b small { margin-left: 4px; font-size: 12px; font-weight: 500; color: var(--ink-muted); }
  .sp-info { margin: 0; display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-6); font-size: 13px; }
  .sp-info div { display: flex; flex-direction: column; gap: 2px; }
  .sp-info dt { color: var(--ink-muted); font-size: 12px; }
  .sp-info dd { margin: 0; display: inline-flex; align-items: center; gap: 6px; }
  .sp-info dd :global(svg) { width: 14px; height: 14px; color: var(--ink-muted); }
  .sp-remote { display: flex; flex-direction: column; gap: 6px; padding: var(--space-3) var(--space-4); border-radius: var(--radius-md); background: var(--bg-200); }
  .sp-remote__head { display: flex; align-items: center; gap: var(--space-2); }
  .sp-remote p { margin: 0; font-size: 14px; }
  .sp-note { margin: 0; font-size: 12px !important; color: var(--ink-muted); }
  .sp-hist { width: 100%; border-collapse: collapse; font-size: 13px; font-variant-numeric: tabular-nums; }
  .sp-hist th { text-align: left; font-weight: 500; color: var(--ink-muted); padding: 6px 8px; border-bottom: 1px solid var(--line-200); }
  .sp-hist td { padding: 6px 8px; border-bottom: 1px solid var(--line-100); }
  @media (max-width: 900px) { .sp { grid-template-columns: 1fr; } }
</style>
