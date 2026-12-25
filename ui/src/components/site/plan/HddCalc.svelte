<script lang="ts">
  // How much disk a recorder needs.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { HDD_RESERVE, hddNeed, type HddInput } from '../../../lib/installer-shared/calc/hdd.ts';
  import Stepper from './Stepper.svelte';
  import { formatNumber } from './number.ts';

  let input = $state<HddInput>({ cameras: 8, mbps: 4, days: 15, hoursPerDay: 24 });
  const r = $derived(hddNeed(input));
</script>

<div class="vn-card">
  <h2 class="vn-card__title">{t('Disk calculator')}</h2>
  <div aria-live="polite">
    <p class="muted">{t('Disk space needed')}</p>
    <p class="vn-text-display">{formatNumber(r.diskTb, 2)} TB</p>
    <p>{t('Suggested: {count} × {size} TB disk', { count: r.disk.count, size: r.disk.sizeTb })}</p>
    {#if r.disk.count > 1}<p class="warn">{t('Check how many disks the recorder takes and the largest size it supports.')}</p>{/if}
  </div>
  <Stepper label={t('Number of cameras')} value={input.cameras} min={1} max={256} onchange={(v) => (input.cameras = v)} />
  <Stepper label={t('Mbps per camera')} value={input.mbps} step={0.5} min={0.5} max={50} decimals={1} onchange={(v) => (input.mbps = v)} />
  <Stepper label={t('Days to keep')} value={input.days} step={5} min={1} max={365} onchange={(v) => (input.days = v)} />
  <Stepper label={t('Hours recorded per day')} value={input.hoursPerDay} min={1} max={24} onchange={(v) => (input.hoursPerDay = v)} />
  <div>
    <h3 class="vn-text-heading">{t('Assumptions')}</h3>
    <p class="muted">{t('Recorded data: {tb} TB, plus {percent}% of the disk left free.', { tb: formatNumber(r.recordedTb, 2), percent: Math.round(HDD_RESERVE * 100) })}</p>
    <p class="muted">{t('1 TB is 1,000 billion bytes, as disks are sold.')}</p>
    <p class="muted">{t('Every camera records at a steady bitrate, sound included. Use the bitrate set on the camera, main stream.')}</p>
    <p class="muted">{t('Recording on motion only, or H.265+, usually needs less. This is an estimate.')}</p>
  </div>
</div>

<style>
  h2, h3, p { margin: 0; }
  p + p { margin-top: var(--space-1); }
  h3 { margin-bottom: var(--space-2); }
  .muted { font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .warn { font-size: 13px; line-height: 18px; color: var(--warn); }
</style>
