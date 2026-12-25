<script lang="ts">
  // One notification channel in Settings → Notifications: Telegram, Zalo Bot
  // or a webhook. Each card is saved and tested on its own. Which events
  // alert is not here: camera alerts are set in the camera's properties, AI
  // alerts on the AI page, and every alert goes to each channel that is on.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import {
    botFormFrom,
    botFormProblems,
    testErrorText,
    toBotSet,
    toWebhookSet,
    turnOnAtSetup,
    webhookFormFrom,
    webhookFormProblems,
    type BotForm,
    type WebhookForm,
  } from '../lib/notify.ts';
  import { providerName } from '../lib/alert-text.ts';
  import BotLink from './BotLink.svelte';
  import type { NotifyConfig, NotifyConfigSet, NotifyProviderId } from '../core/index.ts';
  import Send from '@lucide/svelte/icons/send';
  import MessageCircle from '@lucide/svelte/icons/message-circle';
  import Webhook from '@lucide/svelte/icons/webhook';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    id: NotifyProviderId;
    config: NotifyConfig;
    /** After a save, with every provider. */
    onsaved: (c: NotifyConfig) => void;
  }
  let { id, config, onsaved }: Props = $props();

  const isHook = $derived(id === 'webhook');
  const bot = $derived(id === 'webhook' ? null : config[id]);
  const hook = $derived(config.webhook);
  const ready = $derived(config.ready.includes(id));
  const enabled = $derived(isHook ? hook.enabled : !!bot?.enabled);

  // The form is built once from the saved config and kept while editing.
  let botForm = $state<BotForm | null>(null);
  let hookForm = $state<WebhookForm | null>(null);
  $effect.pre(() => {
    if (id === 'webhook') {
      if (!hookForm) hookForm = webhookFormFrom(config.webhook);
    } else if (!botForm) botForm = botFormFrom(config[id]);
  });

  let busy = $state<'save' | 'test' | null>(null);
  let error = $state('');
  let notice = $state('');
  let tried = $state(false);

  const problems = $derived(
    id === 'webhook' ? (hookForm ? webhookFormProblems(hookForm, hook.hasUrl) : []) : botForm && bot ? botFormProblems(id, botForm, bot.hasToken) : [],
  );
  const fid = (s: string) => `np-${id}-${s}`;
  /** Quiet hours are in both kinds of form. */
  const qf = $derived(botForm ?? hookForm);

  function body(extra?: { token?: string; url?: string; secret?: string; enabled?: boolean }): NotifyConfigSet {
    if (id === 'webhook') return { webhook: { ...toWebhookSet(hookForm!), ...extra } };
    return { [id]: { ...toBotSet(botForm!), ...extra } };
  }

  async function save(extra?: Parameters<typeof body>[0]): Promise<boolean> {
    if (!app.core) return false;
    tried = true;
    error = '';
    notice = '';
    if (!extra && problems.length) return false;
    if (!extra) {
      if (botForm && bot) turnOnAtSetup(botForm, botForm.token, bot.hasToken);
      if (hookForm) turnOnAtSetup(hookForm, hookForm.url, hook.hasUrl);
    }
    try {
      const c = await app.core.setNotifyConfig(body(extra));
      onsaved(c);
      // Keep what the user sees (and may still be editing); only typed secrets go.
      if (botForm) botForm.token = '';
      if (hookForm) {
        hookForm.url = '';
        hookForm.secret = '';
      }
      if (extra?.enabled === false) {
        if (botForm) botForm.enabled = false;
        if (hookForm) hookForm.enabled = false;
      }
      tried = false;
      return true;
    } catch (e) {
      error = errorText(e);
      return false;
    }
  }

  async function onSave() {
    busy = 'save';
    try {
      if (await save()) notice = t('Saved.');
    } finally {
      busy = null;
    }
  }

  async function onTest() {
    busy = 'test';
    try {
      if (!(await save())) return;
      const n = await app.core!.testNotify(id);
      notice = isHook
        ? t('Test sent to the webhook.')
        : t('{count, plural, one {Test message sent to # chat.} other {Test message sent to # chats.}}', { count: n });
      if (!enabled) notice += ' ' + t('The channel is off, so alerts are not sent yet: turn it on above.');
    } catch (e) {
      error = testErrorText(id, e);
    } finally {
      busy = null;
    }
  }

  // The switch in the heading turns the channel on or off at once (it
  // saves this card, as Save does).
  const formEnabled = $derived(isHook ? !!hookForm?.enabled : !!botForm?.enabled);
  const switchLabel = $derived(
    id === 'telegram' ? t('Send alerts to Telegram') : id === 'zalo' ? t('Send alerts to Zalo') : t('Send alerts to the webhook'),
  );
  async function onToggle(on: boolean) {
    const f = botForm ?? hookForm;
    if (!f) return;
    const was = f.enabled;
    f.enabled = on;
    busy = 'save';
    try {
      if (await save({ enabled: on })) notice = on ? t('Alerts are sent through this channel.') : t('Alerts are no longer sent through this channel.');
      else f.enabled = was;
    } finally {
      busy = null;
    }
  }

  async function remove(what: 'token' | 'url' | 'secret') {
    busy = 'save';
    try {
      // Without its token or address the channel cannot send, so it is switched off too.
      await save(what === 'secret' ? { secret: '' } : { [what]: '', enabled: false });
    } finally {
      busy = null;
    }
  }
