<script lang="ts">
  // Settings > Storage: what pictures and recordings take on this computer, a
  // way to look at each kind of picture, and clearing them.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { clockLabel } from '../lib/dates.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { forgetPictures } from '../lib/event-pictures.ts';
  import { bytesText } from '../lib/cloud.ts';
  import { amount, clearBefore, diskParts, pictureKindLabel, sum, toClear, type DiskPart } from '../lib/storage.ts';
  import { PICTURE_AGES, PICTURE_KINDS, type PictureFolder as Folder, type PictureKind, type RecordingConfig, type StorageInfo } from '../core/index.ts';
  import PictureFolder from './PictureFolder.svelte';
  import RecordingFolder from './RecordingFolder.svelte';
  import Dialog from './Dialog.svelte';
  import ChartPie from '@lucide/svelte/icons/chart-pie';
  import Images from '@lucide/svelte/icons/images';
  import FolderOpen from '@lucide/svelte/icons/folder-open';
  import Film from '@lucide/svelte/icons/film';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let info = $state.raw<StorageInfo | null>(null);
  let unavailable = $state(false);
  let error = $state('');

  let timer: ReturnType<typeof setTimeout> | undefined;
  let gone = false;
  async function load(refresh = false) {
    clearTimeout(timer);
    try {
      const was = info;
      const next = await app.core!.storage(refresh);
      if (gone) return;
      if (was?.clearing && !next.clearing && next.cleared) ended(next.cleared);
      // While it measures again the last numbers stay on screen.
      info = next;
      error = '';
      if (next.measuring || next.clearing) timer = setTimeout(() => void load(), 700);
    } catch (e) {
      if (gone) return;
      if (info) error = errorText(e);
      else unavailable = true;
    }
  }
  $effect(() => {
    if (!app.core) return;
    gone = false;
    untrack(() => void load());
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  });

  // Where recordings go; none on a service without a recorder.
  let rc = $state.raw<RecordingConfig | null>(null);
  $effect(() => {
    if (!app.core) return;
    app.core.getRecordingConfig().then((c) => (rc = c), () => (rc = null));
  });

  // Where pictures go; none on a service from before they could be moved.
  let pf = $state.raw<Folder | null>(null);
  $effect(() => {
    if (!app.core) return;
    app.core.pictureFolder().then((f) => (pf = f), () => (pf = null));
  });

  function ended(c: NonNullable<StorageInfo['cleared']>) {
    forgetPictures();
    if (c.error || c.failed) toast(t('Some pictures could not be deleted. Try again.'), { kind: 'danger' });
    else toast(t('Deleted: {amount}', { amount: amount(c) }));
  }

  const measured = $derived(info?.measuredAt ? info : null);
  const bars = $derived(measured && diskParts(measured));
  const pictures = $derived(measured ? sum(measured.pictures) : null);
  const recordings = $derived(measured ? sum(measured.recordings) : null);

  const partLabel = (id: DiskPart['id']) =>
    id === 'pictures' ? t('Pictures') : id === 'recordings' ? t('Recordings') : id === 'saved' ? t('Saved clips and pictures') : t('Other files');

  function about(k: PictureKind): string {
    switch (k) {
      case 'events':
        return t('Motion, people, vehicles and other events.');
      case 'objects':
        return t('Used to search by colour.');
      case 'plates':
        return t('Also shown in the vehicle log.');
      case 'violations':
        return t('Confirmed violations keep their pictures.');
      case 'scan':
        return t('Results of Search with AI.');
      default:
        return t('Each time a known person was seen. Not the pictures you added for them.');
    }
  }

  function look(k: PictureKind) {
    if (k === 'events') app.follow(() => (app.page = 'events'));
    else if (k === 'violations') {
      app.aiVehicleTab = 'rules';
      app.openAI('vehicles');
    } else if (k === 'people') app.openPeople();
    else app.openPlaybackSearch(k === 'plates' ? 'plate' : k === 'objects' ? 'color' : 'objects');
  }

  // The dialog: which kinds, how old, and exactly what goes.
  let open = $state(false);
  let chosen = $state<PictureKind[]>([]);
  let days = $state(0);
  let busy = $state(false);
  let clearError = $state('');
  const going = $derived(measured ? toClear(measured.pictures, chosen, days) : null);
  const keptOf = (k: PictureKind) => (chosen.includes(k) ? (measured?.pictures.find((u) => u.kind === k)?.kept.count ?? 0) : 0);

  function ask(kinds: readonly PictureKind[]) {
    chosen = kinds.filter((k) => measured && toClear(measured.pictures, [k], 0).count);
    days = 0;
    clearError = '';
    open = true;
  }

  async function clear() {
    if (!measured || !going?.count) return;
    busy = true;
    clearError = '';
    try {
      info = await app.core!.clearPictures([...chosen], clearBefore(measured, days));
      open = false;
      void load();
    } catch (e) {
      clearError = errorText(e);
    } finally {
      busy = false;
    }
  }
  const ageLabel = (d: number) => (d ? t('{count, plural, one {Older than # day} other {Older than # days}}', { count: d }) : t('All pictures'));
