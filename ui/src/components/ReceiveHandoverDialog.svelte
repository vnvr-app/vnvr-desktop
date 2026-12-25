<script lang="ts">
  // Receive the cameras an installer set up (docs/reference/handover.md):
  // show this computer's receive code, take the package over the network, from
  // a pasted link or a .vnvrh file, show what it would change, and apply it
  // only when accepted.
  import { onMount } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { needsAcknowledge, pickable, stateLabel, noteLabel, changeText, summary, MAX_PACKAGE_BYTES } from '../lib/handover.ts';
  import type { HandoverCode, HandoverItem, HandoverPreview, HandoverResult } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Info from '@lucide/svelte/icons/info';
  import Copy from '@lucide/svelte/icons/copy';
  import FileUp from '@lucide/svelte/icons/file-up';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let code = $state.raw<HandoverCode | null>(null);
  let preview = $state.raw<HandoverPreview | null>(null);
  let result = $state.raw<HandoverResult | null>(null);
  let pasted = $state('');
  let include = $state<string[]>([]);
  let acknowledged = $state(false);
  let replacing = $state<'short' | 'long' | null>(null);
  let busy = $state(false);
  let error = $state('');
  let fileInput = $state<HTMLInputElement>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let closed = false;

  const fail = (e: unknown) => (error = errorText(e));

  function show(p: HandoverPreview | null) {
    if (p && p.plan !== preview?.plan) {
      include = [];
      acknowledged = false;
    }
    preview = p;
  }

  async function start(params: { long?: boolean; fresh?: boolean } = {}) {
    error = '';
    replacing = null;
    try {
      code = await app.core!.receiveStart(params);
      // The dialog may have closed while the port was being opened.
      if (closed) return void app.core!.receiveStop();
      clearTimeout(timer);
      // A new code takes the place of one that ran out.
      timer = setTimeout(() => void start(), Math.max(code.exp * 1000 - Date.now(), 0) + 1500);
      if (code.pending) show(await app.core!.receivePreview());
    } catch (e) {
      fail(e);
    }
  }

  onMount(() => {
    const off = app.core!.onReceiveChanged(async () => {
      if (result) return;
      try {
        const p = await app.core!.receivePreview();
        if (p) show(p);
        else if (!preview) await start();
      } catch (e) {
        fail(e);
      }
    });
    void start();
    return () => {
      closed = true;
      off();
      clearTimeout(timer);
      // The port is open only while this screen is.
      void app.core!.receiveStop().catch(() => undefined);
    };
  });

  const close = () => (app.receiveOpen = false);

  async function copy() {
    if (!code) return;
    try {
      await navigator.clipboard.writeText(code.link);
      toast(t('Copied'));
    } catch {
      error = t('Could not copy. Select the link and copy it.');
    }
  }

  async function openData(data: string) {
    if (!data.trim()) return;
    busy = true;
    error = '';
    try {
      show(await app.core!.receiveOpen(data.trim()));
      pasted = '';
    } catch (e) {
      fail(e);
    } finally {
      busy = false;
    }
  }

  async function onFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // the same file can be chosen again
    if (!file) return;
    if (file.size > MAX_PACKAGE_BYTES) {
      error = t('The handover package is damaged or not a handover package');
      return;
    }
    await openData(await file.text());
  }

  async function discard() {
    error = '';
    try {
      await app.core!.receiveDiscard();
      preview = null;
      await start();
    } catch (e) {
      fail(e);
    }
  }

  async function accept() {
    if (!preview) return;
    busy = true;
    error = '';
    try {
      result = await app.core!.receiveApply(preview.importId, preview.plan, include);
      clearTimeout(timer);
      await app.reloadDevices();
    } catch (e) {
      fail(e);
      // Something changed here meanwhile: show the list as it is now.
      show(await app.core!.receivePreview().catch(() => preview));
    } finally {
      busy = false;
    }
  }

  const until = $derived(
    code ? new Intl.DateTimeFormat(currentLanguage(), code.long ? { dateStyle: 'medium', timeStyle: 'short' } : { timeStyle: 'short' }).format(code.exp * 1000) : '',
  );
  const counts = $derived(preview ? summary(preview, include) : null);
  const mustAcknowledge = $derived(preview ? needsAcknowledge(preview) : false);
  const nothing = $derived(preview ? preview.projects.every((p) => p.state === 'old') : false);

  function toggle(item: HandoverItem, on: boolean) {
    include = on ? [...include, item.key] : include.filter((k) => k !== item.key);
  }

  const actionLabel = (a: HandoverItem['action']): string =>
    ({
      add: t('Add'),
      change: t('Change'),
      remove: t('Remove'),
      same: t('No change'),
      duplicate: t('Already here'),
      readd: t('You removed it'),
      unsupported: t('Cannot add'),
    })[a];
</script>

