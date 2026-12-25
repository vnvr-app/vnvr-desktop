<script lang="ts">
  // Checks a bot token and links a chat without typing ids: VNVR shows a 6-digit code, the user sends it to
  // the bot (privately or in a group with the bot), and the core saves the
  // token and that chat and switches the channel on.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { testErrorText } from '../lib/notify.ts';
  import { RpcError, ErrorCode, type NotifyConfig, type NotifyLinkState } from '../core/index.ts';
  import Link2 from '@lucide/svelte/icons/link-2';
  import BadgeCheck from '@lucide/svelte/icons/badge-check';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    id: 'telegram' | 'zalo';
    /** The token typed in the card ('' = use the saved one). */
    token: string;
    hasToken: boolean;
    /** After a chat was linked, with every provider. */
    onlinked: (c: NotifyConfig) => void;
  }
  let { id, token, hasToken, onlinked }: Props = $props();

  let busy = $state<'verify' | 'link' | null>(null);
  let botName = $state('');
  let error = $state('');
  let webhook = $state(false);
  let link = $state<NotifyLinkState | null>(null);
  let now = $state(Date.now());

  const typed = $derived(token.trim());
  const canUse = $derived(!!typed || hasToken);
  const waiting = $derived(link?.state === 'waiting');
  const left = $derived(link?.expiresAt ? Math.max(0, Math.round((new Date(link.expiresAt).getTime() - now) / 1000)) : 0);
  const code = $derived(link?.code ? `${link.code.slice(0, 3)} ${link.code.slice(3)}` : '');

  // A new token typed: what was checked no longer applies.
  $effect(() => {
    void typed;
    botName = '';
    webhook = false;
  });

  // While waiting, ask the core every 2 s and tick the countdown.
  $effect(() => {
    if (!waiting || !app.core) return;
    const core = app.core;
    let gone = false;
    const tick = setInterval(() => (now = Date.now()), 1000);
    const poll = setInterval(async () => {
      try {
        const st = await core.linkStatus(id);
        if (gone) return;
        link = st;
        if (st.state === 'linked') onlinked(await core.getNotifyConfig());
        if (st.state === 'failed' && st.error) error = testErrorText(id, new RpcError(st.error.code, st.error.message));
      } catch {
        /* try again on the next tick */
      }
    }, 2000);
    return () => {
      gone = true;
      clearInterval(tick);
      clearInterval(poll);
    };
  });

  function fail(e: unknown) {
    const err = RpcError.from(e);
    if (err.code === ErrorCode.Unsupported) {
      webhook = true;
      return;
    }
    error = testErrorText(id, e);
  }

  async function verify() {
    if (!app.core) return;
    busy = 'verify';
    error = '';
    try {
      botName = (await app.core.verifyBot(id, typed || undefined)).botName;
    } catch (e) {
      botName = '';
      fail(e);
    } finally {
      busy = null;
    }
  }

  async function start(removeWebhook = false) {
    if (!app.core) return;
    busy = 'link';
    error = '';
    webhook = false;
    try {
      link = await app.core.startLink(id, typed || undefined, removeWebhook);
      botName = link.botName ?? botName;
      now = Date.now();
    } catch (e) {
      fail(e);
    } finally {
      busy = null;
    }
  }

  async function cancel() {
    await app.core?.cancelLink(id).catch(() => {});
    link = null;
  }

  const mmss = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
</script>

<div class="app-link-box">
  <div class="app-inline app-link-box__actions">
    <button type="button" class="vn-btn" disabled={!canUse || !!busy || waiting} onclick={verify}>
      <BadgeCheck />{busy === 'verify' ? t('Checking…') : t('Check token')}
    </button>
    <button type="button" class="vn-btn vn-btn--primary" disabled={!canUse || !!busy || waiting} onclick={() => start()}>
      <Link2 />{busy === 'link' ? t('Starting…') : t('Connect a chat')}
    </button>
    {#if botName && !waiting}
      <span class="app-link-box__ok"><CircleCheck />{t('Token works: {name}', { name: botName })}</span>
    {/if}
  </div>
  {#if !canUse}
    <p class="app-link-box__note">{t('Paste the bot token first.')}</p>
  {/if}

  {#if waiting && link}
    <div class="app-link-box__code" role="status" aria-live="polite">
      <div class="app-link-box__digits">{code}</div>
      <p>
        {id === 'zalo'
          ? t('Send this code to {bot} in Zalo: in a private chat, or in a group where the bot was added (type @, choose the bot, then the code).', { bot: link.botName || t('your bot') })
          : t('Send this code to {bot} in Telegram: press Start in a private chat, or add the bot to a group and send it there.', { bot: link.botName || t('your bot') })}
      </p>
      <p class="app-link-box__note">{t('Waiting for the code… {time} left.', { time: mmss(left) })}</p>
      <button type="button" class="vn-btn vn-btn--ghost" onclick={cancel}>{t('Cancel')}</button>
    </div>
  {:else if link?.state === 'linked'}
    <div class="app-link-box__ok" role="status">
      <CircleCheck />{t('Connected: {chat}. Alerts will arrive there.', { chat: link.chatName || link.chatId || '' })}
    </div>
  {:else if link?.state === 'expired'}
    <p class="app-link-box__note">{t('The code expired. Press Connect a chat for a new one.')}</p>
  {/if}

  {#if webhook}
    <div class="vn-banner vn-banner--warn" role="alert">
      <TriangleAlert />
      <div>
        <div>{t('This bot sends its messages to a webhook of another service, so VNVR cannot read the code. Removing the webhook stops that service from receiving the bot’s messages.')}</div>
        <button type="button" class="vn-btn app-link-box__fix" disabled={!!busy} onclick={() => start(true)}>{t('Remove the webhook and continue')}</button>
      </div>
    </div>
  {/if}
  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}
</div>

<style>
  .app-link-box { display: flex; flex-direction: column; gap: var(--space-3); }
  .app-link-box__actions { flex-wrap: wrap; }
  .app-link-box__ok { display: inline-flex; align-items: center; gap: var(--space-2); font-size: 13px; color: var(--ok); }
  .app-link-box__ok :global(svg) { width: 18px; height: 18px; }
  .app-link-box__note { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .app-link-box__code { display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-2); padding: var(--space-4); border-radius: var(--radius-md); background: var(--bg-200); }
  .app-link-box__code p { margin: 0; font-size: 14px; }
  .app-link-box__digits { font-family: var(--font-mono); font-size: 32px; font-weight: 600; letter-spacing: .12em; }
  .app-link-box__fix { margin-top: var(--space-2); }
</style>
