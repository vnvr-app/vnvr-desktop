<script lang="ts">
  // Turns the events a recorder or camera sends on or off. Turning them off
  // says first exactly what relies on them and stops; VNVR's own AI goes on.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { eventUses } from '../lib/device-events.ts';
  import type { DeviceEventsInfo } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  const id = $derived(app.eventsDeviceId);
  const device = $derived(id ? app.device(id) : undefined);
  /** What the dialog was opened for; the device's own state changes once saved. */
  let turnOn = $state(false);
  let info = $state<DeviceEventsInfo | null>(null);
  let busy = $state(false);
  let error = $state('');

  let asked = 0;
  function load() {
    const d = device;
    const n = ++asked;
    info = null;
    error = '';
    if (!d || d.eventsOff) return;
    app.core!.deviceEvents(d.id).then(
      (x) => { if (n === asked) info = x; },
      (e) => { if (n === asked) error = errorText(e); },
    );
  }
  let shownFor: string | null = null;
  $effect(() => {
    if (id === shownFor) return;
    shownFor = id;
    turnOn = !!device?.eventsOff;
    load();
  });

  const uses = $derived(info && device ? eventUses(info, device) : []);
  const close = () => { if (!busy) app.eventsDeviceId = null; };

  async function save() {
    const d = device;
    if (!d) return;
    busy = true;
    error = '';
    try {
      await app.core!.setDeviceEvents(d.id, turnOn);
      await app.reloadDevices();
      toast(turnOn ? t('Events of {name} are on.', { name: d.name }) : t('Events of {name} are off.', { name: d.name }));
      busy = false;
      close();
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open={!!device} title={device ? (turnOn ? t('Turn on events of {name}?', { name: device.name }) : t('Turn off events of {name}?', { name: device.name })) : ''} onclose={close}>
  <div class="vn-col de">
    {#if turnOn}
      <p>{t('VNVR receives the events of this device again, such as motion, line crossing, video loss and a covered camera. Each is saved, most with a picture, and the recording, alerts and scenarios that rely on them run again.')}</p>
      <p>{t('If motion detection is on in the device, there can be many events.')}</p>
    {:else}
      <p>{t('VNVR stops receiving every event this device sends, such as motion, line crossing, video loss and a covered camera. None is saved, pictured or reported.')}</p>
      {#if uses.length}
        <div class="vn-banner vn-banner--warn" role="alert">
          <TriangleAlert />
          <div>
            <b>{t('What will change')}</b>
            <ul>{#each uses as u (u)}<li>{u}</li>{/each}</ul>
          </div>
        </div>
      {:else if info}
        <p>{t('No recording, alert or scenario relies on the events of this device.')}</p>
      {:else if !error}
        <p class="app-inline" role="status"><LoaderCircle class="app-spin" />{t('Checking what relies on them')}</p>
      {/if}
      <p>{t('Live view, continuous recording, VNVR’s AI and lost connection alerts go on as before. Events already saved stay in the list.')}</p>
    {/if}
    {#if error}
      <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
      {#if !turnOn && !info}<div><button class="vn-btn vn-btn--soft" onclick={load}>{t('Try again')}</button></div>{/if}
    {/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={close}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--lg {turnOn ? 'vn-btn--primary' : 'vn-btn--danger'}" disabled={busy || (!turnOn && !info)} onclick={() => void save()}>
      {#if busy}<LoaderCircle class="app-spin" />{/if}{turnOn ? t('Turn on events') : t('Turn off events')}
    </button>
  {/snippet}
</Dialog>

<style>
  .de p { margin: 0; line-height: 20px; }
  .de ul { margin: var(--space-1) 0 0; padding-left: var(--space-4); display: flex; flex-direction: column; gap: var(--space-1); }
  .de li { overflow-wrap: anywhere; }
</style>
