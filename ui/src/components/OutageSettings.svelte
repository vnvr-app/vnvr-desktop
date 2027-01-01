<script lang="ts">
  // What is watched for lost connections, how long to wait, and where the
  // messages go. Giving up some of the watch is confirmed first.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { providerName } from '../lib/alert-text.ts';
  import { awayText, outageLosses, sameTarget, targetsOf } from '../lib/outages.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import type { NotifyConfig, NotifyIdentity, OutageConfig, OutageDevice, Outages, OutageTarget } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    open: boolean;
    config: OutageConfig;
    devices: OutageDevice[];
    onclose: () => void;
    onsaved: (d: Outages) => void;
  }
  let { open, config, devices, onclose, onsaved }: Props = $props();

  const WAITS = [60, 120, 300, 600, 1800, 3600];
  let form = $state<OutageConfig | null>(null);
  let quiet = $state(false);
  let from = $state('22:00');
  let to = $state('06:00');
  let accounts = $state<NotifyConfig | null>(null);
  let losses = $state<string[]>([]);
  let busy = $state(false);
  let error = $state('');

  // The form is filled when the dialog opens; a refresh behind it changes nothing.
  let was = false;
  $effect(() => {
    if (open && !was) {
      form = structuredClone($state.snapshot(config)) as OutageConfig;
      quiet = !!form.quietStart;
      from = form.quietStart || '22:00';
      to = form.quietEnd || '06:00';
      error = '';
      losses = [];
      void app.core?.getNotifyConfig().then((c) => (accounts = c), () => (accounts = null));
    }
    was = open;
  });

  const webhook = $derived(!!accounts?.ready.includes('webhook'));
  /** Somebody can be chosen. */
  const any = $derived(webhook || !!accounts?.identities.some((i) => i.chats.length));
  function trouble(i: NotifyIdentity): string {
    if (i.state === 'lost') return i.provider === 'zalochat' ? t('{name} is signed out.', { name: i.name }) : t('The token of {name} is no longer accepted.', { name: i.name });
    if (i.state === 'token') return t('{name} has no token.', { name: i.name });
    return i.chats.length ? '' : t('No chat is linked to {name} yet.', { name: i.name });
  }
  const problem = $derived.by(() => {
    if (!form?.enabled || !form.send) return '';
    if (accounts && !any) return t('There is nobody to send to yet. Add a Telegram or Zalo account and link a chat first.');
    if (!kept(form.to).length) return t('Choose at least one person or group to send to.');
    if (quiet && (!from || !to || from === to)) return t('Enter two different times for the quiet hours.');
    return '';
  });

  /** Without those no longer linked, once the accounts are known. */
  const kept = (to: OutageTarget[]) => (accounts ? targetsOf(to, accounts).map((x) => x.target) : to);
  function result(): OutageConfig {
    const f = $state.snapshot(form!) as OutageConfig;
    return { ...f, to: kept(f.to), quietStart: quiet ? from : '', quietEnd: quiet ? to : '' };
  }
  const nameOf = (id: string, channel?: number) => {
    const d = devices.find((x) => x.id === id);
    const c = channel ? d?.cameras.find((x) => x.channel === channel) : undefined;
    return c ? `${c.name} (${d?.name ?? ''})` : (d?.name ?? id);
  };
  const toggle = <T,>(list: T[], x: T, on: boolean, same: (a: T, b: T) => boolean = (a, b) => a === b) => (on ? [...list, x] : list.filter((y) => !same(x, y)));

  function submit() {
    if (problem) return void (error = problem);
    losses = outageLosses(config, result(), nameOf);
    if (!losses.length) void save();
  }
  async function save() {
    busy = true;
    error = '';
    try {
      const d = await app.core!.setOutageConfig(result());
      losses = [];
      toast(t('Saved'));
      onsaved(d);
    } catch (e) {
      losses = [];
      error = errorText(e);
    } finally {
      busy = false;
    }
  }
</script>

