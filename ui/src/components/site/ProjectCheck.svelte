<script lang="ts">
  // Check before leaving: every device of the project is asked, nothing is
  // changed, and the result is kept with the project.
  import { onDestroy } from 'svelte';
  import Dialog from '../Dialog.svelte';
  import Diagnose from './field/Diagnose.svelte';
  import Survey from './field/Survey.svelte';
  import RiskDialog, { type Risk } from './field/RiskDialog.svelte';
  import { app } from '../../lib/app.svelte.ts';
  import { t, currentLanguage } from '../../lib/i18n.svelte.ts';
  import { dayLabel, clockLabel as timeLabel } from '../../lib/dates.ts';
  import { toast } from '../../lib/toast.svelte.ts';
  import { channelLevel, clockLevel, deviceLevel, footageLevel, passwordLevel, toLookAt, type CheckResult, type CheckRun, type Checked } from '../../lib/installer-shared/diag/check.ts';
  import type { Doc } from '../../lib/installer-shared/records/types.ts';
  import { site, type SiteDevice } from '../../lib/site/store.svelte.ts';
  import { addressOf, failText, levelBadge, levelLabel, reason } from './field/text.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';

  let { projectId }: { projectId: string } = $props();

  const AT_ONCE = 3;
  const own = $derived(site.data.devices.filter((d) => d.projectId === projectId && !d.mine && !d.removedAt));

  let last = $state<Doc<CheckRun> | null>(null);
  let results = $state<Record<string, CheckResult>>({});
  let running = $state(false);
  let ran = $state(false);
  let diagnosing = $state<SiteDevice | null>(null);
  let ask = $state<Risk | null>(null);
  let alive = true;
  onDestroy(() => (alive = false));

  $effect(() => {
    const id = projectId;
    last = null;
    ran = false;
    void app.core!
      .site<{ documents: Doc<CheckRun>[] }>('doc.list', { projectId: id })
      .then((r) => {
        if (id === projectId) last = r.documents.find((d) => d.kind === 'check') ?? null;
      })
      .catch((e) => toast(failText(e), { kind: 'danger' }));
  });

  // What is being run; otherwise the last saved run.
  const shown = $derived<Checked[]>(
    running || ran ? own.filter((d) => results[d.id]).map((d) => ({ deviceId: d.id, name: d.name, result: results[d.id] })) : (last?.data.devices ?? []),
  );
  const at = $derived(last ? `${dayLabel(last.at, currentLanguage())} ${timeLabel(last.at, currentLanguage())}` : '');
  const looks = $derived(toLookAt({ devices: shown }));

  async function run() {
    const project = projectId;
    running = true;
    results = {};
    const queue = [...own];
    const still = () => alive && project === projectId;
    await Promise.all(
      Array.from({ length: AT_ONCE }, async () => {
        for (let d = queue.shift(); d && still(); d = queue.shift()) {
          const id = d.id;
          const r = await app.core!
            .site<CheckResult>('field.check', { deviceId: id })
            .catch((): CheckResult => ({ reachable: false, code: 'failed', channels: 0, online: 0, offline: [], footage: 0, searched: 0, password: '' }));
          if (still()) results = { ...results, [id]: r };
        }
      }),
    );
    // Left half way: a partial run is not the project's result.
    if (!still()) return;
    const devices = own.filter((d) => results[d.id]).map((d) => ({ deviceId: d.id, name: d.name, result: results[d.id] }));
    ran = true;
    running = false;
    try {
      last = await app.core!.site<Doc<CheckRun>>('doc.save', { projectId: project, kind: 'check', data: { devices: $state.snapshot(devices) } });
    } catch (e) {
      toast(failText(e), { kind: 'danger' });
    }
  }

  function clockText(r: CheckResult): string {
    if (!r.clock) return t('The device does not tell its time');
    if (r.clock.zoneDiffers) return t('Another time zone than this computer');
    const s = Math.abs(r.clock.driftSeconds);
    return s <= 60 ? t('In step with this computer') : t('{count, plural, one {Off by # minute} other {Off by # minutes}}', { count: Math.round(s / 60) });
  }

  const syncClock = (d: SiteDevice) =>
    (ask = {
      title: t('Set the device clock?'),
      lines: [`${d.name} (${addressOf(d)})`, t('Its time is set to this computer’s time.')],
      risk: t('Recordings around the change may overlap or leave a gap in the timeline.'),
      ok: t('Set clock'),
      run: () => {
        void app.core!
          .site('field.clockSync', { deviceId: d.id })
          .then(() => toast(t('Clock set. Run the check again.')))
          .catch((e) => toast(failText(e), { kind: 'danger' }));
      },
    });

  const rows = (r: CheckResult) => [
    { label: t('Channels with video'), detail: [`${r.online}/${r.channels}`, r.offline.join(', ')].filter(Boolean).join(' · '), level: channelLevel(r) },
    { label: t('Recording in the last hour'), detail: r.searched ? t('{ok} of {count} channels have recordings', { ok: r.footage, count: r.searched }) : t('This device cannot be searched: look at it yourself'), level: footageLevel(r) },
    { label: t('Device time'), detail: clockText(r), level: clockLevel(r) },
    { label: t('Password'), detail: r.password === 'default' ? t('Still the factory password') : r.password === 'weak' ? t('Easy to guess') : t('Not a factory or common password'), level: passwordLevel(r) },
  ];
