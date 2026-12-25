<script lang="ts">
  // Camera group: a name and the separate cameras in it (RTSP links, single
  // IP cameras). A group shows in the device list like a recorder, its
  // cameras under it. Removing a group keeps its cameras, on their own.
  import { untrack } from 'svelte';
  import Dialog from './Dialog.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { deviceAddress } from '../lib/device-form.ts';
  import { groupUnitId, isCamera } from '../lib/device-tree.ts';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import Trash from '@lucide/svelte/icons/trash-2';

  const target = $derived(app.groupDialog);
  const group = $derived(target?.groupId ? app.group(target.groupId) : undefined);
  /** Cameras that can be in a group: this computer's own, one channel each. */
  const cameras = $derived(app.devices.filter((d) => !d.remote && isCamera(d)));
  let name = $state('');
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
      if (group) {
        if (n !== group.name) await app.core!.renameGroup(group.id, n);
        for (const d of cameras) {
          const inIt = d.groupId === group.id;
          if (picked[d.id] && !inIt) await app.core!.updateDevice({ deviceId: d.id, groupId: group.id });
          else if (!picked[d.id] && inIt) await app.core!.updateDevice({ deviceId: d.id, groupId: '' });
        }
        toast(t('{name} saved.', { name: n }));
      } else {
        const g = await app.core!.addGroup(n, ids);
        target?.oncreated?.(g.id);
        toast(t('Group {name} made: {count, plural, one {# camera} other {# cameras}}.', { name: n, count: ids.length }));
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
      toast(t('Group {name} removed. Its cameras stay, on their own.', { name: group.name }));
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
    <p class="app-group__intro">{t('Gather separate cameras under one name. The group shows in the device list like a recorder, with its cameras under it.')}</p>
    <div class="vn-field" class:vn-field--error={nameError}>
      <label for="group-name">{t('Group name')}</label>
      <input id="group-name" class="vn-input" bind:value={name} maxlength="100" placeholder={t('Warehouse')} aria-invalid={!!nameError} aria-describedby="group-name-help" />
      {#if nameError}<span class="vn-field__help" id="group-name-help">{nameError}</span>{/if}
    </div>
    <fieldset class="app-group__cams">
      <legend>{t('Cameras in this group')}</legend>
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
      {:else}
        <p class="app-group__intro">{t('No single cameras yet. Add a camera by its RTSP address or IP, then put it in a group.')}</p>
      {/each}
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
    {@const members = cameras.filter((d) => d.groupId === group.id)}
    <div class="vn-col">
      <p>{t('{count, plural, =0 {The group has no cameras.} one {Its # camera stays in VNVR, on its own, with its recordings and settings.} other {Its # cameras stay in VNVR, on their own, with their recordings and settings.}}', { count: members.length })}</p>
      {#if members.length}<p class="app-group__intro">{members.map((d) => d.name).join(', ')}</p>{/if}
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
  .app-group__cams { border: 1px solid var(--line-100); border-radius: var(--radius-md); margin: 0; padding: var(--space-2) var(--space-3); display: flex; flex-direction: column; gap: var(--space-1); max-height: 280px; overflow: auto; }
  .app-group__cams legend { font-size: 13px; font-weight: 600; padding: 0 var(--space-1); }
  .app-group__cam { display: flex; align-items: flex-start; gap: var(--space-2); padding: var(--space-1) 0; cursor: pointer; }
  .app-group__cam input { margin-top: 3px; flex: none; }
  .app-group__cam-text { gap: 0; min-width: 0; }
  .app-group__cam-text b { font-weight: 600; font-size: 14px; overflow-wrap: anywhere; }
  .app-group__cam-text small { font-size: 12px; color: var(--ink-subtle); overflow-wrap: anywhere; }
  .app-group__remove { color: var(--danger); }
</style>
