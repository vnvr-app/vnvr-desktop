<script lang="ts">
  // Events > Lost connections: which devices and cameras answer now, and when
  // they did not. The core watches (package outage); this page shows it.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { dayLabel, clockLabel } from '../lib/dates.ts';
  import { awayText, outageDetail, outageRank, outageTitle, targetsOf } from '../lib/outages.ts';
  import type { NotifyConfig, Outage, OutageDevice, Outages } from '../core/index.ts';
  import EventsTabs from './EventsTabs.svelte';
  import OutageSettings from './OutageSettings.svelte';
  import Activity from '@lucide/svelte/icons/activity';
  import History from '@lucide/svelte/icons/history';
  import Settings2 from '@lucide/svelte/icons/settings-2';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import BellOff from '@lucide/svelte/icons/bell-off';

  let data = $state<Outages | null>(null);
  let items = $state<Outage[]>([]);
  let accounts = $state<NotifyConfig | null>(null);
  let more = $state(false);
  let error = $state('');
  let unavailable = $state(false);
  let setup = $state(false);
  let loading = $state(false);
  let now = $state(Date.now());

  async function load() {
    const core = app.core;
    if (!core) return;
    try {
      const [d, h] = await Promise.all([core.outages(), core.outageHistory()]);
      accounts = d.config.send ? await core.getNotifyConfig().catch(() => null) : null;
      // Pages loaded with "Show older" stay below the newest.
      const last = h.items.at(-1)?.id ?? 0;
      const older = items.filter((x) => x.id < last);
      if (!older.length) more = h.more;
      items = [...h.items, ...older];
      data = d;
      error = '';
      unavailable = false;
      now = Date.now();
    } catch (e) {
      if (data) error = errorText(e);
      else unavailable = true;
    }
  }
  $effect(() => {
    const core = app.core;
    if (!core) return;
    void load();
    const timer = setInterval(() => void load(), 30_000);
    const off = core.onOutages(() => void load());
    return () => {
      clearInterval(timer);
      off();
    };
  });

  async function older() {
    loading = true;
    try {
      const h = await app.core!.outageHistory(items.at(-1)?.id);
      items = [...items, ...h.items];
      more = h.more;
    } catch (e) {
      error = errorText(e);
    } finally {
      loading = false;
    }
  }

  const devices = $derived([...(data?.status.devices ?? [])].sort((a, b) => outageRank(a) - outageRank(b)));
  const bad = $derived(devices.filter((d) => outageRank(d) < 3).length + (data?.status.other.length ?? 0));
  const watched = $derived(devices.filter((d) => d.state !== 'off' && d.state !== 'skipped').length);
  /** Who gets the messages; null: not known. */
  const told = $derived(data && accounts ? targetsOf(data.config.to, accounts).map((x) => x.name) : null);
  const checked = $derived(data?.status.checked);

  const since = (at: string | undefined) => (at ? t('for {time}', { time: awayText((now - Date.parse(at)) / 1000) }) : '');
  const when = (at: string) => `${dayLabel(at, currentLanguage())} ${clockLabel(at, currentLanguage())}`;

  function badge(d: OutageDevice): { text: string; tone: string } {
    switch (d.state) {
      case 'lost':
        return { text: t('Lost'), tone: 'danger' };
      case 'failing':
        return { text: t('Not answering'), tone: 'warn' };
      case 'off':
        return { text: t('Not watched'), tone: '' };
      case 'skipped':
        return { text: t('Cannot be watched'), tone: '' };
      case 'unknown':
        return { text: t('Checking'), tone: '' };
    }
    if (d.unstable) return { text: t('Keeps dropping'), tone: 'warn' };
    if (d.cameras.some((c) => c.state === 'lost')) return { text: t('Cameras lost'), tone: 'danger' };
    return { text: t('Connected'), tone: 'ok' };
  }
  function about(d: OutageDevice): string {
    if (d.state === 'lost' || d.state === 'failing') return since(d.since);
    if (d.state === 'skipped') return t('A camera of this computer or a phone, a device waiting for its password, or one that is restarting.');
    if (d.state !== 'ok' || !d.cameras.length) return '';
    if (d.refused) return t('The login was refused or may not read the camera list. Only the device itself is watched.');
    const known = d.cameras.filter((c) => c.state === 'ok' || c.state === 'failing' || c.state === 'lost');
    if (!known.length) return t('This device does not tell which cameras are connected. Only the device itself is watched.');
    return t('{ok} of {all} cameras connected', { ok: known.filter((c) => c.state === 'ok').length, all: known.length });
  }
  const lostCameras = (d: OutageDevice) => (d.state === 'ok' ? d.cameras.filter((c) => c.state === 'lost' || c.state === 'failing' || c.unstable) : []);
</script>

