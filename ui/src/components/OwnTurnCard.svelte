<script lang="ts">
  // The owner's own Cloudflare TURN key on the Hub page
  // (docs/reference/hub-protocol.md, "The owner's own TURN"): video between
  // devices that cannot connect directly goes through their account.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { hubErrorText } from '../lib/hub.ts';
  import Dialog from './Dialog.svelte';
  import Waypoints from '@lucide/svelte/icons/waypoints';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  const own = $derived(app.hub?.ownTurn);
  const lan = $derived(app.hub?.relay.mode === 'lan');

  let editing = $state(false);
  let removing = $state(false);
  let busy = $state(false);
  let error = $state('');
  let keyId = $state('');
  let token = $state('');
  const ready = $derived(/^[0-9a-f]{32}$/.test(keyId.trim()) && token.trim() !== '');

  function edit() {
    keyId = own?.keyId ?? '';
    token = '';
    error = '';
    editing = true;
  }

  function close() {
    if (busy) return;
    editing = removing = false;
    token = '';
    error = '';
  }

  async function save(id: string, secret: string) {
    busy = true;
    error = '';
    try {
      app.hub = await app.core!.setOwnTurn(id, secret);
      editing = removing = false;
      token = '';
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
    }
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (ready && !busy) void save(keyId.trim(), token.trim());
  }
</script>

<section class="vn-section">
  <div class="vn-section__head"><Waypoints class="vn-ico--lg" /><h2>{t('Your own TURN server')}</h2></div>
  <div class="vn-card vn-col" style:gap="var(--space-3)">
    <p class="app-settings__note">{t('When two devices cannot connect directly, their video goes through a TURN server. With your own Cloudflare TURN key it goes through your Cloudflare account and uses none of the monthly HD remote viewing.')}</p>
    {#if own}
      <div class="vn-row" style:border="0" style:padding="0">
        <div class="vn-row__main">
          <b>{t('Cloudflare TURN')}</b>
          <span class="vn-mono">{own.keyId}</span>
        </div>
        <span class="vn-badge" class:vn-badge--ok={own.state === 'ok'} class:vn-badge--warn={own.state === 'refused' || own.state === 'unreachable'}>
          <span class="vn-badge__dot"></span>{own.state === 'refused' ? t('Key refused') : own.state === 'unreachable' ? t('Cloudflare not reachable') : own.state === 'ok' ? t('Working') : t('Saved')}
        </span>
        <button class="vn-btn vn-btn--ghost" onclick={edit}>{t('Change')}</button>
        <button class="vn-btn vn-btn--danger" onclick={() => { error = ''; removing = true; }}>{t('Remove')}</button>
      </div>
      {#if own.state === 'refused'}
        <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{t('Cloudflare refused the key the last time a device connected, so the relay’s TURN server is used. The key may have been deleted in Cloudflare.')}</div></div>
      {:else if own.state === 'unreachable'}
        <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{t('Cloudflare did not answer the last time a device connected, so the relay’s TURN server is used. VNVR tries again at the next connection.')}</div></div>
      {/if}
      {#if lan}<p class="app-settings__note">{t('Not used now: with LAN only, devices connect on this network and need no TURN server.')}</p>{/if}
    {:else}
      <div><button class="vn-btn vn-btn--soft" onclick={edit}><KeyRound />{t('Add a Cloudflare TURN key')}</button></div>
    {/if}
  </div>
</section>

<Dialog open={editing} title={t('Cloudflare TURN key')} onclose={close}>
  <form id="own-turn" class="vn-col" style:gap="var(--space-4)" onsubmit={submit}>
    <p class="app-settings__note">{t('In the Cloudflare dashboard, open Realtime › TURN Server and create a key. Cloudflare shows its API token only once.')}</p>
    <div class="vn-field">
      <label for="own-turn-id">{t('Key ID')}</label>
      <input id="own-turn-id" class="vn-input vn-input--mono" spellcheck="false" autocomplete="off" maxlength="64" placeholder={t('32 letters and digits')} bind:value={keyId} disabled={busy} />
    </div>
    <div class="vn-field">
      <label for="own-turn-token">{t('API token')}</label>
      <input id="own-turn-token" class="vn-input vn-input--mono" type="password" autocomplete="new-password" maxlength="512" bind:value={token} disabled={busy} />
    </div>
    <div class="vn-banner vn-banner--warn"><TriangleAlert /><div>
      <b>{t('Before you save')}</b>
      <ul class="app-own-turn__list">
        <li>{t('Cloudflare bills your account: 1,000 GB a month are free, then about $0.05 per GB. An hour of HD video is about 2 GB. VNVR cannot see or cap this usage.')}</li>
        <li>{t('Video stays encrypted end to end. Cloudflare sees the IP addresses of the devices, when they connect and how much they send.')}</li>
        <li>{t('The API token stays on this computer. Paired devices get only temporary credentials that last 24 hours, even if you revoke the device sooner.')}</li>
        <li>{t('Paired devices need this version of VNVR or newer. Older ones keep using the relay’s TURN server.')}</li>
      </ul>
    </div></div>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  </form>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={close}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" type="submit" form="own-turn" disabled={busy || !ready}>{#if busy}<LoaderCircle class="app-spin" />{/if}{t('Check and save')}</button>
  {/snippet}
</Dialog>

<Dialog open={removing} size="sm" title={t('Remove your TURN key?')} onclose={close}>
  <p>{t('Devices that cannot connect directly go back to the relay’s TURN server and its limits the next time they connect. The key is deleted from this computer; delete it in Cloudflare too if you no longer need it.')}</p>
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={close}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={() => void save('', '')}>{t('Remove')}</button>
  {/snippet}
</Dialog>

<style>
  .app-own-turn__list { margin: var(--space-2) 0 0; padding-left: 18px; display: grid; gap: var(--space-2); }
</style>