{#snippet who(x: OutageTarget, name: string)}
  <label class="os-check"><input type="checkbox" checked={form!.to.some((y) => sameTarget(x, y))} onchange={(e) => (form!.to = toggle(form!.to, x, e.currentTarget.checked, sameTarget))} />{name}</label>
{/snippet}

<Dialog open={open} persistent title={t('Alerts for lost connections')} onclose={() => busy || onclose()}>
  {#if form}
    <div>
      <label class="app-setting">
        <span class="app-setting__label"><b>{t('Watch devices, cameras and recording')}</b><span>{t('Checked every 30 seconds, without loading the recorder. A login that was refused is not tried again for an hour, so the account is not locked.')}</span></span>
        <span class="vn-switch"><input type="checkbox" bind:checked={form.enabled} /><span class="vn-switch__track"></span></span>
      </label>
      {#if form.enabled}
        <label class="app-setting">
          <span class="app-setting__label"><b>{t('Wait before alerting')}</b><span>{t('A loss shorter than this is not told and not kept: a recorder that restarts needs about two minutes.')}</span></span>
          <select class="vn-input" bind:value={form.waitSec}>
            {#each WAITS.includes(form.waitSec) ? WAITS : [...WAITS, form.waitSec].sort((a, b) => a - b) as w (w)}<option value={w}>{awayText(w)}</option>{/each}
          </select>
        </label>
        <label class="app-setting">
          <span class="app-setting__label"><b>{t('Send a message')}</b><span>{t('When something is lost and when it is back. What is lost together comes in one message.')}</span></span>
          <span class="vn-switch"><input type="checkbox" bind:checked={form.send} /><span class="vn-switch__track"></span></span>
        </label>
        {#if form.send}
          <div class="app-setting">
            <div class="app-setting__label">
              <b>{t('Send to')}</b>
              {#if accounts && !any}
                <span>{t('There is nobody to send to yet. Add a Telegram or Zalo account and link a chat first.')}</span>
              {:else if accounts}
                <span>{t('Only the people and groups you tick get the messages. Tick at least one.')}</span>
                {#each accounts.identities as i (i.id)}
                  <div class="os-from" role="group" aria-label={i.name}>
                    <b>{i.name}{#if providerName(i.provider) !== i.name}<small>{providerName(i.provider)}</small>{/if}</b>
                    {#if trouble(i)}<span>{trouble(i)}</span>{/if}
                    {#each i.chats as c (c.id)}{@render who({ account: i.id, chat: c.id }, c.name || c.id)}{/each}
                  </div>
                {/each}
                {#if webhook}<div class="os-from">{@render who({ account: 'webhook' }, t('Webhook'))}</div>{/if}
              {/if}
            </div>
            <button type="button" class="vn-btn" onclick={() => { onclose(); app.openSettings('notifications'); }}>{t('Open Notifications')}</button>
          </div>
          <div class="app-setting">
            <label class="app-setting__label" for="os-quiet"><b>{t('Quiet hours')}</b><span>{t('Nothing is sent in this time; one message at the end sums up what is still lost and what came back. The quiet hours of each account do not apply here.')}</span></label>
            <label class="vn-switch"><input id="os-quiet" type="checkbox" bind:checked={quiet} /><span class="vn-switch__track"></span></label>
          </div>
          {#if quiet}
            <div class="app-time-range">
              <input class="vn-input" type="time" aria-label={t('From')} bind:value={from} />
              <span aria-hidden="true">–</span>
              <input class="vn-input" type="time" aria-label={t('To')} bind:value={to} />
            </div>
          {/if}
        {/if}
        {#if devices.length}
          <div class="app-setting os-devices">
            <div class="app-setting__label"><b>{t('What is watched')}</b><span>{t('New devices are watched at once. Clear the ones you switch off yourself.')}</span></div>
            <div class="os-list">
              {#each devices as d (d.id)}
                {@const on = !form.offDevices.includes(d.id)}
                <label class="os-check"><input type="checkbox" checked={on} onchange={(e) => (form!.offDevices = toggle(form!.offDevices, d.id, !e.currentTarget.checked))} /><b>{d.name}</b></label>
                {#if on && d.cameras.length}
                  <details>
                    <summary>{t('{count, plural, one {# camera} other {# cameras}}', { count: d.cameras.length })}{#if form.offCameras.some((c) => c.deviceId === d.id)}, {t('{count} not watched', { count: form.offCameras.filter((c) => c.deviceId === d.id).length })}{/if}</summary>
                    <div class="os-cams">
                      {#each d.cameras as c (c.channel)}
                        <label class="os-check"><input type="checkbox" checked={!form.offCameras.some((x) => x.deviceId === d.id && x.channel === c.channel)}
                          onchange={(e) => (form!.offCameras = toggle(form!.offCameras, { deviceId: d.id, channel: c.channel }, !e.currentTarget.checked, (a, b) => a.deviceId === b.deviceId && a.channel === b.channel))} />{c.name}</label>
                      {/each}
                    </div>
                  </details>
                {/if}
              {/each}
            </div>
          </div>
        {/if}
        <p class="app-settings__note">{t('This computer does the watching. If it loses power or its network, it cannot send a message; it tells you once it runs again.')}</p>
      {/if}
    </div>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  {/if}
  {#snippet footer()}
    <button type="button" class="vn-btn" disabled={busy} onclick={onclose}>{t('Cancel')}</button>
    <button type="button" class="vn-btn vn-btn--primary" disabled={busy} onclick={submit}>{t('Save')}</button>
  {/snippet}
</Dialog>

<Dialog open={losses.length > 0} size="sm" title={t('Watch less?')} onclose={() => busy || (losses = [])}>
  <div class="vn-col" style:gap="var(--space-3)">
    {#each losses as l (l)}<div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{l}</div></div>{/each}
    <p class="os-p">{t('You can change this back at any time.')}</p>
  </div>
  {#snippet footer()}
    <button type="button" class="vn-btn" disabled={busy} onclick={() => (losses = [])}>{t('Cancel')}</button>
    <button type="button" class="vn-btn vn-btn--danger" disabled={busy} onclick={() => void save()}>{t('Save anyway')}</button>
  {/snippet}
</Dialog>

<style>
  .os-check { display: flex; align-items: center; gap: var(--space-2); font-size: 14px; line-height: 20px; padding: 3px 0; overflow-wrap: anywhere; }
  .os-check input { flex: none; width: 16px; height: 16px; margin: 0; }
  .os-from { padding-top: var(--space-2); }
  .os-from > b { display: flex; flex-wrap: wrap; gap: var(--space-2); font-size: 14px; line-height: 20px; }
  .os-from small { font-size: 13px; font-weight: 400; color: var(--ink-muted); }
  .os-from > span { font-size: 13px; line-height: 20px; color: var(--ink-muted); }
  .app-setting__label .os-check { color: var(--ink); }
  .os-devices { flex-direction: column; align-items: stretch; }
  .os-list { display: flex; flex-direction: column; gap: 2px; }
  .os-list details { padding-left: var(--space-5); }
  .os-list summary { font-size: 13px; line-height: 20px; color: var(--ink-muted); cursor: pointer; }
  .os-cams { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); column-gap: var(--space-4); padding: var(--space-1) 0; }
  .app-time-range { padding-bottom: var(--space-3); }
  .os-p { margin: 0; font-size: 14px; line-height: 21px; }
</style>
