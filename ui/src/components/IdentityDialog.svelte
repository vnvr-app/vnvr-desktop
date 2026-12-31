<script lang="ts" module>
  import type { IdentityProvider } from '../core/index.ts';
  /** What the window is opened for: a new account, or the one of id. */
  export interface IdentityGo {
    provider: IdentityProvider;
    id?: string;
    /** Sign the account of id in again. */
    again?: boolean;
    /** A new account gets alerts. */
    alerts?: boolean;
  }
</script>

<script lang="ts">
  // Adds or changes one account messages are sent from. A bot starts with its
  // token, a Zalo Chat account with the risk and a QR code; then the chats.
  // Opened from the settings and from the blocks of a scenario.
  import type { NotifyIdentity } from '../core/index.ts';
  import { openExternal } from '../core/tauri.ts';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { providerName } from '../lib/alert-text.ts';
  import { CHAT_LOGOS } from '../lib/chat-logos.ts';
  import { addChats, identityFormFrom, isBot, testErrorText, toIdentitySet, tokenProblem, type IdentityForm } from '../lib/notify.ts';
  import BotLink from './BotLink.svelte';
  import Dialog from './Dialog.svelte';
  import ThreadPicker from './ThreadPicker.svelte';
  import ZaloQR from './ZaloQR.svelte';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import Plus from '@lucide/svelte/icons/plus';
  import Send from '@lucide/svelte/icons/send';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import X from '@lucide/svelte/icons/x';

  interface Props {
    go: IdentityGo | null;
    onclose: () => void;
    /** After each save, also of a new account before its chats are chosen. */
    onsaved: (id: string) => void;
  }
  let { go, onclose, onsaved }: Props = $props();

  // Where anyone can check what signs in to Zalo.
  const ZCA_URL = 'https://github.com/RFS-ADRENO/zca-js';
  let step = $state<'load' | 'token' | 'risk' | 'qr' | 'edit'>('load');
  let me = $state<NotifyIdentity | null>(null);
  let form = $state<IdentityForm | null>(null);
  let token = $state('');
  let typed = $state('');
  let busy = $state<'save' | 'test' | null>(null);
  let error = $state('');
  let notice = $state('');
  let result = $state<HTMLElement>();
  $effect(() => {
    if (notice || error) result?.scrollIntoView({ block: 'nearest' });
  });

  const provider = $derived(go?.provider ?? 'telegram');
  const Logo = $derived(CHAT_LOGOS[provider]);

  $effect(() => {
    if (!go) return;
    const { id, again, provider: p } = go;
    me = form = null;
    token = typed = error = notice = '';
    busy = null;
    step = !id ? (p === 'zalochat' ? 'risk' : 'token') : again ? 'risk' : 'load';
    if (id && !again) void edit(id);
  });

  async function edit(id: string) {
    error = '';
    try {
      const i = (await app.core!.getNotifyConfig()).identities.find((x) => x.id === id);
      if (!i) throw new Error(t('This account was removed.'));
      me = i;
      form = identityFormFrom(i);
      step = 'edit';
    } catch (e) {
      error = errorText(e);
    }
  }

  async function addBot() {
    if (!isBot(provider) || busy) return;
    if ((error = tokenProblem(provider, token))) return;
    busy = 'save';
    try {
      const i = await app.core!.setIdentity({ provider, token: token.trim(), name: '', enabled: !!go?.alerts, chats: [] });
      token = '';
      notice = t('Token works: {name}', { name: i.account ?? i.name });
      onsaved(i.id);
      me = i;
      form = identityFormFrom(i);
      step = 'edit';
    } catch (e) {
      error = testErrorText(provider, e);
    } finally {
      busy = null;
    }
  }

  async function save(): Promise<boolean> {
    if (!me || !form || busy) return false;
    error = notice = '';
    if (isBot(provider) && form.token.trim() && (error = tokenProblem(provider, form.token))) return false;
    if (typed.trim() && !addTyped()) return false;
    busy = 'save';
    try {
      me = await app.core!.setIdentity(toIdentitySet(me.id, $state.snapshot(form) as IdentityForm));
      form.token = '';
      form.name = me.name;
      onsaved(me.id);
      return true;
    } catch (e) {
      error = testErrorText(provider, e);
      return false;
    } finally {
      busy = null;
    }
  }
  async function test() {
    if (!(await save()) || !me) return;
    busy = 'test';
    try {
      const n = await app.core!.testNotify(me.id);
      notice = t('{count, plural, one {Test message sent to # chat.} other {Test message sent to # chats.}}', { count: n });
    } catch (e) {
      error = testErrorText(provider, e);
    } finally {
      busy = null;
    }
  }
  function addTyped(): boolean {
    if (!form) return false;
    if ((error = addChats(provider, form.chats, typed))) return false;
    typed = '';
    return true;
  }
  /** The core saved the chat already: the form follows, with what else was changed in it. */
  function linked(id: string, name: string) {
    if (form && !form.chats.some((c) => c.id === id)) form.chats.push({ id, name });
    if (me) onsaved(me.id);
  }
  const title = $derived(step === 'risk' || step === 'qr' ? t('Sign in to Zalo Chat') : step === 'token' ? (provider === 'telegram' ? t('Add a Telegram bot') : t('Add a Zalo bot')) : (me?.name ?? providerName(provider)));
  const fid = (s: string) => `identity-${s}`;
