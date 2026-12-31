<script lang="ts">
  // Settings > Notifications: the accounts messages are sent from (any number
  // of Telegram bots, Zalo bots and Zalo Chat accounts) and a webhook. Which
  // events alert is set where they happen: camera alerts in the camera's
  // properties, AI alerts on the AI page. Every alert goes to each account that
  // is on; scenarios choose theirs.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { providerName } from '../lib/alert-text.ts';
  import { CHAT_LOGOS } from '../lib/chat-logos.ts';
  import { IDENTITY_PROVIDERS } from '../lib/notify.ts';
  import type { IdentityProvider, NotifyConfig, NotifyIdentity } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import IdentityDialog, { type IdentityGo } from './IdentityDialog.svelte';
  import WebhookCard from './WebhookCard.svelte';
  import Bell from '@lucide/svelte/icons/bell';
  import Plus from '@lucide/svelte/icons/plus';
  import Settings2 from '@lucide/svelte/icons/settings-2';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import QrCode from '@lucide/svelte/icons/qr-code';

  let config = $state<NotifyConfig | null>(null);
  let unavailable = $state(false);
  let go = $state<IdentityGo | null>(null);
  let removing = $state<NotifyIdentity | null>(null);
  let busy = $state('');
  let error = $state('');

  async function load() {
    try {
      config = (await app.core?.getNotifyConfig()) ?? null;
    } catch {
      unavailable = !config;
    }
  }
  $effect(() => {
    void app.notifyVersion;
    if (app.core) void load();
  });

  async function run(id: string, f: () => Promise<unknown>): Promise<boolean> {
    busy = id;
    error = '';
    try {
      await f();
      app.notifyVersion++;
      return true;
    } catch (e) {
      error = errorText(e);
      await load();
      return false;
    } finally {
      busy = '';
    }
  }
  const turn = (i: NotifyIdentity, enabled: boolean) =>
    run(i.id, () => app.core!.setIdentity({ id: i.id, name: i.name, enabled, control: !!i.control, chats: $state.snapshot(i.chats), quietStart: i.quietStart, quietEnd: i.quietEnd }));
  async function remove() {
    const i = removing;
    if (i && (await run(i.id, () => app.core!.removeIdentity(i.id, true)))) removing = null;
  }

  function about(p: IdentityProvider): string {
    switch (p) {
      case 'telegram':
        return t('Sends as a bot you create in Telegram.');
      case 'zalo':
        return t('Sends as a bot you create in Zalo (Zalo Bot Platform).');
      default:
        return t('Sends as a personal Zalo account, to its friends and groups. You sign in with a QR code. Not an official Zalo connection: use it at your own risk.');
    }
  }
  const chatsText = (i: NotifyIdentity) => (i.chats.length ? i.chats.map((c) => c.name || c.id).join(', ') : t('No chat yet'));
</script>