</script>

{#snippet bar(parts: DiskPart[], disk: { free: number; total: number })}
  <div class="app-disk">
    <div class="app-disk__bar" aria-hidden="true">
      {#each parts as p (p.id)}<span class="st-part st-part--{p.id}" style:width="{p.share}%"></span>{/each}
    </div>
    <div class="app-disk__legend">
      {#each parts as p (p.id)}<span><i class="app-disk__key st-part--{p.id}"></i>{partLabel(p.id)}: {bytesText(p.bytes)}</span>{/each}
      <span class="app-spacer"></span>
      <b>{t('{free} free of {total}', { free: bytesText(disk.free), total: bytesText(disk.total) })}</b>
    </div>
  </div>
{/snippet}

{#if unavailable}
  <section class="vn-section"><div class="vn-card"><p class="app-settings__note">{t('Storage is not available with this VNVR service.')}</p></div></section>
{:else}
  <section class="vn-section">
    <div class="vn-section__head"><ChartPie class="vn-ico--lg" /><h2>{t('Disk space')}</h2></div>
    <div class="vn-card">
      {#if measured && bars}
        {#if bars.recording && measured.recordingDisk}
          <b class="st-disk">{t('Disk with the pictures')}</b>
          {@render bar(bars.main, measured.disk)}
          <b class="st-disk">{t('Disk with the recordings')}</b>
          {@render bar(bars.recording, measured.recordingDisk)}
        {:else}
          {@render bar(bars.main, measured.disk)}
        {/if}
      {/if}
      <div class="app-inline" role="status">
        <button class="vn-btn" disabled={!info || info.measuring || !!info.clearing} onclick={() => void load(true)}>
          {#if !info || info.measuring}<LoaderCircle class="app-spin" />{t('Measuring…')}{:else}<RefreshCw />{t('Measure again')}{/if}
        </button>
        {#if measured && !info?.measuring}<span class="app-settings__note">{t('Measured at {time}', { time: clockLabel(measured.measuredAt!, currentLanguage()) })}</span>{/if}
      </div>
      {#if error || info?.error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error || t('The folders could not be measured. Try again.')}</div></div>{/if}
    </div>
  </section>

  {#if rc}
    <section class="vn-section">
      <div class="vn-section__head"><FolderOpen class="vn-ico--lg" /><h2>{t('Where recordings go')}</h2></div>
      <div class="vn-card">
        <RecordingFolder config={rc} onchange={(c) => { rc = c; void load(true); }} />
      </div>
    </section>
  {/if}

  {#if pf}
    <section class="vn-section">
      <div class="vn-section__head"><Images class="vn-ico--lg" /><h2>{t('Where pictures go')}</h2></div>
      <div class="vn-card">
        <PictureFolder folder={pf} onchange={(f) => { pf = f; void load(true); }} />
      </div>
    </section>
  {/if}

  {#if measured && pictures && recordings}
    <section class="vn-section">
      <div class="vn-section__head"><Images class="vn-ico--lg" /><h2>{t('Pictures')}</h2><span class="app-spacer"></span><span class="st-sum">{amount(pictures)}</span></div>
      <div class="vn-card">
        {#if info?.clearing}
          <div class="vn-banner st-busy" role="status"><LoaderCircle class="app-spin" /><div>{t('Deleting pictures… {amount} so far.', { amount: amount(info.clearing) })}</div></div>
        {/if}
        <div>
          {#each measured.pictures as u (u.kind)}
            <div class="vn-row">
              <div class="vn-row__main"><b>{pictureKindLabel(u.kind)}</b><span>{about(u.kind)}</span></div>
              <span class="st-amount">{amount(u)}</span>
              <button class="vn-btn vn-btn--ghost" onclick={() => look(u.kind)} aria-label={t('See pictures: {name}', { name: pictureKindLabel(u.kind) })}>{t('See pictures')}</button>
              <button class="vn-btn vn-btn--ghost" disabled={!u.ages[0].count || !!info?.clearing} onclick={() => ask([u.kind])} aria-label={t('Clean up: {name}', { name: pictureKindLabel(u.kind) })}>{t('Clean up')}</button>
            </div>
          {/each}
        </div>
        <div class="st-foot">
          <p class="app-settings__note">{t('Pictures older than 30 days are deleted automatically, except those of confirmed violations.')}</p>
          <button class="vn-btn vn-btn--soft" disabled={!toClear(measured.pictures, PICTURE_KINDS, 0).count || !!info?.clearing} onclick={() => ask(PICTURE_KINDS)}>{t('Clean up pictures')}</button>
        </div>
      </div>
    </section>

    <section class="vn-section">
      <div class="vn-section__head"><Film class="vn-ico--lg" /><h2>{t('Video')}</h2></div>
      <div class="vn-card">
        <div>
          {#each ['continuous', 'event'] as const as k (k)}
            {@const r = measured.recordings.find((x) => x.trigger === k)}
            <div class="vn-row">
              <div class="vn-row__main"><b>{k === 'event' ? t('Recordings around events') : t('Continuous recordings')}</b><span>{t('Recorded on this computer.')}</span></div>
              <span class="st-amount">{r?.count ? `${t('{count, plural, one {# file} other {# files}}', { count: r.count })} · ${bytesText(r.bytes)}` : t('None')}</span>
            </div>
          {/each}
          <div class="vn-row">
            <div class="vn-row__main"><b>{t('Saved clips and pictures')}</b><span>{t('Saved by you with Record and Snapshot. VNVR never deletes them.')}</span></div>
            <span class="st-amount">{measured.saved.count ? `${t('{count, plural, one {# file} other {# files}}', { count: measured.saved.count })} · ${bytesText(measured.saved.bytes)}` : t('None')}</span>
          </div>
        </div>
        <div class="st-foot">
          <p class="app-settings__note">{t('How long recordings are kept is set in Recording settings.')}</p>
          <button class="vn-btn vn-btn--ghost" onclick={() => app.openSettings('recording')}>{t('Open recording settings')}</button>
        </div>
      </div>
    </section>
  {/if}
{/if}

<Dialog {open} title={t('Clean up pictures')} onclose={() => (open = false)}>
  {#if measured && going}
    <label class="st-field"><b>{t('Which pictures')}</b>
      <select class="vn-input" value={String(days)} onchange={(e) => (days = Number(e.currentTarget.value))}>
        {#each PICTURE_AGES as d (d)}<option value={String(d)}>{ageLabel(d)}</option>{/each}
      </select>
    </label>
    <div class="st-kinds" role="group" aria-label={t('Kinds')}>
      {#each measured.pictures as u (u.kind)}
        {@const n = toClear(measured.pictures, [u.kind], days)}
        <label class="st-kind">
          <input type="checkbox" bind:group={chosen} value={u.kind} disabled={!u.ages[0].count} />
          <span class="st-kind__name">{pictureKindLabel(u.kind)}</span>
          <span class="st-amount">{amount(n)}</span>
        </label>
      {/each}
    </div>
    <div class="vn-banner" class:vn-banner--danger={going.count > 0} role="status" aria-live="polite">
      <TriangleAlert />
      <div>{#if going.count}<b>{t('Will be deleted: {amount}.', { amount: amount(going) })}</b> {t('This cannot be undone.')}{:else}{t('Nothing to delete with this choice.')}{/if}</div>
    </div>
    <div>
      <b class="st-kept">{t('What stays')}</b>
      <ul class="app-confirm-list">
        <li>{t('Events, plates read, counts, visits and violations stay in the lists, without a picture.')}</li>
        <li>{t('Recordings, saved clips and settings are not touched. Neither are the pictures added to recognise people.')}</li>
        {#if keptOf('violations')}<li>{t('{count, plural, one {# picture of a confirmed violation is kept.} other {# pictures of confirmed violations are kept.}}', { count: keptOf('violations') })}</li>{/if}
        {#if keptOf('people')}<li>{t('{count, plural, one {# face that waits for your answer is kept.} other {# faces that wait for your answer are kept.}}', { count: keptOf('people') })}</li>{/if}
        <li>{t('Backups made earlier keep their copy of the event pictures, if they include pictures.')}</li>
      </ul>
    </div>
    {#if clearError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{clearError}</div></div>{/if}
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (open = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy || !going?.count} onclick={() => void clear()}>{t('{count, plural, one {Delete # picture} other {Delete # pictures}}', { count: going?.count ?? 0 })}</button>
  {/snippet}
</Dialog>

<style>
  .st-part--pictures { background: #a78bfa; }
  .st-part--recordings { background: var(--brand); }
  .st-part--saved { background: #14b8a6; }
  .st-part--other { background: color-mix(in srgb, var(--ink-subtle) 55%, transparent); }
  .st-disk { font-size: 13px; font-weight: 600; }
  .st-sum { font-size: 13px; color: var(--ink-muted); font-variant-numeric: tabular-nums; }
  .st-amount { flex: none; font-size: 13px; color: var(--ink); font-variant-numeric: tabular-nums; text-align: right; }
  .st-foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); padding-top: var(--space-3); border-top: 1px solid var(--line-100); }
  .st-busy { align-items: center; background: var(--brand-soft); }
  .st-field { display: grid; gap: var(--space-2); font-size: 13px; }
  .st-kinds { display: grid; }
  .st-kind { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-2) 0; border-top: 1px solid var(--line-100); font-size: 14px; }
  .st-kind:first-child { border-top: 0; }
  .st-kind input { flex: none; width: 16px; height: 16px; margin: 0; }
  .st-kind__name { flex: 1; min-width: 0; }
  .st-kept { font-size: 13px; }
</style>
