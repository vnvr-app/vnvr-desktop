<script lang="ts">
  // Sidebar list of recorders, camera groups and cameras on their own. Click
  // a camera to select it on the wall; drag it onto a tile to show it there.
  // Each heading shows its full name, with the address under it (a group has
  // none); the gear button (Manage) opens edit, group and remove actions,
  // apart from + which puts cameras on the wall. Right-click opens the same menu.
  import TreeFilter from './TreeFilter.svelte';
  import { arrange, entryCount, filterTree, groupUnitId, treeEntries } from '../lib/device-tree.ts';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { keyOf, type ChannelKey } from '../lib/wall.ts';
  import { deviceAddress } from '../lib/device-form.ts';
  import { dragChannel } from '../lib/drag.ts';
  import DeviceMenu, { type MenuTarget } from './DeviceMenu.svelte';
  import type { Device } from '../core/index.ts';
  import Plus from '@lucide/svelte/icons/plus';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import { tiles } from '../lib/tile-actions.svelte.ts';
  import Play from '@lucide/svelte/icons/play';
  import Minus from '@lucide/svelte/icons/minus';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import PanelLeftClose from '@lucide/svelte/icons/panel-left-close';
  import Settings2 from '@lucide/svelte/icons/settings-2';
  import FolderPlus from '@lucide/svelte/icons/folder-plus';
  import Cctv from '@lucide/svelte/icons/cctv';

  const selected = $derived(app.selected);
  // Click shows the camera (on the wall, or alone when it is not there);
  // the + / − button beside it puts it on the wall or takes it off.
  const onpick = (key: string) => app.pick(key);
  const onWall = $derived(new Set(app.wallSlots.filter((k) => !!k)));
  const allOn = (keys: ChannelKey[]) => keys.length > 0 && keys.every((k) => onWall.has(k));
  const camKey = (d: Device): ChannelKey => keyOf(d.id, d.channels[0].index);

  // Filter by camera, group or device name (lib/device-tree.ts). While
  // filtering, every heading that matches is shown open.
  let query = $state('');
  const entries = $derived(arrange(treeEntries(app.devices, app.groups), app.unitOrder));
  const shown = $derived(filterTree(entries, query));
  const filtering = $derived(query.trim() !== '');
  let collapsed = $state<Record<string, boolean>>({});

  let menuRef = $state<ReturnType<typeof DeviceMenu>>();
  const openMenu = (e: MouseEvent, m: MenuTarget) => menuRef?.open(e, m);

  const ch = (n: number) => `CH${String(n).padStart(2, '0')}`;
  const sub = (d: Device) => (d.remote ? t('Via {name}', { name: d.remote.hubName }) : deviceAddress(d, t).text);

</script>


