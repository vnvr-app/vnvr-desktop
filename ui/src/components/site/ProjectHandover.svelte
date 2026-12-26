<script lang="ts">
  // Hand a customer's cameras over (docs/reference/handover.md): choose
  // the devices, read the customer's receive code and compare its digits, then
  // send the sealed package over the network, as a file or as a QR code. One
  // customer per package: nobody else's cameras can be in it.
  import { revealLabel } from '../../lib/reveal.ts';
  import { isWeb } from '../../core/platform.ts';
  import { t, currentLanguage } from '../../lib/i18n.svelte.ts';
  import { app } from '../../lib/app.svelte.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { qrFromImage } from '../../lib/qr.ts';
  import { toast } from '../../lib/toast.svelte.ts';
  import { isTauri, revealPath } from '../../core/tauri.ts';
  import { handoverError, lanOnly, whereText, type BuiltPackage, type ReceiveCodeRead } from '../../lib/site/handover.ts';
  import Dialog from '../Dialog.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import { mine } from '../../lib/site/papers.svelte.ts';
  import Info from '@lucide/svelte/icons/info';
  import Copy from '@lucide/svelte/icons/copy';
  import ImageUp from '@lucide/svelte/icons/image-up';
  import FolderOpen from '@lucide/svelte/icons/folder-open';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let { projectId }: { projectId: string } = $props();

  let others = $state<string[]>([]); // projects added to this one
  let excluded = $state<string[]>([]);
  let withPassword = $state(true);
  let keeps = $state(true);
  let name = $state('');
  let phone = $state('');
  // The same name and phone the Documents tab puts on its papers.
  void mine.load().then(() => {
    name ||= mine.profile.name;
    phone ||= mine.profile.phone;
  });
  let step = $state<'pick' | 'code' | 'send' | 'done'>('pick');
  let typed = $state('');
  let code = $state.raw<(ReceiveCodeRead & { link: string }) | null>(null);
  let confirmed = $state(false);
  let built = $state.raw<BuiltPackage | null>(null);
  let qr = $state.raw<{ qr: string; qrSize: number } | null>(null);
  let savedPath = $state('');
  let onComputer = $state(false);
  let ask = $state<'make' | 'delivered' | null>(null);
  let sure = $state(false);
  let busy = $state(false);
  let error = $state('');
  let imageInput = $state<HTMLInputElement>();

  const project = $derived(site.data.projects.find((p) => p.id === projectId));
  const customer = $derived(site.data.customers.find((c) => c.id === project?.customerId));
  const offered = $derived(site.data.projects.filter((p) => p.customerId === project?.customerId));
  const picked = $derived(offered.filter((p) => p.id === projectId || others.includes(p.id)));
  const inPicked = $derived(site.data.devices.filter((d) => !d.mine && !d.removedAt && picked.some((p) => p.id === d.projectId)));
  const sending = $derived(inPicked.filter((d) => !excluded.includes(d.id)));
  // A project handed over before can be updated by removals alone.
  const canGo = $derived(!!name.trim() && picked.length > 0 && (sending.length > 0 || picked.some((p) => p.revision > 0)));
  const when = (ms: number) => new Intl.DateTimeFormat(currentLanguage(), { dateStyle: 'medium', timeStyle: 'short' }).format(ms);

  const toggle = (list: string[], id: string, on: boolean) => (on ? [...list.filter((x) => x !== id), id] : list.filter((x) => x !== id));

  async function run(f: () => Promise<unknown>) {
    busy = true;
    error = '';
    try {
      await f();
    } catch (e) {
      error = handoverError(e);
    } finally {
      busy = false;
    }
  }

  function next() {
    void mine.fill({ name, phone });
    error = '';
    step = 'code';
  }

  const read = (link: string) =>
    run(async () => {
      code = null;
      confirmed = false;
      const r = await site.call<ReceiveCodeRead>('handover.readCode', { receiveLink: link.trim() });
      code = { ...r, link: link.trim() };
    });

  const readImage = (picture: Blob) =>
    run(async () => {
      const text = await qrFromImage(picture).catch(() => null);
      if (!text?.startsWith('vnvr://receive?')) throw new Error('This is not a VNVR receive code');
      typed = text;
      await read(text);
    });

  function onImage(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // the same picture can be chosen again
    if (file) void readImage(file);
  }

  function onPaste(e: ClipboardEvent) {
    const picture = [...(e.clipboardData?.items ?? [])].find((i) => i.type.startsWith('image/'))?.getAsFile();
    if (!picture) return;
    e.preventDefault();
    void readImage(picture);
  }

  function open(what: 'make' | 'delivered') {
    sure = false;
    error = '';
    ask = what;
  }

  const make = () =>
    run(async () => {
      ask = null;
      const r = await site.call<BuiltPackage>('handover.build', {
        projectIds: picked.map((p) => p.id), deviceIds: sending.map((d) => d.id), receiveLink: code!.link,
        receiverFingerprint: code!.fingerprint, withPassword, keepsPassword: keeps,
        installer: { name: name.trim(), phone: phone.trim() },
      });
      built = r;
      savedPath = '';
      onComputer = false;
      step = 'send';
      // The QR code is one way of three: the others work without it.
      qr = r.qrLink ? await app.core!.site<{ qr: string; qrSize: number }>('handover.qr', { link: r.qrLink }).catch(() => null) : null;
    });

  const toComputer = () =>
    run(async () => {
      await site.call('handover.send', { receiveLink: code!.link, packet: built!.packet });
      onComputer = true;
    });

  const saveFile = () =>
    run(async () => {
      const r = await site.call<{ path: string }>('handover.saveFile', { name: customer?.name ?? '', packet: built!.packet });
      savedPath = r.path;
    });

  async function copy() {
    try {
      await navigator.clipboard.writeText(built!.qrLink!);
      toast(t('Copied'));
    } catch {
      error = t('Could not copy. Select the link and copy it.');
    }
  }

  const delivered = () =>
    run(async () => {
      ask = null;
      await site.call('handover.delivered', { projectIds: picked.map((p) => p.id), receiverName: code!.name });
      step = 'done';
    });

  function restart() {
    step = 'pick';
    built = null;
    code = null;
    typed = '';
    error = '';
  }
