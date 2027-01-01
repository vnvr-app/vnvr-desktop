<script lang="ts">
  // The clips and recordings on the user's storage: watch, save, delete.
  // Works on a new computer too: connect the storage and read it again.
  import { onMount } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { RpcError } from '../core/client.ts';
  import { ErrorCode } from '../core/types.ts';
  import { formatBytes } from '../lib/ai.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { revealLabel } from '../lib/reveal.ts';
  import { revealPath } from '../core/index.ts';
  import { isWeb } from '../core/platform.ts';
  import { webDownload } from '../core/web.ts';
  import { DRIVE_NAMES, fileLabel } from '../lib/offsite.ts';
  import type { BackupDriveKind, BackupInfo, OffsiteFile, OffsiteInfo, OffsiteQuery } from '../core/index.ts';
  import BackHead from './BackHead.svelte';
  import BackupDrives from './BackupDrives.svelte';
  import Dialog from './Dialog.svelte';
  import Film from '@lucide/svelte/icons/film';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    backup: BackupInfo;
    onbackup: (i: BackupInfo) => void;
    info: OffsiteInfo;
    onchange: (i: OffsiteInfo) => void;
    onback: () => void;
  }
  let { backup, onbackup, info, onchange, onback }: Props = $props();

  const PAGE = 1000;
  function errText(e: unknown): string {
    const err = RpcError.from(e);
    return (err.code === ErrorCode.Invalid || err.code === ErrorCode.NotFound) && !/^Invalid parameters/.test(err.message) ? t(err.message) : errorText(e);
  }
  const drive = $derived(info.config.drive);
  const ready = $derived((backup.clouds ?? []).some((c) => c.kind === drive && c.connected && !c.reconnect));

  let files = $state<OffsiteFile[] | null>(null);
  let error = $state('');
  let day = $state('');
  let camera = $state('');
  let busy = $state('');
  let run = 0;

  async function load() {
    const mine = ++run;
    error = '';
    if (!ready) { files = null; return; }
    const q: OffsiteQuery = { limit: PAGE };
    if (day) {
      const from = new Date(`${day}T00:00:00`);
      const to = new Date(from);
      to.setDate(to.getDate() + 1);
      Object.assign(q, { from: from.toISOString(), to: to.toISOString() });
    }
    if (camera) {
      const i = camera.lastIndexOf(':');
      Object.assign(q, { deviceId: camera.slice(0, i), channel: Number(camera.slice(i + 1)) });
    }
    try {
      const l = await app.core!.offsiteFiles(q);
      if (mine === run) files = l;
    } catch (e) {
      if (mine === run) { error = errText(e); files = []; }
    }
  }
  $effect(() => {
    void ready; void drive; void day; void camera;
    void load();
  });

  async function pick(k: BackupDriveKind) {
    if (info.config.enabled) return;
    try {
      // Off, so choosing where to look sends nothing.
      onchange(await app.core!.setOffsite({ ...$state.snapshot(info.config), drive: k }));
      await scan();
    } catch (e) {
      error = errText(e);
    }
  }

  let found = $state('');
  async function scan() {
    busy = 'scan';
    error = found = '';
    try {
      const { added } = await app.core!.scanOffsite();
      found = added ? t('{count, plural, one {# more file} other {# more files}} found.', { count: added }) : t('Nothing new was found.');
      await load();
    } catch (e) {
      error = errText(e);
    } finally {
      busy = '';
    }
  }

  const locked = $derived(!!files?.some((f) => f.locked));
  let password = $state('');
  async function unlock() {
    busy = 'unlock';
    error = '';
    try {
      await app.core!.unlockOffsite(password);
      password = '';
      await load();
    } catch (e) {
      error = errText(e);
    } finally {
      busy = '';
    }
  }

  let playing = $state<{ file: OffsiteFile; url: string } | null>(null);
  async function play(f: OffsiteFile) {
    busy = `play${f.id}`;
    error = '';
    try {
      const { url } = await app.core!.openOffsite(f.id);
      playing = { file: f, url };
    } catch (e) {
      error = errText(e);
    } finally {
      busy = '';
    }
  }
  async function save(f: OffsiteFile) {
    busy = `save${f.id}`;
    error = '';
    try {
      const { path } = await app.core!.saveOffsite(f.id);
      if (isWeb) await webDownload(path);
      else toast(t('Saved to {path}', { path }), { action: { label: revealLabel(), run: () => void revealPath(path).catch(() => undefined) } });
    } catch (e) {
      error = errText(e);
    } finally {
      busy = '';
    }
  }

  let picked = $state<number[]>([]);
  let deleting = $state(false);
  const chosen = $derived((files ?? []).filter((f) => picked.includes(f.id)));
  async function remove() {
    busy = 'delete';
    error = '';
    try {
      await app.core!.deleteOffsite(chosen.map((f) => f.id));
      picked = [];
    } catch (e) {
      error = errText(e);
    } finally {
      busy = '';
      deleting = false;
    }
    await load();
  }

  const fmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' }));
  const when = (iso: string) => fmt.format(new Date(iso));
  const secs = (f: OffsiteFile) => Math.max(0, Math.round((Date.parse(f.end) - Date.parse(f.start)) / 1000));
  const length = (f: OffsiteFile) => (secs(f) < 90 ? t('{n} s', { n: secs(f) }) : t('{n} min', { n: Math.round(secs(f) / 60) }));
  const cameras = $derived(info.cameras);

  let top = $state<HTMLElement>();
  onMount(() => top?.scrollIntoView({ block: 'start' }));
