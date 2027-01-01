<script lang="ts">
  // Home: every device with its channels and the last picture of each one.
  // Pictures come from the local cache; a channel without one asks the device once.
  import { onMount } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { keyOf } from '../lib/wall.ts';
  import { loadThumb, pruneThumbs, refreshThumb, type Thumb } from '../lib/thumbs.ts';
  import type { Device } from '../core/index.ts';
  import Play from '@lucide/svelte/icons/play';
  import Plus from '@lucide/svelte/icons/plus';
  import NoDevices from './NoDevices.svelte';
  import VideoOff from '@lucide/svelte/icons/video-off';
  import Server from '@lucide/svelte/icons/server';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import HomeOverview from './HomeOverview.svelte';
  import ShieldAlert from '@lucide/svelte/icons/shield-alert';
  import { countFindings } from '../lib/security.ts';
  import Settings2 from '@lucide/svelte/icons/settings-2';
  import Folder from '@lucide/svelte/icons/folder';
  import Cctv from '@lucide/svelte/icons/cctv';
  import DeviceMenu, { type MenuTarget } from './DeviceMenu.svelte';
  import { groupUnitId, isCamera, treeEntries, type GroupCamera } from '../lib/device-tree.ts';
  import { deviceAddress } from '../lib/device-form.ts';
  import type { Channel } from '../core/index.ts';

  // The same list as Live's device list (lib/device-tree.ts): recorders,
  // camera groups, and cameras on their own gathered in one section where
  // the first of them was added. Manage opens the same menu as on Live.
  type HomeSection =
    | { kind: 'device'; device: Device }
    | { kind: 'group'; id: string; name: string; cameras: GroupCamera[] }
    | { kind: 'alone'; cameras: Device[] };
  const sections = $derived.by(() => {
    const out: HomeSection[] = [];
    let alone: Extract<HomeSection, { kind: 'alone' }> | null = null;
    for (const e of treeEntries(app.devices, app.groups)) {
      if (e.kind === 'device') out.push({ kind: 'device', device: e.device });
      else if (e.kind === 'group') out.push({ kind: 'group', id: e.group.id, name: e.group.name, cameras: e.cameras });
      else if (alone) alone.cameras.push(e.device);
      else out.push((alone = { kind: 'alone', cameras: [e.device] }));
    }
    return out;
  });
  let menuRef = $state<ReturnType<typeof DeviceMenu>>();
  const openMenu = (e: MouseEvent, m: MenuTarget) => menuRef?.open(e, m);

  // Critical findings and warnings, shown next to "Add device" at the bottom right.
  const secAlerts = $derived.by(() => {
    const c = countFindings(app.devices.filter((d) => !d.remote).map((d) => app.security[d.id]));
    return c.critical + c.warn;
  });
  let scroller = $state<HTMLElement | undefined>();
  const toTop = () => scroller?.scrollTo({ top: 0, behavior: 'smooth' });

  const CONCURRENCY = 2;

  let thumbs = $state<Record<string, Thumb>>({});
  /** Channels whose first picture is still being fetched. */
  let loading = $state<Record<string, boolean>>({});

  function openChannel(key: string) {
    app.page = 'live';
    app.pick(key);
  }

  /** Live of one recorder or camera group: the wall shows only its cameras, on a grid that fits them. */
  function openUnit(unit: string) {
    app.page = 'live';
    app.playDevice(unit);
  }

  onMount(() => {
    let cancelled = false;
    const all = app.devices.flatMap((d) => d.channels.map((c) => ({ key: keyOf(d.id, c.index), deviceId: d.id, channel: c.index, online: c.online })));
    pruneThumbs(new Set(all.map((c) => c.key)));
    const cached: Record<string, Thumb> = {};
    for (const c of all) {
      const th = loadThumb(c.key);
      if (th) cached[c.key] = th;
    }
    thumbs = cached;

    // Pictures come from live video when someone watches a channel; ask the
    // device only for channels that have none yet.
    const queue = all.filter((c) => c.online && !cached[c.key]);
    for (const c of queue) loading[c.key] = true;
    const worker = async () => {
      for (let c = queue.shift(); c && !cancelled; c = queue.shift()) {
        try {
          const th = await refreshThumb(app.core!, c.key, c.deviceId, c.channel);
          if (!cancelled) thumbs[c.key] = th;
        } catch {
          // Keep the cached picture; the device may not offer snapshots.
        } finally {
          if (!cancelled) loading[c.key] = false;
        }
      }
    };
    for (let i = 0; i < CONCURRENCY; i++) void worker();
    return () => {
      cancelled = true;
    };
  });
</script>