<section class="vn-section">
  <div class="vn-section__head"><Bell class="vn-ico--lg" /><h2>{t('Notification channels')}</h2></div>
  <div class="vn-card vn-col" style:gap="var(--space-2)">
    {#if unavailable}
      <p class="app-settings__note">{t('Alerts are not available with this VNVR service.')}</p>
    {:else}
      <p class="app-settings__note">
        {t('Add as many accounts as you need. Every alert goes to each account that is on; a scenario sends from the account you choose in it, also when its alerts are off. The computer running VNVR must stay on and online.')}
      </p>
      <p class="app-settings__note">
        {t('Which events alert is chosen per camera: camera alerts (covered, video lost, motion…) in the camera’s properties, AI alerts (people, vehicles) on the Monitoring page.')}
      </p>
    {/if}
  </div>
</section>

{#if config}
  {#if error && !removing}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {#each IDENTITY_PROVIDERS as p (p)}
    {@const Logo = CHAT_LOGOS[p]}
    {@const list = config.identities.filter((x) => x.provider === p)}
    <section class="vn-section">
      <div class="vn-section__head">
        <span class="ns-logo"><Logo size={32} /></span><h2>{providerName(p)}</h2>
        <span class="app-spacer"></span>
        <button type="button" class="vn-btn" onclick={() => (go = { provider: p, alerts: true })}>{#if p === 'zalochat'}<QrCode />{t('Sign in')}{:else}<Plus />{t('Add a bot')}{/if}</button>
      </div>
      <div class="vn-card ns-card">
        <p class="app-settings__note">{about(p)}</p>
        {#each list as i (i.id)}
          <div class="vn-row ns-row">
            <div class="ns-who">
              <span class="ns-name"><b>{i.name}</b>
                {#if i.state === 'lost'}<span class="vn-badge vn-badge--danger">{p === 'zalochat' ? t('Signed out') : t('Token refused')}</span>
                {:else if i.state !== 'ok'}<span class="vn-badge vn-badge--warn">{t('Not set up')}</span>{/if}
                {#if p === 'telegram' && i.control}<span class="vn-badge vn-badge--ok">{t('Telegram control')}</span>{/if}
              </span>
              {#if i.account && i.account !== i.name}<small>{i.account}</small>{/if}
              <small>{t('Chats: {names}', { names: chatsText(i) })}</small>
              {#if i.usedBy.length}<small>{t('Used by scenarios: {names}', { names: i.usedBy.join(', ') })}</small>{/if}
            </div>
            {#if i.state === 'lost' && p === 'zalochat'}<button type="button" class="vn-btn" onclick={() => (go = { provider: p, id: i.id, again: true })}><QrCode />{t('Sign in again', { context: 'button' })}</button>{/if}
            <label class="vn-switch" title={t('Send alerts through {name}', { name: i.name })}>
              <input type="checkbox" checked={i.enabled} disabled={!!busy} aria-label={t('Send alerts through {name}', { name: i.name })} onchange={(e) => void turn(i, e.currentTarget.checked)} />
              <span class="vn-switch__track"></span>
            </label>
            <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Set up {name}', { name: i.name })} title={t('Set up {name}', { name: i.name })} onclick={() => (go = { provider: p, id: i.id })}><Settings2 /></button>
            <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Remove {name}', { name: i.name })} title={t('Remove {name}', { name: i.name })} onclick={() => { error = ''; removing = i; }}><Trash2 /></button>
          </div>
        {/each}
      </div>
    </section>
  {/each}
  <WebhookCard {config} onsaved={(c) => { config = c; app.notifyVersion++; }} />
{:else if !unavailable}
  <p class="app-settings__note">{t('Loading…')}</p>
{/if}

<IdentityDialog {go} onclose={() => (go = null)} onsaved={() => app.notifyVersion++} />

<Dialog open={!!removing} title={t('Remove “{name}”?', { name: removing?.name ?? '' })} size="sm" onclose={() => busy || (removing = null)}>
  {#if removing}
    <div class="vn-col" style:gap="var(--space-3)">
      <p class="ns-p">{removing.provider === 'zalochat' ? t('VNVR signs this account out and forgets the sign-in and the chats chosen here. The Zalo account itself, its friends and messages stay.') : t('VNVR forgets the token of this bot and its chats. The bot itself stays in {name}.', { name: removing.provider === 'telegram' ? 'Telegram' : 'Zalo' })}</p>
      {#if removing.enabled}<p class="ns-p">{t('Alerts no longer go to its chats.')}</p>{/if}
      {#if removing.usedBy.length}
        <div class="vn-banner vn-banner--warn" role="note"><div>{t('These scenarios send through it and will not send until you choose another account in them: {names}', { names: removing.usedBy.join(', ') })}</div></div>
      {/if}
      <p class="ns-p">{t('This cannot be undone. To use it again, add it anew.')}</p>
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
    </div>
  {/if}
  {#snippet footer()}
    <button type="button" class="vn-btn" disabled={!!busy} onclick={() => (removing = null)}>{t('Cancel')}</button>
    <button type="button" class="vn-btn vn-btn--danger" disabled={!!busy} onclick={() => void remove()}>{t('Remove')}</button>
  {/snippet}
</Dialog>

<style>
  .ns-logo { display: inline-flex; flex: none; filter: drop-shadow(0 0 1px var(--line-200)); }
  .ns-card { gap: var(--space-2); }
  .ns-row { flex-wrap: wrap; }
  .ns-who { flex: 1 1 220px; min-width: 0; display: flex; flex-direction: column; gap: 2px; overflow-wrap: anywhere; }
  .ns-name { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); font-size: 14px; line-height: 20px; }
  .ns-who small { font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .ns-p { margin: 0; font-size: 14px; line-height: 21px; }
</style>
