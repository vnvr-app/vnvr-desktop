<script lang="ts">
  // Add an account that may only view, for the customer. Only where the
  // device's ONVIF service offers it.
  import PasswordInput from '../../PasswordInput.svelte';
  import RiskDialog, { type Risk } from './RiskDialog.svelte';
  import { app } from '../../../lib/app.svelte.ts';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { passwordProblem } from '../../../lib/device-config.ts';
  import type { SiteDevice } from '../../../lib/site/store.svelte.ts';
  import { addressOf, failText } from './text.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let { device }: { device: SiteDevice } = $props();

  let offered = $state<boolean | null>(null);
  let user = $state('');
  let password = $state('');
  let busy = $state(false);
  let error = $state('');
  let ask = $state<Risk | null>(null);

  const id = $derived(device.id);
  $effect(() => {
    void id;
    offered = null;
    error = '';
    user = '';
    password = '';
  });

  const problem = $derived(password ? passwordProblem(password, user.trim()) : '');
  const ready = $derived(!busy && /^[A-Za-z0-9._-]{1,32}$/.test(user.trim()) && !!password && !problem);

  async function connect() {
    busy = true;
    error = '';
    try {
      offered = (await app.core!.site<{ caps: { viewer: boolean } }>('field.connect', { deviceId: device.id })).caps.viewer;
    } catch (e) {
      error = failText(e);
    } finally {
      busy = false;
    }
  }

  async function create() {
    busy = true;
    error = '';
    try {
      await app.core!.site('field.viewer', { deviceId: device.id, newUser: user.trim(), newPassword: password });
      toast(t('View-only account created.'));
      user = '';
      password = '';
    } catch (e) {
      error = failText(e);
    } finally {
      busy = false;
    }
  }

  const confirm = () =>
    (ask = {
      title: t('Add a view-only account?'),
      lines: [`${device.name} (${addressOf(device)})`, t('New user: {name}', { name: user.trim() })],
      risk: t('The account is written to the device and stays there until you remove it in the device’s own settings.'),
      ok: t('Add account'),
      run: () => void create(),
    });
</script>

<div class="vn-col">
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {#if offered === null}
    <p class="app-inspector__note">{t('Sign in to see whether this device can have a view-only account.')}</p>
    <div class="app-actions">
      <button class="vn-btn" disabled={busy || device.link === 'p2p'} onclick={connect}>
        {#if busy}<LoaderCircle class="app-spin" />{/if}{t('Sign in')}
      </button>
    </div>
  {:else if !offered}
    <p>{t('This device does not offer a view-only account here. Add it in the device’s own settings.')}</p>
  {:else}
    <div class="vn-field">
      <label for="viewer-user">{t('User name')}</label>
      <input id="viewer-user" class="vn-input" bind:value={user} autocomplete="off" spellcheck="false" />
    </div>
    <div class="vn-field" class:vn-field--error={!!problem}>
      <label for="viewer-password">{t('Password')}</label>
      <PasswordInput id="viewer-password" bind:value={password} autocomplete="new-password" />
      {#if problem}<span class="vn-field__help">{t(problem)}</span>{/if}
    </div>
    <div class="app-actions"><button class="vn-btn vn-btn--primary" disabled={!ready} onclick={confirm}>{t('Add account')}</button></div>
  {/if}
</div>
<RiskDialog bind:ask />
