<script lang="ts">
  // Camera group: a name and the cameras in it: separate ones (RTSP links,
  // single IP cameras), which move in, and channels of recorders, which stay
  // in their recorder too. A group shows in the device list like a recorder,
  // its cameras under it. Removing a group keeps its cameras.
  import { untrack } from 'svelte';
  import Dialog from './Dialog.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import type { Device } from '../core/index.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { deviceAddress } from '../lib/device-form.ts';
  import { groupCameras, groupUnitId, isCamera } from '../lib/device-tree.ts';
  import { keyOf, parseKey, type ChannelKey } from '../lib/wall.ts';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import Trash from '@lucide/svelte/icons/trash-2';

  const target = $derived(app.groupDialog);
  const group = $derived(target?.groupId ? app.group(target.groupId) : undefined);
  /** Cameras that can be in a group: this computer's own, one channel each. */
  const cameras = $derived(app.devices.filter((d) => !d.remote && isCamera(d)));
  /** This computer's recorders, each giving any of its channels. */
  const recorders = $derived(app.devices.filter((d) => !d.remote && d.channels.length > 1));
  let name = $state('');
  /** Channels of recorders ticked, by wall key. */
  let ticked = $state<Record<ChannelKey, boolean>>({});
  /** Recorders folded open: at first those with a ticked channel. */
  let open = $state<Record<string, boolean>>({});
  const tickedOf = (d: Device) => d.channels.filter((c) => ticked[keyOf(d.id, c.index)]).length;
  const count = $derived(cameras.filter((d) => picked[d.id]).length + recorders.reduce((n, d) => n + tickedOf(d), 0));

  function tickAll(d: Device) {
    const on = tickedOf(d) < d.channels.length;
    for (const c of d.channels) ticked[keyOf(d.id, c.index)] = on;
  }
  let picked = $state<Record<string, boolean>>({});
  let nameError = $state('');
  let error = $state('');
  let busy = $state(false);
  let removing = $state(false);

  $effect(() => {
    const tg = app.groupDialog;
    untrack(() => {
      if (!tg) return;
      const g = tg.groupId ? app.group(tg.groupId) : undefined;
      name = g?.name ?? '';
      picked = Object.fromEntries(cameras.map((d) => [d.id, g ? d.groupId === g.id : (tg.deviceIds ?? []).includes(d.id)]));
      const chans = (g ? g.channels : tg.channels) ?? [];
      ticked = Object.fromEntries(chans.map((c) => [keyOf(c.deviceId, c.channel), true]));
      open = Object.fromEntries(chans.map((c) => [c.deviceId, true]));
      nameError = '';
      error = '';
      removing = false;
    });
  });

  function close() {
    if (busy) return;
    app.groupDialog = null;
  }

  const otherGroup = (groupId: string | undefined) => (groupId && groupId !== group?.id ? app.group(groupId)?.name : undefined);

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const n = name.trim();
    nameError = !n ? t('Enter a name') : n.length > 100 ? t('Use at most 100 characters') : '';
    if (nameError) return;
    busy = true;
    error = '';
    try {
      const ids = cameras.filter((d) => picked[d.id]).map((d) => d.id);
      // Those already in the group keep their place, new ones follow.
      const before = (group?.channels ?? []).map((c) => keyOf(c.deviceId, c.channel));
      const all = recorders.flatMap((d) => d.channels.map((c) => keyOf(d.id, c.index)));
      const channels = [...before, ...all.filter((k) => !before.includes(k))].filter((k) => ticked[k] && all.includes(k)).map(parseKey);
      if (group) {
        await app.core!.updateGroup(group.id, n, channels);
        for (const d of cameras) {
          const inIt = d.groupId === group.id;
          if (picked[d.id] && !inIt) await app.core!.updateDevice({ deviceId: d.id, groupId: group.id });
          else if (!picked[d.id] && inIt) await app.core!.updateDevice({ deviceId: d.id, groupId: '' });
        }
        toast(t('{name} saved.', { name: n }));
      } else {
        const g = await app.core!.addGroup(n, ids, channels);
        target?.oncreated?.(g.id);
        toast(t('Group {name} made: {count, plural, one {# camera} other {# cameras}}.', { name: n, count: ids.length + channels.length }));
      }
      await app.reloadDevices();
      busy = false;
      close();
    } catch (err) {
      error = errorText(err);
      await app.reloadDevices();
    } finally {
      busy = false;
    }
  }

  async function remove() {
    if (!group) return;
    busy = true;
    error = '';
    try {
      if (app.wallDevice === groupUnitId(group.id)) app.showAllDevices();
      await app.core!.removeGroup(group.id);
      await app.reloadDevices();
      toast(t('Group {name} removed. Its cameras stay in VNVR.', { name: group.name }));
      busy = false;
      close();
    } catch (err) {
      error = errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open={!!target && !removing} title={group ? t('Edit group {name}', { name: group.name }) : t('New camera group')} onclose={close}>
  <form id="group-form" class="vn-col" onsubmit={save} novalidate>
    <p class="app-group__intro">{t('Gather cameras under one name, also from different recorders. The group shows in the device list like a recorder, with its cameras under it.')}</p>
    <div class="vn-field" class:vn-field--error={nameError}>
      <label for="group-name">{t('Group name')}</label>
      <input id="group-name" class="vn-input" bind:value={name} maxlength="100" placeholder={t('Warehouse')} aria-invalid={!!nameError} aria-describedby="group-name-help" />
      {#if nameError}<span class="vn-field__help" id="group-name-help">{nameError}</span>{/if}
    </div>
    <fieldset class="app-group__cams">
      <legend>{t('Cameras in this group')}{count ? ` · ${count}` : ''}</legend>
      {#if cameras.length && recorders.length}<span class="vn-overline app-group__part">{t('Separate cameras')}</span>{/if}
      {#each cameras as d (d.id)}
        {@const other = otherGroup(d.groupId)}
        <label class="app-group__cam">
          <input type="checkbox" bind:checked={picked[d.id]} disabled={busy} />
          <span class="vn-col app-group__cam-text">
            <b>{d.name}</b>
            <small>
              <span class:vn-mono={!deviceAddress(d, t).cloud}>{deviceAddress(d, t).text}</span>
              {#if other}· {t('Now in {name}: ticking moves it here', { name: other })}{/if}
            </small>
          </span>
        </label>
      {/each}
      {#if recorders.length}
        <span class="vn-overline app-group__part">{t('Cameras of recorders')}</span>
        <p class="app-group__intro">{t('They stay in their recorder too, and can be in several groups.')}</p>
      {/if}
      {#each recorders as d (d.id)}
        {@const n = tickedOf(d)}
        <div class="app-group__rec">
          <button type="button" class="app-group__fold" class:app-group__fold--open={open[d.id]} aria-expanded={!!open[d.id]} onclick={() => (open[d.id] = !open[d.id])}>
            <ChevronDown size={14} /><b>{d.name}</b><small>{t('{chosen} of {total}', { chosen: n, total: d.channels.length })}</small>
          </button>
          {#if open[d.id]}<button type="button" class="vn-btn vn-btn--ghost vn-btn--sm" disabled={busy} onclick={() => tickAll(d)}>{n < d.channels.length ? t('Choose all') : t('Choose none')}</button>{/if}
        </div>
        {#if open[d.id]}
          <div class="app-group__chans">
            {#each d.channels as c (c.index)}
              <label class="app-group__cam app-group__cam--line">
                <input type="checkbox" bind:checked={ticked[keyOf(d.id, c.index)]} disabled={busy} />
                <span class="app-group__chan"><span>{c.name}</span><code>CH{String(c.index).padStart(2, '0')}</code></span>
              </label>
            {/each}
          </div>
        {/if}
      {/each}
      {#if !cameras.length && !recorders.length}
        <p class="app-group__intro">{t('No cameras yet. Add a device first, then put its cameras in a group.')}</p>
      {/if}
    </fieldset>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  </form>
  {#snippet footer()}
    {#if group}
      <button class="vn-btn vn-btn--ghost vn-btn--lg app-group__remove" disabled={busy} onclick={() => (removing = true)}><Trash />{t('Remove group')}</button>
    {/if}
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={close}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="group-form" disabled={busy}>
      {#if busy}<LoaderCircle class="app-spin" />{/if}{group ? t('Save') : t('Make group')}
    </button>
  {/snippet}
</Dialog>

<Dialog open={!!target && removing && !!group} size="sm" title={t('Remove group {name}?', { name: group?.name ?? '' })} onclose={() => !busy && (removing = false)}>
  {#if group}
    {@const members = groupCameras(app.devices, group)}
    <div class="vn-col">
      <p>{t('{count, plural, =0 {The group has no cameras.} one {Its # camera stays in VNVR, with its recordings and settings.} other {Its # cameras stay in VNVR, with their recordings and settings.}}', { count: members.length })}</p>
      {#if members.length}<p class="app-group__intro">{members.map((c) => c.channel.name).join(', ')}</p>{/if}
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
    </div>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={() => (removing = false)}>{t('Back')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={remove}>{t('Remove group')}</button>
  {/snippet}
</Dialog>

<style>
  .app-group__intro { margin: 0; font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .app-group__cams { border: 1px solid var(--line-100); border-radius: var(--radius-md); margin: 0; padding: var(--space-2) var(--space-3); display: flex; flex-direction: column; gap: var(--space-1); max-height: min(420px, 50vh); overflow: auto; }
  .app-group__cams legend { font-size: 13px; font-weight: 600; padding: 0 var(--space-1); }
  .app-group__cam { display: flex; align-items: flex-start; gap: var(--space-2); padding: var(--space-1) 0; cursor: pointer; }
  .app-group__cam input { margin-top: 3px; flex: none; }
  .app-group__cam-text { gap: 0; min-width: 0; }
  .app-group__cam-text b { font-weight: 600; font-size: 14px; overflow-wrap: anywhere; }
  .app-group__cam-text small { font-size: 12px; color: var(--ink-subtle); overflow-wrap: anywhere; }
  .app-group__part { margin-top: var(--space-1); }
  .app-group__rec { display: flex; align-items: center; gap: var(--space-2); min-height: 32px; }
  .app-group__fold { flex: 1; min-width: 0; display: flex; align-items: center; gap: var(--space-2); padding: var(--space-1) 0; border: 0; background: none; color: inherit; font: inherit; font-size: 14px; text-align: left; cursor: pointer; }
  .app-group__fold b { font-weight: 600; overflow-wrap: anywhere; }
  .app-group__fold small { flex: none; font-size: 12px; color: var(--ink-subtle); }
  .app-group__fold :global(svg) { flex: none; transform: rotate(-90deg); }
  .app-group__fold--open :global(svg) { transform: none; }
  .app-group__chans { padding-left: 22px; }
  .app-group__cam--line { align-items: center; }
  .app-group__cam--line input { margin: 0; }
  .app-group__chan { flex: 1; min-width: 0; display: flex; justify-content: space-between; gap: var(--space-2); font-size: 14px; }
  .app-group__chan span { overflow-wrap: anywhere; }
  .app-group__chan code { flex: none; font-size: 12px; color: var(--ink-subtle); }
  .app-group__remove { color: var(--danger); }
</style>
