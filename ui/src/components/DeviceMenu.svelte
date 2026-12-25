<script lang="ts" module>
  /** `unit`: a device id or a group's wall id ('g:' + id); `channel`: a recorder's channel; `camera`: a camera row. */
  export type MenuTarget = { unit: string; channel?: number; camera?: string };
</script>

<script lang="ts">
  // The Manage menu of a recorder, camera group, channel or camera: wall
  // actions, edit, configure, groups, refresh and remove (with its warning).
  // One source for the Live device list and Home; open it with open(event, target).
  import { groupUnitId, isCamera } from '../lib/device-tree.ts';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { keyOf, type ChannelKey } from '../lib/wall.ts';
  import { errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { tick } from 'svelte';
  import Dialog from './Dialog.svelte';
  import type { Device, DeviceGroup } from '../core/index.ts';
  import Maximize2 from '@lucide/svelte/icons/maximize-2';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';
  import Trash from '@lucide/svelte/icons/trash-2';
  import Plus from '@lucide/svelte/icons/plus';
  import Play from '@lucide/svelte/icons/play';
  import Minus from '@lucide/svelte/icons/minus';
  import ClipboardList from '@lucide/svelte/icons/clipboard-list';
  import QrCode from '@lucide/svelte/icons/qr-code';
  import Pencil from '@lucide/svelte/icons/pencil';
  import FolderPlus from '@lucide/svelte/icons/folder-plus';
  import FolderInput from '@lucide/svelte/icons/folder-input';
  import FolderOutput from '@lucide/svelte/icons/folder-output';

  const onWall = $derived(new Set(app.wallSlots.filter((k) => !!k)));
  const allOn = (keys: ChannelKey[]) => keys.length > 0 && keys.every((k) => onWall.has(k));
  const camKey = (d: Device): ChannelKey => keyOf(d.id, d.channels[0].index);

  // ---- Menu: right-click, the context-menu key, or the Manage button ----
  // `unit` is a device id or a group's wall id ('g:' + id); `channel` a
  // recorder's channel; `member` a camera row (on its own or in a group).
  type Menu = MenuTarget & { x: number; y: number };
  let menu = $state<Menu | null>(null);
  let menuEl: HTMLElement | undefined = $state();
  let removing = $state<Device | null>(null);
  let busy = $state(false);

  const menuGroup = $derived(menu && menu.unit.startsWith('g:') ? app.group(menu.unit.slice(2)) : undefined);
  const menuDevice = $derived(menu?.camera ? app.device(menu.camera) : menu && !menuGroup ? app.device(menu.unit) : undefined);
  const menuKey = $derived(menuDevice && menu?.channel !== undefined ? keyOf(menuDevice.id, menu.channel) : menuDevice && menu?.camera ? camKey(menuDevice) : null);
  /** Network, time, video and password settings exist for devices this computer reaches itself. */
  const configurable = (d: Device) => !d.remote && !d.link && d.info.vendor !== 'rtsp';

  /** Opens the menu at the pointer, or under the button that was pressed. */
  export async function open(e: MouseEvent, m: MenuTarget) {
    e.preventDefault();
    e.stopPropagation();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    // A key press or a button has no useful pointer position: open under it.
    const fromButton = (e.currentTarget as HTMLElement).getAttribute('aria-haspopup') === 'menu';
    const x = fromButton || !e.clientX ? r.left : e.clientX;
    const y = fromButton || !e.clientY ? r.bottom : e.clientY;
    menu = { x, y, ...m };
    await tick();
    if (!menuEl) return;
    // Keep the menu inside the window.
    const b = menuEl.getBoundingClientRect();
    menu = { ...menu, x: Math.max(8, Math.min(x, window.innerWidth - b.width - 8)), y: Math.max(8, Math.min(y, window.innerHeight - b.height - 8)) };
    menuEl.querySelector<HTMLButtonElement>('button')?.focus();
  }

  /** Viewing items show the Live page (Home opens this menu too). */
  function toLive(fn: () => void) {
    app.page = 'live';
    fn();
  }

  // Runs the item first: the menu's target is read from `menu`, so closing
  // it first would leave it empty.
  function run(fn: () => void) {
    fn();
    menu = null;
  }

  function onMenuKey(e: KeyboardEvent) {
    if (!menuEl) return;
    const items = [...menuEl.querySelectorAll<HTMLButtonElement>('button')];
    const i = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === 'Escape') {
      e.preventDefault();
      menu = null;
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const n = items.length;
      items[(i + (e.key === 'ArrowDown' ? 1 : -1) + n) % n]?.focus();
    } else if (e.key === 'Tab') {
      menu = null;
    }
  }

  function onWindowPointer(e: MouseEvent) {
    if (menu && menuEl && !menuEl.contains(e.target as Node)) menu = null;
  }

  async function refresh(d: Device) {
    try {
      await app.core!.refreshDevice(d.id);
      await app.reloadDevices();
      toast(t('{name} refreshed.', { name: d.name }));
    } catch (err) {
      toast(errorText(err), { kind: 'danger' });
    }
  }

  async function moveTo(d: Device, g: DeviceGroup | null) {
    try {
      await app.core!.updateDevice({ deviceId: d.id, groupId: g?.id ?? '' });
      await app.reloadDevices();
      toast(g ? t('{name} moved to {group}.', { name: d.name, group: g.name }) : t('{name} is now on its own.', { name: d.name }));
    } catch (err) {
      toast(errorText(err), { kind: 'danger' });
    }
  }

  async function confirmRemove() {
    const d = removing;
    if (!d) return;
    busy = true;
    try {
      app.removeDeviceFromWall(d.id);
      await app.core!.removeDevice(d.id);
      await app.reloadDevices();
      toast(t('{name} removed.', { name: d.name }));
    } catch (err) {
      toast(errorText(err), { kind: 'danger' });
    } finally {
      busy = false;
      removing = null;
    }
  }
