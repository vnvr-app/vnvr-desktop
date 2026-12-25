<script lang="ts">
  // Bulk IP for devices found by a scan and not added yet: the installer picks
  // the new cameras, a first address and the shared network settings, and
  // VNVR gives each its address in turn.
  // Each device is checked by MAC first, so a camera still on a factory
  // default address never gets another camera's settings.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { ipRange, maskBits, parseIPv4, sameSubnet } from '../lib/device-config.ts';
  import { VENDOR_LABELS } from '../lib/device-form.ts';
  import type { Found } from '../core/index.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { found, onclose, ondone }: { found: Found[]; onclose: () => void; ondone: () => void } = $props();

  const usable = $derived(found.filter((f) => f.vendor && f.vendor !== 'rtsp' && f.activated !== false));
  const keyOf = (f: Found) => f.host + (f.mac ?? '');

  // Every usable device starts selected; this holds the ones the user unticks.
  let off = $state<Record<string, boolean>>({});

  // svelte-ignore state_referenced_locally
  const first = found.find((f) => f.vendor)?.host ?? '192.168.1.100';
  let start = $state(first.replace(/\.\d+$/, '.101'));
  let mask = $state('255.255.255.0');
  let gateway = $state(first.replace(/\.\d+$/, '.1'));
  let dns1 = $state('8.8.8.8');
  let dns2 = $state('');
  let username = $state('admin');
  let password = $state('');

  type Row = { state: 'wait' | 'busy' | 'ok' | 'skip' | 'fail'; text?: string };
  let rows = $state<Record<string, Row>>({});
  let running = $state(false);
  // Writing addresses is shown once more, with what can go wrong, before it runs.
  let asking = $state(false);
  let ack = $state(false);
  let ran = $state(false);

  const chosen = $derived(usable.filter((f) => !off[keyOf(f)]));
  const taken = $derived([...app.devices.map((d) => d.host), ...found.map((f) => f.host).filter((h) => !chosen.some((c) => c.host === h))]);
  const plan = $derived(maskBits(mask) && parseIPv4(start) ? ipRange(start, chosen.length, mask, taken) : []);

  const errors = $derived.by(() => {
    const e: Record<string, string> = {};
    if (!parseIPv4(start)) e.start = t('Enter an IPv4 address, like 192.168.1.64.');
    if (!maskBits(mask)) e.mask = t('Enter a valid subnet mask, like 255.255.255.0.');
    if (gateway && !parseIPv4(gateway)) e.gateway = t('Enter an IPv4 address, like 192.168.1.1.');
    else if (gateway && maskBits(mask) && parseIPv4(start) && !sameSubnet(parseIPv4(start)!, parseIPv4(gateway)!, maskBits(mask)!)) e.gateway = t('The gateway must be in the same subnet as the address ({subnet}).', { subnet: `${start}/${maskBits(mask)}` });
    for (const [k, v] of [['dns1', dns1], ['dns2', dns2]] as const) if (v && !parseIPv4(v)) e[k] = t('Enter an IPv4 address, like 8.8.8.8.');
    if (!password) e.password = t('Enter the password of the new devices.');
    if (chosen.length && plan.length < chosen.length) e.start = t('Not enough free addresses in this subnet after {address}.', { address: start });
    return e;
  });
  const ok = $derived(chosen.length > 0 && Object.keys(errors).length === 0);

  async function run() {
    if (!ok || !app.core) return;
    running = true;
    ran = true;
    const list = chosen.map((f, i) => ({ f, to: plan[i] }));
    for (const { f } of list) rows[keyOf(f)] = { state: 'wait' };
    for (const { f, to } of list) {
      const k = keyOf(f);
      if (f.host === to) {
        rows[k] = { state: 'skip', text: t('Already at this address') };
        continue;
      }
      rows[k] = { state: 'busy' };
      try {
        const r = await app.core.setFoundNetwork({
          host: f.host,
          port: f.port,
          vendor: f.vendor!,
          mac: f.mac,
          username,
          password,
          network: { dhcp: false, address: to, mask, gateway, dns1, dns2 },
          force: true,
        });
        if (!r.applied) rows[k] = { state: 'fail', text: r.check.errors.map((e) => t(e.message, e.params)).join(' ') };
        else if (r.state === 'back') rows[k] = { state: 'ok', text: to };
        else if (r.state === 'unchanged') rows[k] = { state: 'fail', text: t('The device kept its old address {host}. It may have refused the change.', { host: f.host }) };
        else rows[k] = { state: 'fail', text: t('Set to {address}, but VNVR cannot reach it there yet.', { address: to }) };
      } catch (e) {
        rows[k] = { state: 'fail', text: errorText(e) };
      }
    }
    running = false;
  }
</script>