<div class="ou-wrap">
  <EventsTabs />
  <div class="ou-scroll">
    <div class="app-page">
      <h1 class="app-page__title">{t('Lost connections')}</h1>
      {#if unavailable}
        <div class="vn-card"><p class="app-settings__note">{t('Watching for lost connections is not available with this VNVR service.')}</p></div>
      {:else if !data}
        <p class="app-settings__note" role="status">{t('Loading…')}</p>
      {:else}
        {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
        <section class="vn-section">
          <div class="vn-section__head">
            <Activity class="vn-ico--lg" /><h2>{t('Now')}</h2>
            <span class="app-spacer"></span>
            <button type="button" class="vn-btn" onclick={() => (setup = true)}><Settings2 />{t('Set up alerts')}</button>
          </div>
          {#if !data.config.enabled}
            <div class="vn-banner vn-banner--warn" role="note"><BellOff /><div>{t('Watching is off. VNVR does not notice when a camera, a recorder or recording is lost.')}</div></div>
          {:else}
            {#if bad}
              <div class="vn-banner vn-banner--danger" role="status"><TriangleAlert /><div>{t('{count, plural, one {# thing needs a look.} other {# things need a look.}}', { count: bad })}</div></div>
            {:else if watched && checked}
              <div class="vn-banner ou-plain" role="status"><CircleCheck /><div>{t('Everything watched is connected. Last checked at {time}.', { time: clockLabel(checked, currentLanguage(), true) })}</div></div>
            {/if}
            {#if !data.config.send}
              <div class="vn-banner ou-plain" role="note"><BellOff /><div>{t('Messages are off: a lost connection shows here and under the bell, but nothing is sent to Telegram or Zalo.')}</div></div>
            {:else if told && !told.length}
              <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{t('No message is sent: the people and groups you chose are no longer linked. Choose again in “Set up alerts”.')}</div></div>
            {:else if told}
              <p class="app-settings__note">{t('Messages go to: {names}', { names: told.join(', ') })}</p>
            {/if}
          {/if}
          <div class="vn-card ou-card">
            {#each data.status.other as o (o.id)}
              <div class="vn-row ou-row">
                <div class="vn-row__main"><b>{outageTitle(o)}</b><span>{[outageDetail(o), since(o.start)].filter(Boolean).join(' · ')}</span></div>
                <span class="vn-badge vn-badge--danger">{t('Needs a look')}</span>
              </div>
            {/each}
            {#each devices as d (d.id)}
              {@const b = badge(d)}
              <div class="vn-row ou-row">
                <div class="vn-row__main">
                  <b>{d.name}</b>
                  {#if about(d)}<span>{about(d)}</span>{/if}
                  {#each lostCameras(d) as c (c.channel)}
                    <span class="ou-cam" class:ou-cam--lost={c.state === 'lost'}>{c.name}: {c.state === 'lost' ? t('no picture {since}', { since: since(c.since) }) : c.state === 'failing' ? t('not answering {since}', { since: since(c.since) }) : t('keeps dropping')}</span>
                  {/each}
                </div>
                <span class="vn-badge {b.tone ? `vn-badge--${b.tone}` : ''}">{b.text}</span>
              </div>
            {:else}
              {#if !data.status.other.length}<p class="app-settings__note">{t('No devices yet. Add a camera or a recorder and it is watched at once.')}</p>{/if}
            {/each}
          </div>
        </section>

        <section class="vn-section">
          <div class="vn-section__head"><History class="vn-ico--lg" /><h2>{t('History')}</h2></div>
          <div class="vn-card ou-card">
            {#each items as o (o.id)}
              <div class="vn-row ou-row">
                <div class="vn-row__main">
                  <b>{outageTitle(o)}</b>
                  {#if outageDetail(o)}<span>{outageDetail(o)}</span>{/if}
                  <span>{o.end ? t('{from} to {to}', { from: when(o.start), to: when(o.end) }) : t('Since {time}', { time: when(o.start) })}</span>
                </div>
                {#if !o.end}<span class="vn-badge vn-badge--danger">{t('Ongoing')}</span>
                {:else if o.reason === 'removed'}<span class="vn-badge">{t('Removed')}</span>
                {:else if o.reason === 'off'}<span class="vn-badge">{t('No longer watched')}</span>
                {:else}<span class="ou-dur">{awayText((Date.parse(o.end) - Date.parse(o.start)) / 1000)}</span>{/if}
              </div>
            {:else}
              <p class="app-settings__note">{t('Nothing has been lost. Times when something did not answer appear here and are kept for a year.')}</p>
            {/each}
            {#if more}<div class="app-actions"><button type="button" class="vn-btn vn-btn--ghost" disabled={loading} onclick={() => void older()}>{t('Show older ones')}</button></div>{/if}
          </div>
        </section>
      {/if}
    </div>
  </div>
</div>

{#if data}<OutageSettings open={setup} config={data.config} devices={data.status.devices} onclose={() => (setup = false)} onsaved={(d) => { data = d; setup = false; void load(); }} />{/if}

<style>
  .ou-wrap { display: flex; flex-direction: column; flex: 1; min-height: 0; height: 100%; }
  .ou-scroll { flex: 1; min-height: 0; overflow: auto; }
  .ou-plain { background: var(--surface); border: 1px solid var(--line-100); }
  .ou-card { gap: 0; }
  .ou-row { align-items: center; }
  .ou-row :global(.vn-row__main > *) { white-space: normal; overflow: visible; overflow-wrap: anywhere; }
  .ou-cam--lost { color: var(--danger); }
  .ou-dur { flex: none; font-size: 13px; color: var(--ink-muted); font-variant-numeric: tabular-nums; }
</style>