{#snippet manage(m: MenuTarget, name: string)}
  <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Manage {name}', { name })} aria-label={t('Manage {name}', { name })} aria-haspopup="menu" onclick={(e) => openMenu(e, m)}><Settings2 /></button>
{/snippet}

{#snippet card(d: Device, c: Channel, m: MenuTarget, inGroup = false)}
  {@const key = keyOf(d.id, c.index)}
  {@const th = thumbs[key]}
  {@const camera = d.channels.length === 1}
  {@const name = camera ? d.name : c.name}
  <div class="app-home__card" oncontextmenu={(e) => openMenu(e, m)} role="group" aria-label={name}>
    <button class="app-home__open" onclick={() => openChannel(key)} aria-label={camera ? name : t('{name}, channel {channel}', { name: c.name, channel: c.index })}>
      <span class="app-home__thumb" class:app-home__thumb--off={!c.online}>
        {#if th && c.online}
          <img src={th.url} alt="" />
        {:else if !c.online}
          <VideoOff />
        {:else if loading[key]}
          <LoaderCircle class="app-spin" />
        {:else}
          <ImageOff />
        {/if}
      </span>
      <span class="app-home__name"><b>{name}</b><span>{camera ? (d.remote ? d.remote.hubName : deviceAddress(d, t).text) : `${inGroup ? `${d.name} · ` : ''}CH${String(c.index).padStart(2, '0')}`}</span></span>
    </button>
    <button class="app-home__manage" title={t('Manage {name}', { name })} aria-label={t('Manage {name}', { name })} aria-haspopup="menu" onclick={(e) => openMenu(e, m)}><Settings2 size={15} /></button>
  </div>
{/snippet}

<div class="app-scroll" bind:this={scroller}>
  <div class="app-page app-home">
    <!-- The top bar already names the page: the heading is for screen readers only. -->
    <h1 class="vn-text-title-lg app-page__title">{t('Home')}</h1>
    {#if app.devices.length}
      <div class="app-home__fab">
        {#if secAlerts}
          <button class="vn-btn app-home__fab-alert" onclick={toTop} title={t('Show the security card')}><ShieldAlert />{t('{count, plural, one {# security warning} other {# security warnings}}', { count: secAlerts })}</button>
        {/if}
        <button class="vn-btn vn-btn--primary" onclick={() => app.openAddDevice()}><Plus />{t('Add device')}</button>
      </div>
    {/if}

    {#if !app.devices.length}
      <NoDevices title={t('No devices yet')} text={t('Home shows every recorder and camera with its latest picture. Add your first device to start.')} />
    {/if}

    <HomeOverview />

    {#each sections as sec (sec.kind === 'device' ? sec.device.id : sec.kind === 'group' ? `g:${sec.id}` : 'alone')}
      <section class="vn-section">
        {#if sec.kind === 'device'}
          {@const d = sec.device}
          <div class="vn-section__head">
            <Server class="vn-ico--lg" />
            <h2>{d.name}</h2>
            <span class="app-home__meta">{t('{count, plural, one {# channel} other {# channels}}', { count: d.channels.length })} · {d.remote ? t('Via {name}', { name: d.remote.hubName }) : deviceAddress(d, t).text}</span>
            <span class="app-spacer"></span>
            {#if d.channels.length}<button class="vn-btn vn-btn--soft" onclick={() => openUnit(d.id)} title={t('Open on the live wall')}><Play />{t('Live')}</button>{/if}
            {@render manage({ unit: d.id }, d.name)}
          </div>
          <div class="app-home__grid">
            {#each d.channels as c (c.index)}{@render card(d, c, { unit: d.id, channel: c.index })}{/each}
          </div>
        {:else if sec.kind === 'group'}
          {@const unit = groupUnitId(sec.id)}
          <div class="vn-section__head">
            <Folder class="vn-ico--lg" />
            <h2>{sec.name}</h2>
            <span class="app-home__meta">{t('Camera group')} · {t('{count, plural, one {# camera} other {# cameras}}', { count: sec.cameras.length })}</span>
            <span class="app-spacer"></span>
            {#if sec.cameras.length}<button class="vn-btn vn-btn--soft" onclick={() => openUnit(unit)} title={t('Open on the live wall')}><Play />{t('Live')}</button>{/if}
            {@render manage({ unit }, sec.name)}
          </div>
          {#if sec.cameras.length}
            <div class="app-home__grid">
              {#each sec.cameras as { device: d, channel: c } (keyOf(d.id, c.index))}{@render card(d, c, isCamera(d) ? { unit, camera: d.id } : { unit: d.id, channel: c.index }, true)}{/each}
            </div>
          {:else}
            <button class="vn-btn vn-btn--soft app-home__empty" onclick={() => app.openGroupDialog({ groupId: sec.id })}><Plus />{t('No cameras yet. Choose cameras')}</button>
          {/if}
        {:else}
          <div class="vn-section__head">
            <Cctv class="vn-ico--lg" />
            <h2>{t('Cameras')}</h2>
            <span class="app-home__meta">{t('{count, plural, one {# camera} other {# cameras}}', { count: sec.cameras.length })}</span>
          </div>
          <div class="app-home__grid">
            {#each sec.cameras as d (d.id)}{@render card(d, d.channels[0], { unit: d.id, camera: d.id })}{/each}
          </div>
        {/if}
      </section>
    {/each}
  </div>
</div>

<DeviceMenu bind:this={menuRef} />