</script>

<section class="vn-section">
  <div class="vn-section__head">
    {#if isHook}<Webhook class="vn-ico--lg" />{:else if id === 'zalo'}<MessageCircle class="vn-ico--lg" />{:else}<Send class="vn-ico--lg" />{/if}
    <h2>{providerName(id)}</h2>
    <span class="app-spacer"></span>
    {#if enabled && !ready}
      <span class="vn-badge vn-badge--warn" title={isHook ? t('Add the address to send alerts.') : t('Add the bot token and a chat to send alerts.')}>{t('Not set up')}</span>
    {/if}
    <label class="vn-switch app-np-switch" title={switchLabel}>
      <input type="checkbox" checked={formEnabled} disabled={!!busy} aria-label={switchLabel} onchange={(e) => void onToggle(e.currentTarget.checked)} />
      <span class="vn-switch__track"></span>
    </label>
  </div>
  <div class="vn-card">
    <form class="vn-col" style:gap="var(--space-4)" onsubmit={(e) => { e.preventDefault(); void onSave(); }}>
      {#if botForm && bot}
        <p class="app-settings__note">
          {id === 'telegram'
            ? t('A Telegram bot sends each alert, with the event picture when there is one, to your chats.')
            : t('A Zalo bot (Zalo Bot Platform) sends each alert, with the event picture when there is one, to your chats.')}
        </p>
        <details class="app-help">
          <summary>{id === 'telegram' ? t('How to create a Telegram bot') : t('How to create a Zalo bot')}</summary>
          {#if id === 'telegram'}
            <ol>
              <li>{t('In Telegram, open @BotFather, send /newbot and follow the steps. It replies with the bot token.')}</li>
              <li>{t('Paste the token below and press Check token: VNVR shows the bot’s name.')}</li>
              <li>{t('Press Connect a chat and send the 6-digit code to the bot, in a private chat or in a group where you added it. VNVR saves that chat.')}</li>
            </ol>
          {:else}
            <ol>
              <li>{t('In the Zalo app, search for “Zalo Bot Manager”, open it and choose Create bot. The name must start with “Bot”.')}</li>
              <li>{t('Zalo sends you the bot token in a message. Paste it below and press Check token: VNVR shows the bot’s name.')}</li>
              <li>{t('Press Connect a chat and send the 6-digit code to the bot: in a private chat, or in a group where you added the bot (type @, pick the bot, then the code). VNVR saves that chat.')}</li>
            </ol>
            <p class="app-help__note">{t('A free Zalo bot can send about 3,000 messages a month; after that Zalo stops it until the next month.')}</p>
          {/if}
        </details>

        <div class="app-np-fields">
          <div class="vn-field">
            <label for={fid('token')}>{t('Bot token')}</label>
            <input
              id={fid('token')}
              class="vn-input vn-input--mono"
              type="password"
              autocomplete="off"
              spellcheck="false"
              placeholder={bot.hasToken ? bot.tokenMasked : '123456789:AA…'}
              bind:value={botForm.token}
            />
            <span class="vn-field__help">
              {#if bot.hasToken}
                {t('Saved. Type a new token only to replace it.')}
                <button type="button" class="app-link" disabled={!!busy} onclick={() => remove('token')}>{t('Remove token')}</button>
              {:else}
                {t('Kept encrypted on this computer and never shown again.')}
              {/if}
            </span>
          </div>
          <div class="vn-field">
            <label for={fid('chats')}>{t('Chat ids')}</label>
            <textarea id={fid('chats')} class="vn-input vn-input--mono app-textarea" rows="2" spellcheck="false" placeholder={id === 'telegram' ? '-1001234567890' : ''} bind:value={botForm.chats}></textarea>
            <span class="vn-field__help">{t('Filled in by Connect a chat. You can also type ids, one per line, up to 10.')}</span>
          </div>
        </div>
        <BotLink
          id={id === 'zalo' ? 'zalo' : 'telegram'}
          token={botForm.token}
          hasToken={bot.hasToken}
          onlinked={(c) => {
            onsaved(c);
            if (botForm) {
              botForm.token = '';
              botForm.enabled = true;
              botForm.chats = (id === 'zalo' ? c.zalo : c.telegram).chatIds.join('\n');
            }
          }}
        />
      {:else if hookForm}
        <p class="app-settings__note">
          {t('VNVR sends each alert as JSON in a POST request to this address (type "vnvr.alert": the event, a text, and the picture in base64 when there is one). Use it to connect home automation, chat tools or your own system.')}
        </p>
        <div class="app-np-fields">
          <div class="vn-field">
            <label for={fid('url')}>{t('Address')}</label>
            <input
              id={fid('url')}
              class="vn-input vn-input--mono"
              type="url"
              autocomplete="off"
              spellcheck="false"
              placeholder={hook.hasUrl ? hook.urlMasked : 'https://example.com/hooks/vnvr'}
              bind:value={hookForm.url}
            />
            <span class="vn-field__help">
              {#if hook.hasUrl}
                {t('Saved. Type a new address only to replace it.')}
                <button type="button" class="app-link" disabled={!!busy} onclick={() => remove('url')}>{t('Remove address')}</button>
              {:else}
                {t('The address may hold a key, so it is kept encrypted and shown only by its host.')}
              {/if}
            </span>
          </div>
          <div class="vn-field">
            <label for={fid('secret')}>{t('Signing secret')}</label>
            <input id={fid('secret')} class="vn-input vn-input--mono" type="password" autocomplete="off" spellcheck="false" placeholder={hook.hasSecret ? '••••••••' : t('Optional')} bind:value={hookForm.secret} />
            <span class="vn-field__help">
              {t('Signs each request: header X-VNVR-Signature: sha256=<HMAC of the body>.')}
              {#if hook.hasSecret}
                <button type="button" class="app-link" disabled={!!busy} onclick={() => remove('secret')}>{t('Remove secret')}</button>
              {/if}
            </span>
          </div>
        </div>
      {/if}

      {#if qf}
        <div class="app-setting">
          <div class="app-setting__label">
            <label class="app-check">
              <input type="checkbox" bind:checked={qf.quiet} />
              <span><b>{t('Quiet hours')}</b></span>
            </label>
            <span>{t('Nothing is sent through this channel between these times (this computer’s clock).')}</span>
          </div>
          <div class="app-time-range">
            <input class="vn-input" type="time" aria-label={t('From')} disabled={!qf.quiet} bind:value={qf.quietStart} />
            <span aria-hidden="true">–</span>
            <input class="vn-input" type="time" aria-label={t('To')} disabled={!qf.quiet} bind:value={qf.quietEnd} />
          </div>
        </div>
      {/if}

      {#if tried && problems.length}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{#each problems as p (p)}<div>{p}</div>{/each}</div></div>
      {/if}
      {#if error}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
      {/if}
      <div class="app-np-actions">
        <div class="app-np-status" role="status">
          {#if notice}<span class="app-np-ok"><CircleCheck />{notice}</span>{/if}
        </div>
        <button type="button" class="vn-btn" disabled={!!busy} onclick={onTest}><Send />{busy === 'test' ? t('Sending…') : t('Send test')}</button>
        <button type="submit" class="vn-btn vn-btn--primary" disabled={!!busy}>{t('Save')}</button>
      </div>
    </form>
  </div>
</section>

<style>
  .app-check { display: inline-flex; align-items: center; gap: var(--space-2); font-size: 14px; cursor: pointer; }
  .app-check b { font-weight: 500; }
  .app-help { font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .app-help summary { cursor: pointer; color: var(--brand); }
  .app-help__note { margin: var(--space-2) 0 0; }
  .app-help ol { margin: var(--space-2) 0 0; padding-left: var(--space-5); display: flex; flex-direction: column; gap: var(--space-1); }
  .app-textarea { height: auto; min-height: 40px; padding-top: 8px; padding-bottom: 8px; resize: vertical; }
  .app-link { border: 0; background: none; padding: 0; color: var(--brand); font: inherit; cursor: pointer; }
  .app-link:disabled { opacity: 0.5; cursor: default; }
  .app-np-ok { display: inline-flex; align-items: center; gap: var(--space-2); font-size: 13px; color: var(--ok); }
  .app-np-ok :global(svg) { width: 18px; height: 18px; }
  .app-np-actions { display: flex; align-items: center; gap: var(--space-2); }
  .app-np-status { flex: 1; min-width: 0; }
  .app-np-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4) var(--space-5); align-items: start; }
  @media (max-width: 720px) { .app-np-fields { grid-template-columns: minmax(0, 1fr); } }
  .app-np-switch { margin-left: var(--space-2); }
</style>
