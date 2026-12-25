<script lang="ts">
  // The internet address of this network and whether the provider shares it (CGNAT).
  import { app } from '../../../lib/app.svelte.ts';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { wanVerdict, type WanVerdict } from '../../../lib/installer-shared/net/wan.ts';
  import { failText } from './text.ts';

  const VERDICTS: Record<WanVerdict, { kind: string; fact: () => string; action: () => string }> = {
    cgnat: { kind: 'vn-banner--danger', fact: () => t('The provider shares this address (CGNAT)'), action: () => t('Opening ports on the router does not work. Use a Hub, P2P, or ask the provider for a public address.') },
    nat: { kind: 'vn-banner--warn', fact: () => t('The router is behind another router'), action: () => t('Open the port on both routers, or set the outer one to bridge mode.') },
    public: { kind: '', fact: () => t('The router has the public address'), action: () => t('Opening a port on this router can work.') },
    differs: { kind: 'vn-banner--warn', fact: () => t('The router’s address is not the one the internet sees'), action: () => t('The provider may translate addresses, or this computer is not on that router. Check both, then ask the provider.') },
  };

  let outside = $state('');
  let router = $state('');
  let busy = $state(false);
  let error = $state('');
  const verdict = $derived(outside ? wanVerdict(router, outside) : null);

  async function look() {
    busy = true;
    error = '';
    try {
      outside = (await app.core!.site<{ publicIp: string }>('field.wan')).publicIp;
    } catch (e) {
      outside = '';
      error = failText(e);
    } finally {
      busy = false;
    }
  }
</script>

<div class="vn-col">
  <p class="app-inspector__note">{t('Join the site’s network first. The address is asked from the speed test server (Cloudflare).')}</p>
  <div class="app-actions"><button class="vn-btn vn-btn--primary" disabled={busy} onclick={look}>{busy ? t('Checking…') : t('Ask the internet for the address')}</button></div>
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {#if outside}
    <dl class="vn-kv"><dt>{t('Seen from the internet')}</dt><dd class="vn-mono">{outside}</dd></dl>
    <div class="vn-field">
      <label for="wan-router">{t('Router’s WAN address')}</label>
      <input id="wan-router" class="vn-input vn-input--mono" bind:value={router} autocomplete="off" spellcheck="false" />
      <span class="vn-field__help">{t('Read it on the router’s status page.')}</span>
    </div>
    {#if verdict}
      {@const v = VERDICTS[verdict]}
      <div class="vn-banner {v.kind}" role="status"><div><b>{v.fact()}.</b> {v.action()}</div></div>
    {/if}
  {/if}
</div>