</script>

<Dialog open={!!go} {title} persistent onclose={() => busy || onclose()}>
  <div class="id">
    <div class="app-inline id__who"><span class="id__logo"><Logo size={32} /></span><span>{providerName(provider)}{#if me?.account}<small>{me.account}</small>{/if}</span></div>

    {#if step === 'token'}
      <ol>
        {#if provider === 'telegram'}
          <li>{t('In Telegram, open @BotFather, send /newbot and follow the steps. It replies with the bot token.')}</li>
          <li>{t('Paste the token below. VNVR checks it, then helps you connect a chat.')}</li>
        {:else}
          <li>{t('In the Zalo app, search for “Zalo Bot Manager”, open it and choose Create bot. The name must start with “Bot”.')}</li>
          <li>{t('Zalo sends you the bot token in a message. Paste it below: VNVR checks it, then helps you connect a chat.')}</li>
        {/if}
      </ol>
      {#if provider === 'zalo'}<p class="note">{t('A free Zalo bot can send about 3,000 messages a month; after that Zalo stops it until the next month.')}</p>{/if}
      <form class="vn-field" onsubmit={(e) => { e.preventDefault(); void addBot(); }}>
        <label for={fid('new')}>{t('Bot token')}</label>
        <input id={fid('new')} class="vn-input vn-input--mono" type="password" autocomplete="off" spellcheck="false" placeholder="123456789:AA…" bind:value={token} />
        <span class="vn-field__help">{t('Kept encrypted on this computer and never shown again.')}</span>
      </form>
    {:else if step === 'risk'}
      <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div><b>{t('Zalo may lock or ban this account.')}</b> {t('This is not an official Zalo connection. VNVR signs in like Zalo Web through zca-js, an open source library that Zalo neither makes nor supports; its authors warn of the same.')}</div></div>
      <ul>
        <li><b>{t('You connect the account and use it at your own risk. VNVR is not responsible if Zalo locks or bans it.')}</b></li>
        <li>{t('Use a spare Zalo account, not one you depend on. VNVR cannot get a locked account back.')}</li>
        <li>{t('Anyone who uses VNVR on this computer, here or remotely, and may change settings can send as this account.')}</li>
        <li>{t('VNVR reads the names of its friends and groups, so that you can choose where to send. It does not read messages.')}</li>
        <li>{t('Zalo may sign the account out at any time, for example when you open Zalo Web elsewhere. VNVR then tells you to sign in again.')}</li>
        <li>{t('The sign-in is kept encrypted on this computer until you remove the account.')}</li>
      </ul>
      <div class="id__source">
        <p>{t('zca-js is public. Read its source code and its authors’ warning before you sign in.')}</p>
        <button type="button" class="vn-btn vn-btn--soft" onclick={() => void openExternal(`${ZCA_URL}#readme`).catch(() => undefined)}><ExternalLink />{t('Open zca-js on GitHub')}</button>
        <small>{ZCA_URL}</small>
      </div>
      <p class="note">{t('A Zalo bot has no such risk. Choose it when a bot is enough.')}</p>
    {:else if step === 'qr'}
      <ZaloQR id={go?.id} alerts={!!go?.alerts} ondone={(id) => { onsaved(id); void edit(id); }} />
    {:else if step === 'edit' && form && me}
      <div class="id__two">
        <div class="vn-field">
          <label for={fid('name')}>{t('Name')}</label>
          <input id={fid('name')} class="vn-input" maxlength="60" autocomplete="off" placeholder={me.account || providerName(provider)} bind:value={form.name} />
          <span class="vn-field__help">{t('Only in VNVR, to tell your accounts apart.')}</span>
        </div>
        {#if isBot(provider)}
          <div class="vn-field">
            <label for={fid('token')}>{t('Bot token')}</label>
            <input id={fid('token')} class="vn-input vn-input--mono" type="password" autocomplete="off" spellcheck="false" placeholder={me.tokenMasked ?? '123456789:AA…'} bind:value={form.token} />
            <span class="vn-field__help">{t('Saved. Type a new token only to replace it.')}</span>
          </div>
        {/if}
      </div>

      <div class="vn-field">
        <span class="id__label">{t('Chats it may send to')}</span>
        {#if form.chats.length}
          <ul class="id__chats">
            {#each form.chats as c, k (c.id)}
              <li>
                <input class="vn-input" maxlength="60" autocomplete="off" aria-label={t('Name of this chat')} placeholder={t('Name of this chat')} bind:value={c.name} />
                <small>{provider === 'zalochat' ? (c.id.startsWith('group:') ? t('Group') : t('Friend')) : c.id}</small>
                <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Remove this chat')} title={t('Remove this chat')} onclick={() => form!.chats.splice(k, 1)}><X /></button>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="note">{t('No chat yet, so nothing can be sent.')}</p>
        {/if}
      </div>
      {#if isBot(provider)}
        <BotLink id={me.id} {provider} onlinked={linked} />
        <div class="vn-field">
          <label for={fid('chat')}>{t('Or type a chat id')}</label>
          <div class="app-inline">
            <input id={fid('chat')} class="vn-input vn-input--mono" autocomplete="off" spellcheck="false" placeholder={provider === 'telegram' ? '-1001234567890' : '6ede9afa66b88fe6d6a9'} bind:value={typed} onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); addTyped(); } }} />
            <button type="button" class="vn-btn" disabled={!typed.trim()} onclick={addTyped}><Plus />{t('Add')}</button>
          </div>
        </div>
      {:else}
        <ThreadPicker id={me.id} chats={form.chats} onchange={(l) => (form!.chats = l)} />
      {/if}

      <label class="id__check"><input type="checkbox" bind:checked={form.enabled} /><span><b>{t('Send alerts here')}</b><small>{t('Every camera and AI alert goes to these chats. Scenarios can send here either way.')}</small></span></label>
      {#if provider === 'telegram'}
        <label class="id__check"><input type="checkbox" bind:checked={form.control} /><span><b>{t('Allow control from Telegram')}</b><small>{t('Private chats connected above can send /menu, take camera pictures, pause AI, toggle scenarios, and confirm faces.')}</small></span></label>
      {/if}
      <div class="id__quiet">
        <label class="id__check"><input type="checkbox" bind:checked={form.quiet} /><span><b>{t('Quiet hours')}</b><small>{t('No alerts between these times (this computer’s clock).')}</small></span></label>
        <div class="app-time-range">
          <input class="vn-input" type="time" aria-label={t('From')} disabled={!form.quiet} bind:value={form.quietStart} />
          <span aria-hidden="true">–</span>
          <input class="vn-input" type="time" aria-label={t('To')} disabled={!form.quiet} bind:value={form.quietEnd} />
        </div>
      </div>
      {#if me.usedBy.length}<p class="note">{t('Used by scenarios: {names}', { names: me.usedBy.join(', ') })}</p>{/if}
    {:else if !error}
      <p class="note">{t('Loading…')}</p>
    {/if}
    {#if notice || error}
      <div bind:this={result}>
        {#if notice}<p class="id__ok" role="status"><CircleCheck />{notice}</p>{/if}
        {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
      </div>
    {/if}
  </div>
  {#snippet footer()}
    {#if step === 'edit'}
      <button type="button" class="vn-btn" disabled={!!busy || !form?.chats.length} onclick={() => void test()}><Send />{busy === 'test' ? t('Sending…') : t('Save and send a test')}</button>
      <button type="button" class="vn-btn vn-btn--primary" disabled={!!busy} onclick={async () => { if (await save()) onclose(); }}>{t('Save')}</button>
    {:else}
      <button type="button" class="vn-btn" disabled={!!busy} onclick={onclose}>{t('Cancel')}</button>
      {#if step === 'token'}<button type="button" class="vn-btn vn-btn--primary" disabled={!!busy || !token.trim()} onclick={() => void addBot()}>{busy ? t('Checking…') : t('Check and add')}</button>
      {:else if step === 'risk'}<button type="button" class="vn-btn vn-btn--primary" onclick={() => (step = 'qr')}>{t('I use it at my own risk, sign in')}</button>{/if}
    {/if}
  {/snippet}
</Dialog>

<style>
  .id { display: flex; flex-direction: column; gap: var(--space-4); font-size: 14px; line-height: 21px; }
  .id__who { gap: var(--space-3); font-weight: 600; }
  .id__who small { display: block; font-weight: 400; font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .id__source { display: grid; justify-items: start; gap: var(--space-2); }
  .id__source p { margin: 0; }
  .id__source small { color: var(--ink-muted); user-select: text; overflow-wrap: anywhere; }
  .id__logo { display: inline-flex; flex: none; filter: drop-shadow(0 0 1px var(--line-200)); }
  ol, ul { margin: 0; padding-left: 20px; display: flex; flex-direction: column; gap: 6px; }
  .note { margin: 0; font-size: 13px; line-height: 19px; color: var(--ink-muted); }
  .id__two { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: var(--space-4); align-items: start; }
  .id__label { font-size: 13px; font-weight: 600; line-height: 18px; }
  .id__chats { list-style: none; padding: 0; gap: var(--space-2); }
  .id__chats li { display: flex; align-items: center; gap: var(--space-2); }
  .id__chats .vn-input { flex: 1; min-width: 0; }
  .id__chats small { flex: 0 1 40%; font-size: 12px; line-height: 16px; color: var(--ink-muted); overflow-wrap: anywhere; }
  .id .app-inline .vn-input { flex: 1; min-width: 0; }
  .id__check { display: flex; align-items: center; gap: var(--space-3); cursor: pointer; }
  .id__check input { width: 18px; height: 18px; margin: 0; flex: none; accent-color: var(--brand-fill); }
  .id__check b { font-weight: 500; }
  .id__check small { display: block; font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .id__quiet { display: flex; align-items: center; gap: var(--space-3); }
  .id__quiet .id__check { flex: 1; min-width: 0; }
  @media (max-width: 560px) { .id__quiet { flex-direction: column; align-items: flex-start; } }
  .id__ok { margin: 0; display: flex; align-items: center; gap: var(--space-2); font-size: 13px; color: var(--ok); }
  .id__ok :global(svg) { width: 18px; height: 18px; flex: none; }
</style>
