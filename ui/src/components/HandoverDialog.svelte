<script lang="ts">
  // Installer handover: the customer's VNVR scans this link and becomes the
  // owner of this Hub. The installer's own access ends, or becomes maintenance
  // access for 7, 30 or 90 days if the customer agrees on their screen.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { hubErrorText, mmss, secondsLeft } from '../lib/hub.ts';
  import { MAINTENANCE_CHOICES, maintenanceLabel } from '../lib/installer.ts';
  import Dialog from './Dialog.svelte';
  import Copy from '@lucide/svelte/icons/copy';
  import Check from '@lucide/svelte/icons/check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  interface Props {
    open: boolean;
    installer: string;
    onclose: () => void;
  }
  let { open, installer, onclose }: Props = $props();

  let days = $state(30);
  let started = $state(false);
  let busy = $state(false);
  let error = $state('');
  let copied = $state(false);
  let now = $state(Date.now());

  const pairing = $derived(started ? app.hub?.pairing : undefined);
  const ho = $derived(pairing?.handover);
  const left = $derived(pairing ? secondsLeft(pairing.expiresAt, now) : 0);
  const ended = $derived(started && !pairing && !busy);
  const dateFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { dateStyle: 'medium' }));

  $effect(() => {
    if (!open) return;
    days = 30;
    started = false;
    error = '';
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });

  async function start() {
    busy = true;
    error = '';
    try {
      const p = await app.core!.handoverStart(days, installer.trim() || undefined);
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

<Dialog {open} title={t('Hand over to the owner')} onclose={close}>
  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {/if}

  {#if !started}
    <p>{t('The owner pairs their computer with this Hub using a code. Their computer becomes the owner: it can see every camera and remove any paired device, including yours.')}</p>
    <div class="vn-col" style:gap="var(--space-2)">
      <b id="ho-days">{t('Your access after handover')}</b>
      <div class="vn-seg" role="group" aria-labelledby="ho-days">
        {#each MAINTENANCE_CHOICES as d (d)}
          <button aria-pressed={days === d} onclick={() => (days = d)}>{maintenanceLabel(d)}</button>
        {/each}
      </div>
      <p>
        {days
          ? t('You ask to keep operator access for maintenance for {count, plural, one {# day} other {# days}}. The owner decides on their screen and can remove it at any time.', { count: days })
          : t('Every device paired during customer setup loses access when the owner takes over.')}
      </p>
    </div>
  {:else if pairing?.done}
    <div class="app-pair__done">
      <Check />
      <b>{t('{name} is now the owner.', { name: pairing.done.name })}</b>
      <p>
        {ho?.maintenanceUntil
          ? t('Your devices keep maintenance access until {date}.', { date: dateFmt.format(new Date(ho.maintenanceUntil)) })
          : t('Installer access was removed from {count, plural, one {# device} other {# devices}}.', { count: ho?.removed ?? 0 })}
      </p>
      <p>{t('You can turn off customer setup now.')}</p>
    </div>
  {:else if pairing?.request}
    <div class="app-pair__sas">
      <p>{t('{name} wants to become the owner. Check that it shows the same code:', { name: pairing.request.name })}</p>
      <div class="app-pair__code vn-mono" aria-label={t('Code')}>{pairing.request.sas}</div>
      {#if ho?.maintenanceDays}
        <p>
          {ho.maintenanceAllowed
            ? t('The owner allowed maintenance access for {count, plural, one {# day} other {# days}}.', { count: ho.maintenanceDays })
            : t('The owner did not allow maintenance access. Your access ends at handover.')}
        </p>
      {/if}
      <p>{t('Accept only if the codes match. If they differ, someone else has the link.')}</p>
    </div>
  {:else if pairing}
    <div class="app-pair">
      <svg class="app-pair__qr" viewBox="-2 -2 {pairing.qrSize + 4} {pairing.qrSize + 4}" role="img" aria-label={t('QR code of the handover link')}>
        <rect x="-2" y="-2" width={pairing.qrSize + 4} height={pairing.qrSize + 4} fill="#fff" />
        <path d={pairing.qr} fill="#000" fill-rule="evenodd" shape-rendering="crispEdges" />
      </svg>
      <div class="vn-col" style:gap="var(--space-3)" style:flex="1" style:min-width="0">
        <p>{t("On the owner's computer, open VNVR › Hub › Connect to another Hub and paste this link.")}</p>
        <div class="app-pair__link">
          <input class="vn-input vn-input--mono" readonly value={pairing.link} aria-label={t('Handover link')} onfocus={(e) => e.currentTarget.select()} />
          <button class="vn-btn" onclick={copy}>{#if copied}<Check />{t('Copied')}{:else}<Copy />{t('Copy')}{/if}</button>
        </div>
        <p class="app-pair__wait"><LoaderCircle class="app-spin" />{t('Waiting for the owner… The link works once and expires in {time}.', { time: mmss(left) })}</p>
      </div>
    </div>
  {:else if ended}
    <p>{t('The link expired or was cancelled. Create a new one.')}</p>
  {/if}

  {#snippet footer()}
    {#if !started}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{t('Cancel')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy} onclick={start}>{t('Create handover code')}</button>
    {:else if pairing?.done}
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={onclose}>{t('Done')}</button>
    {:else if pairing?.request}
      <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={() => confirm(false)}>{t('Reject')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy} onclick={() => confirm(true)}>{t('Codes match, hand over')}</button>
    {:else if ended}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{t('Close')}</button>
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={() => (started = false)}>{t('New link')}</button>
    {:else}
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{t('Cancel')}</button>
    {/if}
  {/snippet}
</Dialog>