<Dialog open title={t('Receive handover')} onclose={close}>
  {#if result}
    <div class="rh">
      <p><b>{t('Done.')}</b> {t('Added: {added}. Changed: {changed}. Removed: {removed}.', { added: result.added, changed: result.changed, removed: result.removed })}</p>
      {#if result.needPassword.length}
        <div class="vn-banner vn-banner--warn" role="alert">
          <TriangleAlert />
          <div>
            <b>{t('Enter the password of these cameras')}</b>
            <p>{t('Open each one in Settings, Devices, and choose Edit device. VNVR does not connect to them until then.')}</p>
            <ul class="app-confirm-list">{#each result.needPassword as name, i (i)}<li>{name}</li>{/each}</ul>
          </div>
        </div>
      {/if}
    </div>
  {:else if preview}
    <div class="rh">
      <p><b>{preview.installer.name}</b>{#if preview.installer.phone}{' · '}{preview.installer.phone}{/if}</p>
      <dl class="rh-codes">
        <div><dt>{t("Installer's code")}</dt><dd>{preview.fingerprint}</dd></div>
        <div><dt>{t("This computer's code")}</dt><dd>{preview.receiverFingerprint}</dd></div>
      </dl>
      {#if preview.keyChanged}
        <div class="vn-banner vn-banner--danger" role="alert">
          <TriangleAlert />
          <div>{t("This installer's code is not the one used before. Call them and compare it before accepting.")}</div>
        </div>
      {:else if !preview.known}
        <div class="vn-banner vn-banner--warn" role="note">
          <Info />
          <div>{t("First package from this installer. If they are not with you, call them and compare the installer's code.")}</div>
        </div>
      {/if}
      {#if preview.installer.keepsPassword}
        <p class="rh-muted">{t('The installer says they keep the camera passwords. Change them if you do not want that.')}</p>
      {/if}

      {#each preview.projects as project (project.id)}
        <section class="rh-project">
          <h3>{project.name} <span class="rh-badge">{stateLabel(project.state)}</span></h3>
          {#if project.address}<p class="rh-muted">{project.address}</p>{/if}
          {#if project.state === 'old'}
            <p class="rh-muted">{t('This version or a newer one was already received. Nothing changes.')}</p>
          {:else if project.state === 'other_installer'}
            <p class="rh-muted">{t('Another installer sent this site before. These cameras are added separately; the earlier ones stay.')}</p>
          {/if}
          <ul class="rh-items">
            {#each project.items as item (item.key)}
              <li class="rh-item" class:rh-item--remove={item.action === 'remove'}>
                <div class="rh-item__head">
                  <span class="rh-badge">{actionLabel(item.action)}</span>
                  <b>{item.name}</b>
                </div>
                {#if item.address}<div class="rh-mono">{item.address}{#if item.user}{' · '}{item.user}{/if}</div>{/if}
                {#if item.channels && item.channels > 1}<div class="rh-muted">{t('{count, plural, one {# camera} other {# cameras}}', { count: item.channels })}</div>{/if}
                {#each item.changes ?? [] as change, i (i)}<div>{changeText(change)}</div>{/each}
                {#if item.existing}<div class="rh-muted">{t('Already on this computer as {name}.', { name: item.existing })}</div>{/if}
                {#each item.notes ?? [] as note (note)}<div class="rh-muted">{noteLabel(note)}</div>{/each}
                {#if pickable(item)}
                  <label class="vn-check">
                    <input type="checkbox" checked={include.includes(item.key)} onchange={(e) => toggle(item, e.currentTarget.checked)} />
                    {item.action === 'readd' ? t('Add it again') : t('Add it anyway')}
                  </label>
                {/if}
              </li>
            {/each}
          </ul>
        </section>
      {/each}

      {#if mustAcknowledge}
        <label class="vn-check rh-ack">
          <input type="checkbox" bind:checked={acknowledged} />
          {t('I have checked the changes and removals. A wrong address or password can cut off access to a camera.')}
        </label>
      {/if}
    </div>
  {:else if code}
    <div class="rh rh--code">
      <p>{t('Ask the installer to scan this code, or send them the link.')}</p>
      <svg class="rh-qr" viewBox="-4 -4 {code.qrSize + 8} {code.qrSize + 8}" role="img" aria-label={t('QR code of the receive code')}>
        <rect x="-4" y="-4" width={code.qrSize + 8} height={code.qrSize + 8} fill="#fff" />
        <path d={code.qr} fill="#000" fill-rule="evenodd" shape-rendering="crispEdges" />
      </svg>
      <dl class="rh-codes">
        <div><dt>{t("This computer's code")}</dt><dd>{code.fingerprint}</dd></div>
        <div><dt>{t('Valid until')}</dt><dd>{until}</dd></div>
      </dl>
      <div class="rh-link">
        <input class="vn-input vn-input--mono" readonly value={code.link} aria-label={t('Receive link')} onfocus={(e) => e.currentTarget.select()} />
        <button class="vn-btn" onclick={copy}><Copy />{t('Copy link')}</button>
      </div>
      {#if replacing}
        <div class="vn-banner vn-banner--warn" role="alert">
          <TriangleAlert />
          <div>
            <b>{t('Make a new code?')}</b>
            <p>{t('The current code stops working. A package already made for it can no longer be opened.')}</p>
            <div class="app-actions">
              <button class="vn-btn" onclick={() => (replacing = null)}>{t('Keep the current code')}</button>
              <button class="vn-btn vn-btn--primary" onclick={() => start({ fresh: true, long: replacing === 'long' })}>{t('Make a new code')}</button>
            </div>
          </div>
        </div>
      {:else if code.long}
        <button class="vn-btn vn-btn--ghost" onclick={() => (replacing = 'short')}>{t('Installer is here: use a 10 minute code')}</button>
      {:else}
        <button class="vn-btn vn-btn--ghost" onclick={() => (replacing = 'long')}>{t('Installer is far away: use a 24 hour code')}</button>
      {/if}
      <p class="rh-muted" role="status">
        {#if code.listening}
          <LoaderCircle class="app-spin" />{t('Waiting for the package on this network. Keep this window open.')}
        {:else}
          <Info />{t('This computer cannot receive over the network now. Use a link or a file from the installer.')}
        {/if}
      </p>
      <div class="rh-have">
        <div class="vn-field">
          <label for="rh-paste">{t('Link from the installer')}</label>
          <input id="rh-paste" class="vn-input vn-input--mono" placeholder="vnvr://handover?d=…" bind:value={pasted} autocomplete="off" spellcheck="false" onkeydown={(e) => e.key === 'Enter' && openData(pasted)} />
        </div>
        <div class="app-actions">
          <button class="vn-btn" disabled={busy || !pasted.trim()} onclick={() => openData(pasted)}>{t('Open link')}</button>
          <button class="vn-btn" disabled={busy} onclick={() => fileInput?.click()}><FileUp />{t('Open .vnvrh file')}</button>
          <input bind:this={fileInput} type="file" accept=".vnvrh" hidden onchange={onFile} />
        </div>
      </div>
    </div>
  {:else if !error}
    <div class="rh"><LoaderCircle class="app-spin" /></div>
  {/if}
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}

  {#snippet footer()}
    {#if result}
      <button class="vn-btn vn-btn--primary" onclick={close}>{t('Done')}</button>
    {:else if preview}
      <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={discard}>{t('Do not accept')}</button>
      <button class="vn-btn vn-btn--primary" disabled={busy || nothing || (mustAcknowledge && !acknowledged)} onclick={accept}>
        {#if busy}<LoaderCircle class="app-spin" />{/if}
        {counts && counts.removed ? t('Accept and apply') : t('Accept')}
      </button>
    {:else}
      <button class="vn-btn vn-btn--ghost" onclick={close}>{t('Cancel')}</button>
    {/if}
  {/snippet}
</Dialog>

<style>
  .rh { display: flex; flex-direction: column; gap: var(--space-3); }
  .rh p, .rh h3 { margin: 0; }
  .rh--code { align-items: center; text-align: center; }
  .rh--code .vn-banner, .rh-have { text-align: left; }
  .rh-qr { width: min(100%, 240px); aspect-ratio: 1; border-radius: var(--radius-md); flex: none; }
  .rh-codes { display: flex; flex-wrap: wrap; justify-content: center; gap: var(--space-3) var(--space-6); margin: 0; }
  .rh-codes dt { font-size: 12px; color: var(--ink-muted); }
  .rh-codes dd { margin: 0; font-family: var(--font-mono); font-size: 16px; font-variant-numeric: tabular-nums; }
  .rh-link, .rh-have { align-self: stretch; }
  .rh-link { display: flex; gap: var(--space-2); }
  .rh-link input { flex: 1; min-width: 0; }
  .rh-have { display: flex; flex-direction: column; gap: var(--space-2); border-top: 1px solid var(--line-100); padding-top: var(--space-3); }
  .rh-muted { color: var(--ink-muted); }
  .rh-muted :global(svg) { width: 16px; height: 16px; margin-right: 6px; vertical-align: -3px; }
  .rh-mono { font-family: var(--font-mono); font-size: 13px; color: var(--ink-muted); overflow-wrap: anywhere; }
  .rh-project { display: flex; flex-direction: column; gap: var(--space-2); }
  .rh-project h3 { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); font-size: 15px; }
  .rh-badge { font-size: 12px; font-weight: 500; padding: 1px 8px; border: 1px solid var(--line-100); border-radius: 999px; color: var(--ink-muted); }
  .rh-items { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--space-2); }
  .rh-item { border: 1px solid var(--line-100); border-radius: var(--radius-md); padding: var(--space-3); display: grid; gap: 4px; overflow-wrap: anywhere; }
  .rh-item--remove { border-color: var(--danger); }
  .rh-item__head { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
</style>