<div class="vn-card vn-col app-bulk" aria-busy={running}>
  <div class="vn-card__title">{t('Set addresses for new devices')}</div>
  <p class="app-cfg__note">{t('VNVR gives each selected device the next free address, one after another. Connect new cameras that share a factory address one at a time.')}</p>

  <div class="vn-grid">
    <div class="vn-field" class:vn-field--error={errors.start}>
      <label for="bulk-start">{t('First address')}</label>
      <input id="bulk-start" class="vn-input vn-input--mono" inputmode="decimal" bind:value={start} disabled={running} />
      <span class="vn-field__help">{errors.start ?? ''}</span>
    </div>
    <div class="vn-field" class:vn-field--error={errors.mask}>
      <label for="bulk-mask">{t('Subnet mask')}</label>
      <input id="bulk-mask" class="vn-input vn-input--mono" inputmode="decimal" bind:value={mask} disabled={running} />
      <span class="vn-field__help">{errors.mask ?? ''}</span>
    </div>
    <div class="vn-field" class:vn-field--error={errors.gateway}>
      <label for="bulk-gw">{t('Gateway')}</label>
      <input id="bulk-gw" class="vn-input vn-input--mono" inputmode="decimal" bind:value={gateway} disabled={running} />
      <span class="vn-field__help">{errors.gateway ?? ''}</span>
    </div>
    <div class="vn-field" class:vn-field--error={errors.dns1}>
      <label for="bulk-dns1">{t('Primary DNS')}</label>
      <input id="bulk-dns1" class="vn-input vn-input--mono" inputmode="decimal" bind:value={dns1} disabled={running} />
      <span class="vn-field__help">{errors.dns1 ?? ''}</span>
    </div>
    <div class="vn-field">
      <label for="bulk-user">{t('User name')}</label>
      <input id="bulk-user" class="vn-input" bind:value={username} autocomplete="off" spellcheck="false" disabled={running} />
    </div>
    <div class="vn-field" class:vn-field--error={errors.password && ran}>
      <label for="bulk-pw">{t('Password')}</label>
      <input id="bulk-pw" class="vn-input" type="password" bind:value={password} autocomplete="off" disabled={running} />
      <span class="vn-field__help">{t('The same login on every selected device.')}</span>
    </div>
  </div>

  <div class="app-found">
    {#each usable as f (keyOf(f))}
      {@const r = rows[keyOf(f)]}
      {@const to = plan[chosen.indexOf(f)]}
      <label class="vn-row app-bulk__row">
        <input type="checkbox" checked={!off[keyOf(f)]} onchange={(e) => (off[keyOf(f)] = !e.currentTarget.checked)} disabled={running} aria-label={f.host} />
        <div class="vn-row__main">
          <b>{f.model ?? t('Unknown model')} · {VENDOR_LABELS[f.vendor!]}</b>
          <span class="vn-mono">{f.host}{!off[keyOf(f)] && to ? ` → ${to}` : ''}{f.mac ? ` · ${f.mac}` : ''}</span>
        </div>
        {#if r?.state === 'busy'}<LoaderCircle class="app-spin" />
        {:else if r?.state === 'ok'}<span class="vn-badge vn-badge--ok"><CircleCheck size={14} />{t('Done')}</span>
        {:else if r?.state === 'skip'}<span class="vn-badge">{r.text}</span>
        {:else if r?.state === 'fail'}<span class="vn-badge vn-badge--warn" title={r.text}><TriangleAlert size={14} />{t('Failed')}</span>
        {:else if r?.state === 'wait'}<span class="vn-badge">{t('Waiting')}</span>{/if}
      </label>
      {#if r?.state === 'fail' && r.text}<p class="app-bulk__err">{r.text}</p>{/if}
    {/each}
  </div>

  <div class="app-actions">
    <button class="vn-btn vn-btn--ghost" onclick={onclose} disabled={running}>{t('Back to the list')}</button>
    <span class="app-spacer"></span>
    {#if ran && !running}
      <button class="vn-btn" onclick={() => { onclose(); ondone(); }}>{t('Scan again')}</button>
    {/if}
    {#if !asking}
      <button class="vn-btn vn-btn--primary" disabled={!ok || running} onclick={() => { asking = true; ack = false; }}>
        {#if running}<LoaderCircle class="app-spin" />{/if}
        {t('{count, plural, one {Set # address} other {Set # addresses}}', { count: chosen.length })}
      </button>
    {/if}
  </div>

  {#if asking}
    <div class="vn-banner vn-banner--danger" role="alert">
      <TriangleAlert />
      <div class="vn-col app-cfg__risk">
        <b>{t('{count, plural, one {# device gets a new address} other {# devices get new addresses}}', { count: chosen.length })}</b>
        <span>{t('Each device restarts its network and answers only at its new address. If the mask or gateway is wrong, it can become unreachable and must be fixed on site.')}</span>
        <span>{t('VNVR checks each MAC before writing, so a device that has moved is skipped.')}</span>
      </div>
    </div>
    <label class="app-cfg__ack"><input type="checkbox" bind:checked={ack} />{t('I have checked the addresses, mask and gateway.')}</label>
    <div class="app-actions">
      <span class="app-spacer"></span>
      <button class="vn-btn vn-btn--ghost" onclick={() => (asking = false)}>{t('Back')}</button>
      <button class="vn-btn vn-btn--danger" disabled={!ack || !ok} onclick={() => { asking = false; void run(); }}>
        {t('{count, plural, one {Set # address} other {Set # addresses}}', { count: chosen.length })}
      </button>
    </div>
  {/if}
</div>