</script>

<section class="vn-section">
  <div class="vn-section__head"><h2>{t('Check before leaving')}</h2></div>
  <p class="app-inspector__note">{t('Channels with video, recording in the last hour, the device clock and the password. Nothing is changed.')}</p>
  {#if own.length}
    <div class="app-actions">
      <button class="vn-btn vn-btn--primary" disabled={running} onclick={run}>
        {#if running}<LoaderCircle class="app-spin" />{t('Checking…')}{:else}<RefreshCw />{last || ran ? t('Check again') : t('Start the check')}{/if}
      </button>
    </div>
  {:else}
    <p>{t('No devices yet.')}</p>
  {/if}
  {#if running}
    <p role="status">{t('{done} of {count} devices checked', { done: shown.length, count: own.length })}</p>
  {:else if shown.length}
    <p role="status">{[at, looks ? t('{count, plural, one {# device needs a look} other {# devices need a look}}', { count: looks }) : t('Everything passed'), t('Saved to the project.')].filter(Boolean).join(' · ')}</p>
  {/if}
  {#each shown as { deviceId, name, result: r } (deviceId)}
    {@const d = own.find((x) => x.id === deviceId)}
    <div class="vn-card">
      <div class="vn-card__title">{name}<span class="app-spacer"></span><span class="vn-badge {levelBadge(deviceLevel(r))}">{levelLabel(deviceLevel(r))}</span></div>
      <div>
        {#if !r.reachable}
          <div class="vn-row"><div class="vn-row__main"><b>{t('Connection')}</b><span>{reason(r.code)}</span></div></div>
        {:else}
          {#each rows(r) as row (row.label)}
            <div class="vn-row">
              <div class="vn-row__main"><b>{row.label}</b><span>{row.detail}</span></div>
              <span class="vn-badge {levelBadge(row.level)}">{levelLabel(row.level)}</span>
            </div>
          {/each}
        {/if}
      </div>
      {#if d && deviceLevel(r) !== 'ok'}
        <div class="app-actions">
          {#if r.reachable && r.clock && clockLevel(r) !== 'ok' && d.link !== 'p2p'}<button class="vn-btn" onclick={() => syncClock(d)}>{t('Set the clock')}</button>{/if}
          <button class="vn-btn vn-btn--soft" onclick={() => (diagnosing = d)}>{t('Diagnose')}</button>
        </div>
      {/if}
    </div>
  {/each}
</section>

<section class="vn-section">
  <div class="vn-section__head"><h2>{t('Wi-Fi survey')}</h2></div>
  <div class="vn-card"><Survey {projectId} /></div>
</section>

<Dialog open={!!diagnosing} title={diagnosing?.name ?? ''} onclose={() => (diagnosing = null)}>
  {#if diagnosing}<Diagnose device={diagnosing} />{/if}
</Dialog>
<RiskDialog bind:ask />