</script>

<section class="vn-section" bind:this={top}>
  <BackHead title={t('Recordings on the storage')} icon={Film} back={t('Backup')} {onback} />

  {#if !ready}
    <div class="vn-card vn-col sr-gap">
      <p class="app-settings__note">{info.config.enabled ? t('The storage is not connected. Sign in to it again below.') : t('Connect the storage that holds your recordings. Looking at it sends nothing.')}</p>
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
      <BackupDrives info={backup} onchange={onbackup} pick={{ value: drive, onpick: (k) => void pick(k) }} />
    </div>
  {:else}
    <div class="vn-card vn-col sr-gap">
      <div class="sr-tools">
        <span class="vn-badge">{drive ? DRIVE_NAMES[drive] : ''}</span>
        <select class="vn-input" aria-label={t('Camera')} bind:value={camera}>
          <option value="">{t('All cameras')}</option>
          {#each cameras as c (`${c.deviceId}:${c.channel}`)}<option value={`${c.deviceId}:${c.channel}`}>{c.name}</option>{/each}
        </select>
        <input class="vn-input sr-day" type="date" aria-label={t('Day')} bind:value={day} />
        {#if day || camera}<button class="vn-btn vn-btn--ghost" onclick={() => { day = camera = ''; }}>{t('Clear filters')}</button>{/if}
        <span class="app-spacer"></span>
        <button class="vn-btn vn-btn--secondary" disabled={!!busy} onclick={scan}>{busy === 'scan' ? t('Reading the storage…') : t('Read the storage again')}</button>
      </div>
      <p class="app-settings__note">{t('On a new or restored computer, press “Read the storage again” to find files sent before.')}</p>
      {#if found}<p class="app-settings__note" role="status">{found}</p>{/if}
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
      {#if locked}
        <form class="sr-unlock" onsubmit={(e) => { e.preventDefault(); void unlock(); }}>
          <span class="app-settings__note">{t('Some files are encrypted by another computer. Enter its encryption password to watch them.')}</span>
          <div class="app-inline">
            <input class="vn-input" type="password" autocomplete="off" aria-label={t('Encryption password')} placeholder={t('Encryption password')} bind:value={password} />
            <button class="vn-btn vn-btn--secondary" disabled={!password || !!busy}>{t('Unlock')}</button>
          </div>
        </form>
      {/if}

      {#if !files}
        <p class="app-settings__note">{t('Loading…')}</p>
      {:else if !files.length}
        <p class="app-settings__note">{day || camera ? t('Nothing matches these filters.') : t('No recordings there yet.')}</p>
      {:else}
        <ul class="sr-list">
          {#each files as f (f.id)}
            <li>
              <input type="checkbox" aria-label={t('Select {name}', { name: when(f.start) })} disabled={!f.mine} checked={picked.includes(f.id)}
                onchange={(e) => (picked = e.currentTarget.checked ? [...picked, f.id] : picked.filter((x) => x !== f.id))} />
              <span class="sr-text">
                <b>{f.camera || t('Encrypted')}</b>
                <small>{when(f.start)}{f.locked ? '' : ` · ${length(f)} · ${fileLabel(f)}`} · {formatBytes(f.size)}{f.mine ? '' : ` · ${t('sent by {name}', { name: f.computer })}`}</small>
              </span>
              <button class="vn-btn vn-btn--ghost" disabled={f.locked || !!busy} onclick={() => play(f)}>{busy === `play${f.id}` ? t('Loading…') : t('Watch')}</button>
              <button class="vn-btn vn-btn--ghost" disabled={f.locked || !!busy} onclick={() => save(f)}>{busy === `save${f.id}` ? t('Downloading…') : t('Download')}</button>
            </li>
          {/each}
        </ul>
        {#if files.length >= PAGE}<p class="app-settings__note">{t('Only the newest {n} are listed. Choose a day to see older ones.', { n: PAGE })}</p>{/if}
        {#if chosen.length}
          <div class="app-inline">
            <button class="vn-btn vn-btn--danger" disabled={!!busy} onclick={() => (deleting = true)}>{t('Delete selected ({n})', { n: chosen.length })}</button>
            <button class="vn-btn vn-btn--ghost" onclick={() => (picked = [])}>{t('Select none')}</button>
          </div>
        {/if}
      {/if}
    </div>
  {/if}
</section>

<Dialog open={!!playing} size="lg" title={playing ? `${playing.file.camera} · ${when(playing.file.start)}` : ''} onclose={() => (playing = null)}>
  {#if playing}
    <!-- svelte-ignore a11y_media_has_caption -->
    <video class="sr-video" src={playing.url} controls autoplay playsinline></video>
  {/if}
</Dialog>

<Dialog open={deleting} size="sm" title={t('Delete from the storage?')} onclose={() => (deleting = false)}>
  <ul class="app-confirm-list">
    <li><b>{t('{count, plural, one {# file} other {# files}} ({size}) on {name} are deleted for good. This cannot be undone.', { count: chosen.length, size: formatBytes(chosen.reduce((n, f) => n + f.size, 0)), name: drive ? DRIVE_NAMES[drive] : '' })}</b></li>
    <li>{t('Cameras: {names}', { names: [...new Set(chosen.map((f) => f.camera))].join(', ') })}</li>
    <li>{t('Recordings still on this computer are not touched.')}</li>
  </ul>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (deleting = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={!!busy} onclick={remove}>{t('Delete')}</button>
  {/snippet}
</Dialog>

<style>
  .sr-gap { gap: var(--space-3); }
  .sr-tools { display: flex; align-items: center; gap: var(--space-2); flex-wrap: wrap; }
  .sr-tools select.vn-input { width: 220px; }
  .sr-day { width: 160px; }
  .sr-unlock { display: grid; gap: var(--space-2); }
  .sr-list { list-style: none; margin: 0; padding: 0; max-height: 60vh; overflow: auto; }
  .sr-list li { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-2) 0; border-top: 1px solid var(--line-100); }
  .sr-text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; overflow-wrap: anywhere; }
  .sr-text b { font-size: 14px; font-weight: 500; }
  .sr-text small { font-size: 12px; color: var(--ink-muted); }
  .sr-video { display: block; width: 100%; max-height: 70vh; background: #000; border-radius: var(--radius-md); }
</style>
