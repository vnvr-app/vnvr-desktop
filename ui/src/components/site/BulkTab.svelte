<script lang="ts">
  // Change the password or the addresses of several of a project's devices,
  // one at a time, with what happened to each. The queue is the phone's
  // (installer-shared/bulk); the core signs in with the saved passwords.
  import PasswordInput from '../PasswordInput.svelte';
  import RiskDialog, { type Risk } from './field/RiskDialog.svelte';
  import { RpcError } from '../../core/client.ts';
  import { ErrorCode } from '../../core/types.ts';
  import { app } from '../../lib/app.svelte.ts';
  import { t } from '../../lib/i18n.svelte.ts';
  import { passwordProblem } from '../../lib/device-config.ts';
  import { addressRange, runBulk, type BulkItem, type BulkNote, type BulkResult, type RunTool } from '../../lib/installer-shared/bulk/bulk.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { addressOf, failText } from './field/text.ts';

  let chosenProject = $state('');
  const projectId = $derived(chosenProject || (site.data.activeProjectId ?? ''));
  let kind = $state<'password' | 'ip'>('password');
  let picked = $state<string[]>([]);
  let pw = $state('');
  let first = $state('');
  let ask = $state<Risk | null>(null);
  let results = $state<BulkResult[]>([]);
  let busy = $state(false);

  const list = $derived(site.data.devices.filter((d) => d.projectId === projectId && !d.removedAt && d.link !== 'p2p' && !!d.host));
  const chosen = $derived(list.filter((d) => picked.includes(d.id) && d.hasPassword));
  const addresses = $derived(addressRange(first, chosen.length));
  const problem = $derived(pw ? (chosen.map((d) => passwordProblem(pw, d.user)).find(Boolean) ?? '') : '');
  const ready = $derived(chosen.length > 0 && !busy && (kind === 'password' ? !!pw && !problem : addresses.length > 0));

  const noteText = (n: BulkNote, e?: unknown) =>
    ({
      mac: () => t('Another device answers at this address (its MAC differs). Left unchanged.'),
      login: () => t('Sign-in refused. The other devices were not tried.'),
      stopped: () => t('Not tried: an earlier sign-in was refused.'),
      unverified: () => t('The device took the new password but does not sign in with it yet. The old one is still saved here.'),
      unchanged: () => t('The device kept its old address.'),
      lost: () => t('No answer at the new address yet. The old address is still saved here.'),
      unsupported: () => t('This device does not offer this setting.'),
      refused: () => failText(e),
    })[n]();

  async function start() {
    const items: BulkItem[] = chosen.map((d) => ({ id: d.id, name: d.name, host: d.host!, port: d.port, vendor: d.vendor ?? '', user: d.user, password: '', mac: d.mac }));
    const job = kind === 'password' ? { kind, password: pw } : { kind, addresses: [...addresses] };
    // The queue names no device in its calls, but says which one it is on.
    let current = '';
    const run: RunTool = async (method, _login, extra) => {
      try {
        if (method === 'device.connect') return await app.core!.site('field.connect', { deviceId: current });
        if (method === 'password.change') return await app.core!.site('field.password', { deviceId: current, newPassword: extra.newPassword });
        return await app.core!.site('field.network', { deviceId: current, network: extra.network });
      } catch (e) {
        const r = RpcError.from(e);
        // A refused login stops the queue.
        if (r.code === ErrorCode.DeviceAuth) throw { code: 'AUTH' };
        if (r.code === ErrorCode.DeviceLocked) throw { code: 'LOCKED' };
        throw r;
      }
    };
    busy = true;
    results = [];
    try {
      await runBulk(
        items,
        job,
        run,
        (all) => {
          results = all;
          current = all.find((r) => r.state === 'running')?.id ?? current;
        },
        // The core has already saved the new password or address.
        () => site.load(),
      );
      pw = '';
    } finally {
      busy = false;
      await site.load();
    }
  }

  function confirm() {
    ask = {
      title: kind === 'password' ? t('Change these passwords?') : t('Change these addresses?'),
      lines: chosen.map((d, i) => (kind === 'password' ? `${d.name} (${addressOf(d)})` : `${d.name}: ${d.host} → ${addresses[i]}`)),
      risk:
        kind === 'password'
          ? t('Every device gets the same new password. Apps and recorders that use the old ones stop connecting until you give them the new one.')
          : t('A wrong address can cut a device off until it is reset. Video stops while each network restarts.'),
      ok: t('Start'),
      run: () => void start(),
    };
  }

  function toggle(id: string, on: boolean) {
    results = [];
    picked = on ? [...picked, id] : picked.filter((x) => x !== id);
  }
  const STATE = {
    done: ['vn-badge--ok', () => t('Changed')],
    failed: ['vn-badge--danger', () => t('Failed')],
    running: ['vn-badge--brand', () => t('Changing…')],
    skipped: ['', () => t('Skipped')],
    waiting: ['', () => t('Waiting')],
  } as const;
