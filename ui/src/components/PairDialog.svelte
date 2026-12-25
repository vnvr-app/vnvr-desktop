<script lang="ts">
  // Pair a device with this Hub: choose what it may do, show the link and QR,
  // then compare the 6-digit code with the device and accept it.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { HUB_ROLES, hubErrorText, mmss, roleHelp, roleLabel, secondsLeft } from '../lib/hub.ts';
  import Dialog from './Dialog.svelte';
  import ChannelPicker from './ChannelPicker.svelte';
  import type { HubChan, HubRole } from '../core/index.ts';
  import Copy from '@lucide/svelte/icons/copy';
  import Check from '@lucide/svelte/icons/check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  interface Props {
    open: boolean;
    onclose: () => void;
  }
  let { open, onclose }: Props = $props();

  let role = $state<HubRole>('viewer');
  let channels = $state<HubChan[]>([]);
  let some = $state(false);
  let started = $state(false);
  let busy = $state(false);
  let error = $state('');
  let copied = $state(false);
  let now = $state(Date.now());

  const pairing = $derived(started ? app.hub?.pairing : undefined);
  const left = $derived(pairing ? secondsLeft(pairing.expiresAt, now) : 0);
  // A pairing that ended on the Hub (expired, cancelled, rejected) shows as expired.
  const ended = $derived(started && !pairing && !busy);

  $effect(() => {
    if (!open) return;
    role = 'viewer';
    channels = [];
    some = false;
    started = false;
    error = '';
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });

  async function start() {
    busy = true;
    error = '';
    try {
      const p = await app.core!.pairStart(role, some ? channels : []);
      if (app.hub) app.hub = { ...app.hub, pairing: p };
      started = true;
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function confirm(accept: boolean) {
    busy = true;
    error = '';
    try {
      await app.core!.pairConfirm(accept);
      if (!accept) started = false;
    } catch (e) {
      error = hubErrorText(e);
    } finally {
      busy = false;
    }
  }

  async function close() {
    if (pairing && !pairing.done) await app.core!.pairCancel().catch(() => undefined);
    onclose();
  }

  async function copy() {
    if (!pairing) return;
    try {
      await navigator.clipboard.writeText(pairing.link);
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch {
      // The link stays selectable.
    }
  }
</script>

<Dialog {open} title={t('Pair a device')} onclose={close}>
  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}

  {#if !started}
    <div class="vn-col" style:gap="var(--space-2)">
      <b>{t('What it may do')}</b>
      <div class="vn-seg" role="group" aria-label={t('What it may do')}>
        {#each HUB_ROLES as r (r)}
          <button aria-pressed={role === r} onclick={() => (role = r)}>{roleLabel(r)}</button>
        {/each}
      </div>
      <p>{roleHelp(role)}</p>
    </div>
    <div class="vn-col" style:gap="var(--space-2)">
      <b>{t('Cameras it may see')}</b>
      <ChannelPicker value={channels} onchange={(v) => (channels = v)} bind:some />
    </div>
    <p>{t('Pairing needs both computers on this network once. After that, the device can watch from anywhere.')}</p>
  {:else if pairing?.done}
    <div class="app-pair__done">
      <Check />
      <b>{t('{name} is paired.', { name: pairing.done.name })}</b>
      <p>{t('It can now watch through this Hub. You can change or revoke its access in the list.')}</p>
    </div>
  {:else if pairing?.request}
    <div class="app-pair__sas">
      <p>{t('{name} wants to pair. Check that it shows the same code:', { name: pairing.request.name })}</p>
      <div class="app-pair__code vn-mono" aria-label={t('Code')}>{pairing.request.sas}</div>
      <p>{t('Accept only if the codes match. If they differ, someone else has the link.')}</p>
    </div>
  {:else if pairing}
    <div class="app-pair">
      <svg class="app-pair__qr" viewBox="-2 -2 {pairing.qrSize + 4} {pairing.qrSize + 4}" role="img" aria-label={t('QR code of the pairing link')}>
        <rect x="-2" y="-2" width={pairing.qrSize + 4} height={pairing.qrSize + 4} fill="#fff" />
        <path d={pairing.qr} fill="#000" fill-rule="evenodd" shape-rendering="crispEdges" />
      </svg>
      <div class="vn-col" style:gap="var(--space-3)" style:flex="1" style:min-width="0">
        <p>{t('On the other computer, open VNVR › Hub › Connect to another Hub and paste this link.')}</p>
        <div class="app-pair__link">
          <input class="vn-input vn-input--mono" readonly value={pairing.link} aria-label={t('Pairing link')} onfocus={(e) => e.currentTarget.select()} />
          <button class="vn-btn" onclick={copy}>{#if copied}<Check />{t('Copied')}{:else}<Copy />{t('Copy')}{/if}</button>
        </div>
        <p class="app-pair__wait"><LoaderCircle class="app-spin" />{t('Waiting for the device… The link works once and expires in {time}.', { time: mmss(left) })}</p>
        <p>{t('{role} · {cameras}', { role: roleLabel(pairing.role), cameras: pairing.channels?.length ? t('{count, plural, one {# camera} other {# cameras}}', { count: pairing.channels.length }) : t('All cameras') })}</p>
      </div>
    </div>
  {:else if ended}
    <p>{t('The link expired or was cancelled. Create a new one.')}</p>
  {/if}

  {#snippet footer()}
    {#if !started}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{t('Cancel')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy || (some && !channels.length)} onclick={start}>{t('Create link')}</button>
    {:else if pairing?.done}
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={onclose}>{t('Done')}</button>
    {:else if pairing?.request}
      <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={() => confirm(false)}>{t('Reject')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy} onclick={() => confirm(true)}>{t('Codes match, accept')}</button>
    {:else if ended}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{t('Close')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={() => (started = false)}>{t('New link')}</button>
    {:else}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{t('Cancel')}</button>
    {/if}
  {/snippet}
</Dialog>