</script>

<section class="vn-card ho">
  {#if step === 'pick'}
    {#if project?.pending}
      <div class="vn-banner vn-banner--warn" role="note">
        <Info />
        <div>{t('A package for {name} made on {time} is not marked as delivered. To mark it, make the package again and send it.', { name: project.pending.receiverName, time: when(project.pending.at) })}</div>
      </div>
    {/if}
    {#if offered.length > 1}
      <fieldset>
        <legend>{t('Projects')}</legend>
        {#each offered as p (p.id)}
          <label class="vn-check">
            <input type="checkbox" disabled={p.id === projectId} checked={p.id === projectId || others.includes(p.id)} onchange={(e) => (others = toggle(others, p.id, e.currentTarget.checked))} />
            {p.name}
          </label>
        {/each}
      </fieldset>
    {/if}
    {#if picked.some((p) => p.hubId)}
      <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{t("A project here uses a Hub: pair the customer's phone with the Hub. No password is sent for its cameras.")}</div></div>
    {/if}
    <fieldset>
      <legend>{t('Devices')}</legend>
      {#each inPicked as d (d.id)}
        <label class="vn-check ho-device">
          <input type="checkbox" checked={!excluded.includes(d.id)} onchange={(e) => (excluded = toggle(excluded, d.id, !e.currentTarget.checked))} />
          <span>
            {d.name}
            <span class="ho-muted">{whereText(d)}{#if d.link === 'address' && lanOnly(d.host)}{' · '}{t('The customer can watch it only at home')}{/if}</span>
          </span>
        </label>
      {:else}
        <p class="ho-muted">{t('No devices yet.')}</p>
      {/each}
    </fieldset>
    <label class="vn-check"><input type="checkbox" bind:checked={withPassword} />{t('Send the passwords')}</label>
    {#if withPassword}
      <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{t('The customer receives the user names and passwords of these cameras. Do not reuse a password you use for other customers.')}</div></div>
    {:else}
      <p class="ho-muted">{t('Without them the customer types each password.')}</p>
    {/if}
    <label class="vn-check"><input type="checkbox" bind:checked={keeps} />{t('I keep a copy of the passwords')}</label>
    <p class="ho-muted">{t('The customer is told this.')}</p>
    <div class="vn-field">
      <label for="ho-name">{t('Shop name or your name')}</label>
      <input id="ho-name" class="vn-input" maxlength="100" bind:value={name} />
    </div>
    <div class="vn-field">
      <label for="ho-phone">{t('Phone')}</label>
      <input placeholder={t('Optional')} id="ho-phone" class="vn-input" type="tel" maxlength="100" bind:value={phone} />
    </div>
    <div class="app-actions"><button class="vn-btn vn-btn--primary" disabled={!canGo} onclick={next}>{t('Continue')}</button></div>
  {:else if step === 'code'}
    <p>{t("On the customer's phone or computer, open “Receive handover” and show the receive code.")}</p>
    {#if code}
      <h3>{code.name || t('Receiving device')}</h3>
      <dl class="ho-codes"><div><dt>{t("Customer's code")}</dt><dd>{code.fingerprint}</dd></div></dl>
      <p class="ho-muted">{t('Valid until {time}', { time: when(code.exp * 1000) })}</p>
      <label class="vn-check"><input type="checkbox" bind:checked={confirmed} />{t('I saw their screen myself, or they read me the same digits')}</label>
      <div class="app-actions">
        <button class="vn-btn vn-btn--ghost" onclick={restart}>{t('Back')}</button>
        <button class="vn-btn" onclick={() => ((code = null), (typed = ''))}>{t('Read another code')}</button>
        <button class="vn-btn vn-btn--primary" disabled={!confirmed || busy} onclick={() => open('make')}>{t('Make package')}</button>
      </div>
    {:else}
      <div class="vn-field">
        <label for="ho-link">{t('Link or QR picture from the customer')}</label>
        <input id="ho-link" class="vn-input vn-input--mono" placeholder="vnvr://receive?v=1&pk=…" bind:value={typed} autocomplete="off" spellcheck="false" onpaste={onPaste} onkeydown={(e) => e.key === 'Enter' && typed.trim() && read(typed)} />
      </div>
      <div class="app-actions">
        <button class="vn-btn vn-btn--ghost" onclick={restart}>{t('Back')}</button>
        <button class="vn-btn" disabled={busy} onclick={() => imageInput?.click()}><ImageUp />{t('Read a QR picture')}</button>
        <input bind:this={imageInput} type="file" accept="image/*" hidden onchange={onImage} />
        <button class="vn-btn vn-btn--primary" disabled={busy || !typed.trim()} onclick={() => read(typed)}>{t('Continue')}</button>
      </div>
    {/if}
  {:else if step === 'send' && built}
    <dl class="ho-codes"><div><dt>{t('Your code: the customer checks it before accepting')}</dt><dd>{built.fingerprint}</dd></div></dl>
    {#if code?.link.includes('lan=')}
      <div class="app-actions"><button class="vn-btn vn-btn--primary" disabled={busy} onclick={toComputer}>{#if busy}<LoaderCircle class="app-spin" />{/if}{t('Send over this network')}</button></div>
    {/if}
    {#if onComputer}
      <div class="vn-banner vn-banner--warn" role="status"><Info /><div>{t("The customer's computer has the package. Accept it there, then mark it as delivered.")}</div></div>
    {/if}
    <div class="app-actions">
      <button class="vn-btn" disabled={busy} onclick={saveFile}>{t('Save .vnvrh file')}</button>
      {#if built.qrLink}<button class="vn-btn" onclick={copy}><Copy />{t('Copy link')}</button>{/if}
    </div>
    {#if savedPath}
      <p role="status">{t('Saved: {path}', { path: savedPath })}</p>
      {#if isTauri() || isWeb}<button class="vn-btn vn-btn--ghost" onclick={() => void revealPath(savedPath).catch(() => undefined)}><FolderOpen />{revealLabel()}</button>{/if}
    {/if}
    {#if qr}
      <p>{t('Or let the customer scan this code.')}</p>
      <svg class="ho-qr" viewBox="-4 -4 {qr.qrSize + 8} {qr.qrSize + 8}" role="img" aria-label={t('QR code of the handover link')}>
        <rect x="-4" y="-4" width={qr.qrSize + 8} height={qr.qrSize + 8} fill="#fff" />
        <path d={qr.qr} fill="#000" fill-rule="evenodd" shape-rendering="crispEdges" />
      </svg>
    {:else if !built.qrLink}
      <p class="ho-muted">{t('This package is too large for a QR code. Send it as a file.')}</p>
    {/if}
    <div class="app-actions">
      <button class="vn-btn vn-btn--ghost" onclick={restart}>{t('Back')}</button>
      <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => open('delivered')}>{t('Mark as delivered')}</button>
    </div>
  {:else if step === 'done'}
    <p>{t('Delivered to {name}. When you change an address or password, send an update from the project.', { name: code?.name ?? '' })}</p>
    <div class="app-actions"><button class="vn-btn vn-btn--primary" onclick={restart}>{t('Done')}</button></div>
  {/if}
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
</section>

<Dialog open={ask !== null} size="sm" title={ask === 'delivered' ? t('Mark as delivered?') : t('Make the handover package?')} onclose={() => (ask = null)}>
  <ul class="app-confirm-list">
    <li>{t('Customer')}: {customer?.name}</li>
    <li>{t('Receiving device')}: {code?.name}</li>
    {#each picked as p (p.id)}<li>{t('Project')}: {p.name}</li>{/each}
    {#if ask === 'make'}{#each sending as d (d.id)}<li>{d.name} ({whereText(d)})</li>{/each}{/if}
  </ul>
  {#if ask === 'make'}
    <div class="vn-banner vn-banner--warn" role="note">
      <TriangleAlert />
      <div>{withPassword ? t('The package holds the user names and passwords of these devices. Whoever receives it can watch and control them.') : t('The package holds addresses and user names, without passwords.')}</div>
    </div>
    <label class="vn-check"><input type="checkbox" bind:checked={sure} />{t('This is the right customer')}</label>
  {:else}
    <p>{t('Do this only once the customer has accepted the package. Later changes are then marked as not sent yet.')}</p>
  {/if}

  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (ask = null)}>{t('Cancel')}</button>
    {#if ask === 'make'}
      <button class="vn-btn vn-btn--primary" disabled={!sure || busy} onclick={make}>{t('Make package')}</button>
    {:else}
      <button class="vn-btn vn-btn--primary" disabled={busy} onclick={delivered}>{t('Mark as delivered')}</button>
    {/if}
  {/snippet}
</Dialog>

<style>
  .ho { gap: var(--space-3); }
  .ho p, .ho h3 { margin: 0; }
  .ho fieldset { display: flex; flex-direction: column; gap: var(--space-2); margin: 0; padding: 0; border: 0; }
  .ho legend { padding: 0; margin-bottom: var(--space-2); font-weight: 600; }
  .vn-check { display: flex; align-items: flex-start; gap: var(--space-2); cursor: pointer; }
  .vn-check input { flex: none; margin: 3px 0 0; }
  .ho-device > span { display: flex; flex-direction: column; overflow-wrap: anywhere; }
  .ho-muted { color: var(--ink-muted); font-size: 13px; }
  .ho-codes { margin: 0; }
  .ho-codes dt { font-size: 12px; color: var(--ink-muted); }
  .ho-codes dd { margin: 0; font-family: var(--font-mono); font-size: 20px; font-variant-numeric: tabular-nums; }
  .ho-qr { width: min(100%, 320px); aspect-ratio: 1; border-radius: var(--radius-md); }
</style>