</script>

<svelte:window onmousedown={onWindowPointer} onblur={() => (menu = null)} onresize={() => (menu = null)} />

{#if menu && (menuDevice || menuGroup)}
  <div class="app-menu app-ctxmenu" role="menu" tabindex="-1" aria-label={menuDevice ? (menuKey ? (app.lookup(menuKey).channel?.name ?? menuDevice.name) : menuDevice.name) : (menuGroup?.name ?? '')} style:left="{menu.x}px" style:top="{menu.y}px" bind:this={menuEl} onkeydown={onMenuKey}>
    {#if menuGroup && !menuDevice}
      {@const g = menuGroup}
      {@const unit = groupUnitId(g.id)}
      {@const keys = app.wallUnit(unit)?.keys ?? []}
      {#if keys.length}
        {@const only = app.wallDevice === unit}
        <button role="menuitem" onclick={() => run(() => (only ? app.showAllDevices() : toLive(() => app.playDevice(unit))))}><Play size={14} />{only ? t('Show every camera') : t('View only these cameras')}</button>
        {#if allOn(keys)}
          <button role="menuitem" onclick={() => run(() => app.removeDeviceFromWall(unit))}><Minus size={14} />{t('Take every camera off the wall')}</button>
        {:else}
          <button role="menuitem" onclick={() => run(() => app.addDeviceToWall(unit))}><Plus size={14} />{t('Add every camera to the wall')}</button>
        {/if}
        <hr class="app-viewbar__sep" />
      {/if}
      <button role="menuitem" onclick={() => run(() => app.openGroupDialog({ groupId: g.id }))}><Pencil size={14} />{t('Edit group and its cameras')}</button>
      <button role="menuitem" onclick={() => run(() => app.openAddDevice('manual', g.id))}><Plus size={14} />{t('Add a new camera to this group')}</button>
    {:else if menuDevice}
      {@const d = menuDevice}
      {#if menuKey}
        {@const key = menuKey}
        {@const on = onWall.has(key)}
        <button role="menuitem" onclick={() => run(() => toLive(() => { app.selected = key; app.maximized = key; }))}><Maximize2 size={14} />{t('View alone')}</button>
        {#if on}
          <button role="menuitem" onclick={() => run(() => app.removeFromWall(key))}><Minus size={14} />{t('Take off the wall')}</button>
        {:else}
          <button role="menuitem" onclick={() => run(() => app.pick(key, true))}><Plus size={14} />{t('Add to the wall')}</button>
        {/if}
      {:else}
        {@const only = app.wallDevice === d.id}
        {#if d.channels.length}
          <button role="menuitem" onclick={() => run(() => (only ? app.showAllDevices() : toLive(() => app.playDevice(d.id))))}><Play size={14} />{only ? t('Show every camera') : t('View only these cameras')}</button>
          {#if allOn(d.channels.map((c) => keyOf(d.id, c.index)))}
            <button role="menuitem" onclick={() => run(() => app.removeDeviceFromWall(d.id))}><Minus size={14} />{t('Take every camera off the wall')}</button>
          {:else}
            <button role="menuitem" onclick={() => run(() => app.addDeviceToWall(d.id))}><Plus size={14} />{t('Add every camera to the wall')}</button>
          {/if}
        {/if}
      {/if}
      {#if !d.remote}
        <hr class="app-viewbar__sep" />
        <button role="menuitem" onclick={() => run(() => app.openEditDevice(d.id))}><Pencil size={14} />{isCamera(d) ? t('Edit camera') : t('Edit device')}</button>
        {#if configurable(d)}
          {@const index = menu.channel}
          <button role="menuitem" onclick={() => run(() => app.openConfig(d.id, index))}><SlidersHorizontal size={14} />{t('Configure device')}</button>
        {/if}
        <button role="menuitem" onclick={() => run(() => (app.reportTarget = { deviceId: d.id }))}><ClipboardList size={14} />{t('Error details')}</button>
        {#if d.info.vendor === 'dahua' && (d.cloudSerial || d.info.serial)}
          <button role="menuitem" onclick={() => run(() => (app.exportDeviceId = d.id))}><QrCode size={14} />{t('Export as QR code')}</button>
        {/if}
        {#if isCamera(d)}
          {#if d.groupId && app.group(d.groupId)}
            <button role="menuitem" onclick={() => run(() => void moveTo(d, null))}><FolderOutput size={14} />{t('Take out of {group}', { group: app.group(d.groupId)!.name })}</button>
          {/if}
          {#each app.groups.filter((g) => g.id !== d.groupId) as g (g.id)}
            <button role="menuitem" onclick={() => run(() => void moveTo(d, g))}><FolderInput size={14} />{t('Move to {group}', { group: g.name })}</button>
          {/each}
          <button role="menuitem" onclick={() => run(() => app.openGroupDialog({ deviceIds: [d.id] }))}><FolderPlus size={14} />{t('New group with this camera')}</button>
        {/if}
        {#if menu.channel === undefined}
          <button role="menuitem" onclick={() => run(() => void refresh(d))}><RefreshCw size={14} />{t('Refresh')}</button>
          <hr class="app-viewbar__sep" />
          <button role="menuitem" class="app-ctxmenu__danger" onclick={() => run(() => (removing = d))}><Trash size={14} />{isCamera(d) ? t('Remove camera') : t('Remove device')}</button>
        {/if}
      {/if}
    {/if}
  </div>
{/if}

<Dialog open={!!removing} size="sm" title={t('Remove {name}?', { name: removing?.name ?? '' })} onclose={() => (removing = null)}>
  <p>{t('Its cameras leave the live wall. You can add it again later.')}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (removing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={confirmRemove}>{t('Remove')}</button>
  {/snippet}
</Dialog>