{#snippet wallButtons(unit: string, name: string, keys: ChannelKey[], manageable: boolean)}
  {#if keys.length > 0}
    {@const only = app.wallDevice === unit}
    <button
      class="app-tree__play"
      aria-pressed={only}
      title={only ? t('Show every camera') : t('Play only the cameras of {name}', { name })}
      aria-label={only ? t('Show every camera') : t('Play only the cameras of {name}', { name })}
      onclick={() => (only ? app.showAllDevices() : app.playDevice(unit))}
    >
      <Play size={13} />
    </button>
  {/if}
  {#if manageable}{@render manage({ unit }, name)}{/if}
  {#if keys.length > 0}
    {@const all = allOn(keys)}
    <button
      class="app-tree__play app-tree__add"
      class:app-tree__add--on={all}
      title={all ? t('Take every camera of {name} off the wall', { name }) : t('Add every camera of {name} to the wall', { name })}
      aria-label={all ? t('Take every camera of {name} off the wall', { name }) : t('Add every camera of {name} to the wall', { name })}
      onclick={() => (all ? app.removeDeviceFromWall(unit) : app.addDeviceToWall(unit))}
    >
      {#if all}<span class="app-tree__when-idle"><CircleCheck size={14} /></span><span class="app-tree__when-hover"><Minus size={14} /></span>{:else}<Plus size={14} />{/if}
    </button>
  {/if}
{/snippet}

{#snippet manage(m: MenuTarget, name: string)}
  <button class="app-tree__play app-tree__manage" title={t('Manage {name}', { name })} aria-label={t('Manage {name}', { name })} aria-haspopup="menu" onclick={(e) => openMenu(e, m)}>
    <Settings2 size={14} />
  </button>
{/snippet}

{#snippet rowActions(key: ChannelKey, on: boolean, name: string, m: MenuTarget, manageable: boolean)}
  <span class="app-tree__acts">
    {#if manageable}{@render manage(m, name)}{/if}
    <button
      class="app-tree__play"
      class:app-tree__remove={on}
      title={on ? t('Take off the wall') : t('Add to the wall')}
      aria-label={on ? t('Take {name} off the wall', { name }) : t('Add {name} to the wall', { name })}
      onclick={() => (on ? app.removeFromWall(key) : app.pick(key, true))}
    >
      {#if on}<Minus size={14} />{:else}<Plus size={14} />{/if}
    </button>
  </span>
{/snippet}

{#snippet cameraRow(d: Device, inGroup: boolean)}
  {@const key = camKey(d)}
  {@const on = onWall.has(key)}
  {@const c = d.channels[0]}
  <div class="app-tree__chan app-tree__cam" class:app-tree__chan--on={on} class:app-tree__cam--alone={!inGroup}>
    <button
      class="vn-tree__item"
      aria-current={selected === key ? 'true' : undefined}
      title={c.online ? t('{name}: online', { name: d.name }) : t('{name}: signal lost', { name: d.name })}
      use:dragChannel={{ key, label: d.name }}
      onclick={() => onpick(key)}
      oncontextmenu={(e) => openMenu(e, { unit: inGroup && d.groupId ? groupUnitId(d.groupId) : d.id, camera: d.id })}
    >
      {#if tiles.listening === key}<Volume2 class="app-tree__sound" size={14} />{/if}
      {#if inGroup}
        <span class="vn-badge__dot" style:color={c.online ? 'var(--ok)' : 'var(--warn)'}></span>
      {:else}
        <span class="app-tree__cam-ico" style:color={c.online ? 'var(--ok)' : 'var(--warn)'}><Cctv size={14} /></span>
      {/if}
      <span class="app-tree__text">
        <span class="app-tree__name">{d.name}</span>
        {#if !inGroup}<small>{sub(d)}</small>{/if}
      </span>
      <span class="app-visually-hidden">{tiles.listening === key ? `${t('Sound is on')}, ` : ''}{c.online ? t('Online') : t('Signal lost')}{on ? `, ${t('On the wall')}` : ''}</span>
      {#if on}<CircleCheck class="app-tree__tick" size={14} />{/if}
    </button>
    {@render rowActions(key, on, d.name, { unit: inGroup && d.groupId ? groupUnitId(d.groupId) : d.id, camera: d.id }, !d.remote)}
  </div>
{/snippet}

<nav class="vn-tree app-tree" aria-label={t('Devices')}>
  <div class="app-tree__head">
    <span class="vn-overline">{t('Devices')}</span>
    <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('New camera group')} aria-label={t('New camera group')} onclick={() => app.openGroupDialog()}>
      <FolderPlus />
    </button>
    <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Add device')} aria-label={t('Add device')} onclick={() => app.openAddDevice()}>
      <Plus />
    </button>
    <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Hide devices')} aria-label={t('Hide devices')} aria-expanded="true" onclick={() => app.setDevicesCollapsed(true)}>
      <PanelLeftClose />
    </button>
  </div>

  {#if app.devices.length || app.groups.length}<TreeFilter bind:value={query} found={shown.reduce((n, e) => n + entryCount(e), 0)} />{/if}

  {#each shown as e (e.kind === 'group' ? `g:${e.group.id}` : e.device.id)}
    {#if e.kind === 'camera'}
      {@render cameraRow(e.device, false)}
    {:else if e.kind === 'group'}
      {@const unit = groupUnitId(e.group.id)}
      {@const open = filtering || !collapsed[unit]}
      <div class="app-tree__unit" class:app-tree__unit--open={open}>
      <div class="app-tree__row">
        <button class="vn-tree__group app-tree__group" aria-expanded={open} title={e.group.name} onclick={() => (collapsed[unit] = open)} oncontextmenu={(ev) => openMenu(ev, { unit })}>
          <ChevronDown class="app-tree__chev" size={14} />
          <span class="app-tree__text"><span class="app-tree__name">{e.group.name}</span></span>
        </button>
        {@render wallButtons(unit, e.group.name, e.cameras.map(camKey), true)}
      </div>
      {#if open}
        {#each e.cameras as d (d.id)}{@render cameraRow(d, true)}{/each}
        {#if !e.cameras.length}
          <button class="app-tree__empty" onclick={() => app.openGroupDialog({ groupId: e.group.id })}>{t('No cameras yet. Choose cameras')}</button>
        {/if}
      {/if}
      </div>
    {:else}
      {@const device = e.device}
      {@const open = filtering || !collapsed[device.id]}
      <div class="app-tree__unit" class:app-tree__unit--open={open}>
      <div class="app-tree__row">
        <button
          class="vn-tree__group app-tree__group"
          aria-expanded={open}
          title={device.remote ? t('Through the Hub {name}', { name: device.remote.hubName }) : `${device.name} · ${deviceAddress(device, t).text}`}
          onclick={() => (collapsed[device.id] = open)}
          oncontextmenu={(ev) => openMenu(ev, { unit: device.id })}
        >
          <ChevronDown class="app-tree__chev" size={14} />
          <span class="app-tree__text">
            <span class="app-tree__name">{device.name}</span>
            <small>{sub(device)}</small>
          </span>
        </button>
        {@render wallButtons(device.id, device.name, app.wallUnit(device.id)?.keys ?? [], !device.remote)}
      </div>
      {#if open}
        {#each e.channels as c (c.index)}
          {@const key = keyOf(device.id, c.index)}
          {@const on = onWall.has(key)}
          <div class="app-tree__chan" class:app-tree__chan--on={on}>
            <button
              class="vn-tree__item"
              aria-current={selected === key ? 'true' : undefined}
              title={c.online ? t('{name}: online', { name: c.name }) : t('{name}: signal lost', { name: c.name })}
              use:dragChannel={{ key, label: c.name }}
              onclick={() => onpick(key)}
              oncontextmenu={(ev) => openMenu(ev, { unit: device.id, channel: c.index })}
            >
              <span class="vn-badge__dot" style:color={c.online ? 'var(--ok)' : 'var(--warn)'}></span>
              <!-- Which camera is being heard, wherever its tile is. -->
              {#if tiles.listening === key}<Volume2 class="app-tree__sound" size={14} />{/if}
              <span class="app-tree__name">{c.name}</span>
              <span class="app-visually-hidden">{tiles.listening === key ? `${t('Sound is on')}, ` : ''}{c.online ? t('Online') : t('Signal lost')}{on ? `, ${t('On the wall')}` : ''}</span>
              <code>{ch(c.index)}</code>
              {#if on}<CircleCheck class="app-tree__tick" size={14} />{/if}
            </button>
            {@render rowActions(key, on, c.name, { unit: device.id, channel: c.index }, !device.remote)}
          </div>
        {/each}
      {/if}
      </div>
    {/if}
  {:else}
    <p class="app-tree__hint">{filtering ? t('No camera or device matches “{query}”.', { query: query.trim() }) : t('No devices yet.')}</p>
  {/each}
</nav>

<DeviceMenu bind:this={menuRef} />