</script>

<section class="vn-section">
  <div class="vn-section__head"><h2>{t('Change several devices')}</h2></div>
  <div class="vn-card">
    <div class="vn-field">
      <label for="bulk-project">{t('Project')}</label>
      <select id="bulk-project" class="vn-input" value={projectId} disabled={busy} onchange={(e) => ((chosenProject = e.currentTarget.value), (picked = []), (results = []))}>
        <option value="">{t('Choose a project')}</option>
        {#each site.data.projects as p (p.id)}
          <option value={p.id}>{[site.data.customers.find((c) => c.id === p.customerId)?.name, p.name].filter(Boolean).join(' · ')}</option>
        {/each}
      </select>
    </div>
    <div class="vn-seg" role="group" aria-label={t('What to change')}>
      <button aria-pressed={kind === 'password'} disabled={busy} onclick={() => ((kind = 'password'), (results = []))}>{t('Password')}</button>
      <button aria-pressed={kind === 'ip'} disabled={busy} onclick={() => ((kind = 'ip'), (results = []))}>{t('IP address')}</button>
    </div>
    {#if projectId && !list.length}
      <p class="app-inspector__note">{t('Only devices added by address can be changed here, and this project has none.')}</p>
    {/if}
    <div>
      {#each list as d (d.id)}
        {@const r = results.find((x) => x.id === d.id)}
        <div class="vn-row">
          <label class="app-cfg__ack">
            <input type="checkbox" disabled={busy || !d.hasPassword} checked={picked.includes(d.id)} onchange={(e) => toggle(d.id, e.currentTarget.checked)} />
          </label>
          <div class="vn-row__main">
            <b>{d.name}</b>
            <span class="vn-mono">{addressOf(d)}</span>
            {#if !d.hasPassword}<span>{t('No password is saved for this device')}</span>{/if}
            {#if r?.note}<span>{noteText(r.note, r.error)}</span>{/if}
          </div>
          {#if r}<span class="vn-badge {STATE[r.state][0]}">{STATE[r.state][1]()}</span>{/if}
        </div>
      {/each}
    </div>
    {#if list.length}
      {#if kind === 'password'}
        <div class="vn-field" class:vn-field--error={!!problem}>
          <label for="bulk-password">{t('New password')}</label>
          <PasswordInput id="bulk-password" bind:value={pw} autocomplete="new-password" />
          {#if problem}<span class="vn-field__help">{t(problem)}</span>{/if}
        </div>
      {:else}
        <div class="vn-field">
          <label for="bulk-first">{t('First address')}</label>
          <input id="bulk-first" class="vn-input vn-input--mono" placeholder="192.168.1.101" bind:value={first} autocomplete="off" spellcheck="false" />
          <span class="vn-field__help">{addresses.length ? `${addresses[0]} – ${addresses[addresses.length - 1]}` : t('Devices get this address and the ones after it, in the order above.')}</span>
        </div>
      {/if}
      <div class="app-actions">
        <button class="vn-btn vn-btn--primary" disabled={!ready} onclick={confirm}>{busy ? t('Working… keep this window open') : t('Change {count, plural, one {# device} other {# devices}}', { count: chosen.length })}</button>
      </div>
    {/if}
  </div>
</section>
<RiskDialog bind:ask />
