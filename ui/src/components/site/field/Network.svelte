<script lang="ts">
  // Ping, ports and route of an address. Nothing is sent to the device beyond
  // opening and closing connections.
  import { app } from '../../../lib/app.svelte.ts';
  import { t } from '../../../lib/i18n.svelte.ts';

  const PORT_NAMES: Record<number, string> = { 80: 'HTTP', 443: 'HTTPS', 554: 'RTSP', 8000: 'Hikvision SDK', 37777: 'Dahua', 34567: 'XMeye', 2020: 'Tapo ONVIF', 8899: 'ONVIF' };
  type Ping = { sent: number; received: number; ms?: number };
  type Port = { port: number; open: boolean };
  type Trace = { supported: boolean; reached: boolean; hops: { ttl: number; ip?: string; ms?: number }[] };

  let host = $state('');
  let extra = $state('');
  let busy = $state(false);
  let tracing = $state(false);
  let error = $state('');
  let result = $state<(Ping & { host: string; ports: Port[] }) | null>(null);
  let trace = $state<Trace | null>(null);

  const badPort = $derived(extra !== '' && !(Number.isInteger(Number(extra)) && Number(extra) >= 1 && Number(extra) <= 65535));
  const refused = () => t('This address could not be checked. Look at what you typed.');

  async function run(e: SubmitEvent) {
    e.preventDefault();
    const h = host.trim();
    if (!h || busy || badPort) return;
    busy = true;
    error = '';
    result = null;
    try {
      const ports = extra ? [...Object.keys(PORT_NAMES).map(Number), Number(extra)] : undefined;
      const [p, s] = await Promise.all([
        app.core!.site<Ping>('field.ping', { host: h }),
        app.core!.site<{ ports: Port[] }>('field.ports', ports ? { host: h, ports } : { host: h }),
      ]);
      result = { host: h, ...p, ports: s.ports };
    } catch {
      error = refused();
    } finally {
      busy = false;
    }
  }

  async function route() {
    tracing = true;
    error = '';
    trace = null;
    try {
      trace = await app.core!.site<Trace>('field.trace', { host: host.trim() });
    } catch {
      error = refused();
    } finally {
      tracing = false;
    }
  }
</script>

<form class="vn-col" onsubmit={run} novalidate>
  <div class="vn-field">
    <label for="net-host">{t('Address')}</label>
    <input id="net-host" class="vn-input vn-input--mono" placeholder="192.168.1.64" bind:value={host} autocomplete="off" spellcheck="false" />
  </div>
  <div class="vn-field" class:vn-field--error={badPort}>
    <label for="net-port">{t('Another port')}</label>
    <input placeholder={t('Optional')} id="net-port" class="vn-input vn-input--mono" inputmode="numeric" bind:value={extra} autocomplete="off" />
    {#if badPort}<span class="vn-field__help">{t('Enter a port from 1 to 65535.')}</span>{/if}
  </div>
  <div class="app-actions">
    <button type="submit" class="vn-btn vn-btn--primary" disabled={busy || !host.trim() || badPort}>{busy ? t('Checking…') : t('Start the check')}</button>
    <button type="button" class="vn-btn" disabled={tracing || !host.trim()} onclick={route}>{tracing ? t('Tracing… up to 40 seconds') : t('Trace the route')}</button>
  </div>
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {#if result}
    <p><b class="vn-mono">{result.host}</b> · {result.received ? t('{received} of {sent} answers, {ms} ms', { received: result.received, sent: result.sent, ms: result.ms ?? 1 }) : t('No answer')}</p>
    <p class="app-inspector__note">{t('Measured by opening connections, not by ICMP ping.')}</p>
    <div>
      {#each result.ports as p (p.port)}
        <div class="vn-row">
          <div class="vn-row__main"><b>{[p.port, PORT_NAMES[p.port]].filter(Boolean).join(' ')}</b></div>
          <span class="vn-badge" class:vn-badge--ok={p.open}>{p.open ? t('Open') : t('Closed')}</span>
        </div>
      {/each}
    </div>
  {/if}
  {#if trace}
    {#if trace.supported}
      <p>{trace.reached ? t('{count, plural, one {Reached in # hop} other {Reached in # hops}}', { count: trace.hops.length }) : t('The destination did not answer')}</p>
      <div>
        {#each trace.hops as h (h.ttl)}
          <div class="vn-row">
            <div class="vn-row__main"><b class="vn-mono">{h.ttl}. {h.ip ?? t('No answer')}</b></div>
            {#if h.ms}<span>{h.ms} ms</span>{/if}
          </div>
        {/each}
      </div>
    {:else}
      <p>{t('Tracing the route is not possible on this computer’s system.')}</p>
    {/if}
  {/if}
</form>
