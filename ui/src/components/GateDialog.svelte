<script lang="ts">
  // Set up a gate or car park of the vehicle log:
  // its name, kind, places, its lanes (an entry camera, an exit camera, or one
  // camera both ways with a counting line), and what it warns about. Saving
  // always shows what changes first; lanes that do not read plates yet are
  // turned on with the user's word only.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { gateIdFor } from '../lib/gates.ts';
  import type { AIStatus, Gate, GateInfo, GateKind, GateLane, GateWebhook, GateWebhookEvent, GateWebhookResult, LaneRole } from '../core/index.ts';
  import Copy from '@lucide/svelte/icons/copy';
  import Send from '@lucide/svelte/icons/send';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import Dialog from './Dialog.svelte';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash from '@lucide/svelte/icons/trash-2';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Clock from '@lucide/svelte/icons/clock';
  import Lightbulb from '@lucide/svelte/icons/lightbulb';

  interface Props {
    open: boolean;
    /** The gate to change; null for a new one. */
    gate: GateInfo | null;
    gates: GateInfo[];
    status: AIStatus | null;
    onclose: () => void;
    onsaved: (g: GateInfo) => void;
    ondelete?: (g: GateInfo) => void;
  }
  let { open, gate, gates, status, onclose, onsaved, ondelete }: Props = $props();

  const ROLES: LaneRole[] = ['in', 'out', 'both'];
  const OVERSTAY = [0, 2, 4, 8, 12, 24, 48, 72];

  let name = $state('');
  let kind = $state<GateKind>('depot');
  let capacity = $state(0);
  let lanes = $state<GateLane[]>([]);
  let alertUnknown = $state(true);
  let overstayHours = $state(0);
  let enabled = $state(true);
  let tab = $state<'gate' | 'alerts' | 'hook'>('gate');
  // Webhook.
  const EVENTS: GateWebhookEvent[] = ['in', 'out', 'closed'];
  let hookOn = $state(false);
  let hookUrl = $state('');
  let hookEvents = $state<GateWebhookEvent[]>([...EVENTS]);
  let hookPictures = $state(false);
  /** A new secret, shown until saved; '' keeps the stored one. */
  let newSecret = $state('');
  let hadSecret = $state(false);
  let testing = $state(false);
  let tested = $state<GateWebhookResult | null>(null);
  let copied = $state(false);
  let confirm = $state(false);
  let busy = $state(false);
  let error = $state('');

  const cameras = $derived(
    app.devices.filter((d) => !d.remote).flatMap((d) => d.channels.map((c) => ({ key: `${d.id}:${c.index}`, deviceId: d.id, channel: c.index, name: c.name || `CH${c.index}`, device: d.name }))),
  );
  const camName = (l: { deviceId: string; channel: number }) => cameras.find((c) => c.deviceId === l.deviceId && c.channel === l.channel)?.name ?? `CH${l.channel}`;
  /** Lanes of other gates: a camera belongs to one gate only. */
  const taken = $derived(new Set(gates.filter((g) => g.id !== gate?.id).flatMap((g) => g.lanes.map((l) => `${l.deviceId}:${l.channel}`))));

  $effect(() => {
    if (!open) return;
    const g = gate;
    name = g?.name ?? '';
    kind = g?.kind ?? 'depot';
    capacity = g?.capacity ?? 0;
    lanes = g ? g.lanes.map((l) => ({ ...l })) : [];
    alertUnknown = g ? !!g.alertUnknown : true;
    overstayHours = g?.overstayHours ?? 0;
    enabled = g ? g.enabled : true;
    hookOn = !!g?.webhook?.enabled;
    hookUrl = g?.webhook?.url ?? '';
    hookEvents = g?.webhook?.events?.length ? [...g.webhook.events] : [...EVENTS];
    hookPictures = !!g?.webhook?.pictures;
    hadSecret = !!g?.webhook?.hasSecret;
    newSecret = '';
    tested = null;
    copied = false;
    tab = 'gate';
    confirm = false;
    error = '';
  });

  function addLane() {
    const used = new Set(lanes.map((l) => `${l.deviceId}:${l.channel}`));
    const free = cameras.find((c) => !used.has(c.key) && !taken.has(c.key));
    if (!free) return;
    const role: LaneRole = !lanes.some((l) => l.role === 'in') ? 'in' : !lanes.some((l) => l.role === 'out') ? 'out' : 'in';
    lanes = [...lanes, { deviceId: free.deviceId, channel: free.channel, role }];
  }

  function setCamera(i: number, key: string) {
    const c = cameras.find((x) => x.key === key);
    if (c) lanes[i] = { ...lanes[i], deviceId: c.deviceId, channel: c.channel };
  }

  const channelState = (l: GateLane) => status?.channels.find((c) => c.deviceId === l.deviceId && c.channel === l.channel);
  /** Lanes where AI or plate reading is off: saving turns them on. */
  const turnOn = $derived(lanes.filter((l) => !channelState(l)?.enabled || !channelState(l)?.readPlates));
  const noLine = $derived(lanes.filter((l) => l.role === 'both' && !channelState(l)?.lines));

  function makeSecret() {
    const b = new Uint8Array(16);
    crypto.getRandomValues(b);
    newSecret = [...b].map((x) => x.toString(16).padStart(2, '0')).join('');
    copied = false;
  }

  async function copySecret() {
    try {
      await navigator.clipboard.writeText(newSecret);
      copied = true;
    } catch {
      copied = false;
    }
  }

  const hookUrlBad = $derived(!!hookUrl.trim() && !/^https?:\/\/[^/@\s?#]+/i.test(hookUrl.trim()));
  /** Plain http outside the local network: passes would cross the internet unencrypted. */
  const hookPlain = $derived.by(() => {
    try {
      const u = new URL(hookUrl.trim());
      return u.protocol === 'http:' && !/^(localhost|127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|[^.]+$|.*\.local$)/i.test(u.hostname);
    } catch {
      return false;
    }
  });
  const hookHost = $derived.by(() => {
    try {
      return new URL(hookUrl.trim()).host;
    } catch {
      return '';
    }
  });

  function webhook(): GateWebhook | undefined {
    if (!hookOn && !hookUrl.trim() && !hadSecret) return undefined;
    return {
      enabled: hookOn,
      url: hookUrl.trim(),
      ...(newSecret ? { secret: newSecret } : {}),
      ...(hookEvents.length < EVENTS.length ? { events: [...hookEvents] } : {}),
      ...(hookPictures ? { pictures: true } : {}),
    };
  }

  async function test() {
    if (!app.core) return;
    testing = true;
    tested = null;
    try {
      tested = await app.core.testWebhook({ enabled: true, url: hookUrl.trim(), ...(newSecret ? { secret: newSecret } : {}) }, gate?.id);
    } catch (e) {
      tested = { ms: 0, error: aiErrorText(e) };
    } finally {
      testing = false;
    }
  }

  /** A kind this version does not know (a newer VNVR set it): shown and kept. */
  const storedOther = $derived(gate && gate.kind !== 'depot' && gate.kind !== 'parking' ? gate.kind : '');

  /** What a lane's camera sees, in plain words. */
  const seesLabel = (r: LaneRole) => (r === 'in' ? t('Vehicles coming in') : r === 'out' ? t('Vehicles going out') : t('Both, with a counting line'));

  const eventLabel = (e: GateWebhookEvent) => (e === 'in' ? t('Vehicle comes in') : e === 'out' ? t('Vehicle goes out') : t('Visit closed by hand'));

  const problem = $derived.by(() => {
    if (!name.trim()) return t('Give the gate a name.');
    if (!lanes.length) return t('Add at least one camera.');
    const keys = lanes.map((l) => `${l.deviceId}:${l.channel}`);
    if (new Set(keys).size !== keys.length) return t('A camera is chosen twice.');
    if (keys.some((k) => taken.has(k))) return t('A camera already belongs to another gate.');
    if (!lanes.some((l) => l.role !== 'out')) return t('No camera sees vehicles come in.');
    if (!lanes.some((l) => l.role !== 'in')) return t('No camera sees vehicles go out.');
    if (capacity < 0 || capacity > 100000 || !Number.isInteger(capacity)) return t('Places must be a whole number.');
    if (hookOn && (!hookUrl.trim() || hookUrlBad)) return t('Enter the receiving address, starting with http:// or https://.');
    if (hookOn && !hookEvents.length) return t('Choose at least one event to send.');
    return '';
  });

  async function save() {
    const core = app.core;
    if (!core) return;
    busy = true;
    error = '';
    const g: Gate = {
      id: gate?.id ?? gateIdFor(name, gates.map((x) => x.id)),
      name: name.trim(),
      kind,
      ...(capacity ? { capacity } : {}),
      lanes: $state.snapshot(lanes),
      alertUnknown,
      ...(overstayHours ? { overstayHours } : {}),
      ...(webhook() ? { webhook: webhook() } : {}),
      enabled,
    };
    try {
      const saved = await core.setGate(g, turnOn.length > 0);
      confirm = false;
      onsaved(saved);
    } catch (e) {
      error = aiErrorText(e);
      confirm = false;
    } finally {
      busy = false;
    }
  }
</script>

<Dialog {open} size="lg" title={gate ? t('Gate settings') : t('Set up a gate or car park')} {onclose}>
  {#snippet tabs()}
    <div class="vn-tabs" role="tablist" aria-label={t('Gate settings')}>
      <button role="tab" aria-selected={tab === 'gate'} onclick={() => (tab = 'gate')}>{t('Gate and cameras')}</button>
      <button role="tab" aria-selected={tab === 'alerts'} onclick={() => (tab = 'alerts')}>{t('Alerts')}</button>
      <button role="tab" aria-selected={tab === 'hook'} onclick={() => (tab = 'hook')}>Webhook{#if hookOn}<span class="gd-on">{t('On')}</span>{/if}</button>
    </div>
  {/snippet}
  {#if tab === 'hook'}
  <div class="gd gd--tab">
    <p class="gd-lead">{t('Optional. Sends each vehicle coming in or going out at this gate to another program the moment it happens: car park, fleet or attendance software, or your own system. Each message has the plate, the vehicle on the list, the time, the camera and how long it stayed.')}</p>
    <label class="vn-switch"><input type="checkbox" bind:checked={hookOn} /><span class="vn-switch__track"></span>{t('Send to another program')}</label>
    <div class="vn-field" class:vn-field--error={hookUrlBad}>
      <label for="gd-url">{t('Receiving address')}</label>
      <input id="gd-url" class="vn-input vn-input--mono" maxlength="500" placeholder="https://may-chu.local/api/vnvr" bind:value={hookUrl} />
      <span class="vn-field__help">{t('The program that receives gives you this address. VNVR sends the data as JSON (HTTP POST).')}</span>
    </div>
    {#if hookPlain}<div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{t('This address is outside your local network and not encrypted (http). Plates would cross the internet readable by anyone on the way. Use https.')}</div></div>{/if}
    <fieldset class="gd-set">
      <legend>{t('Send when')}</legend>
      {#each EVENTS as ev (ev)}
        <label class="gd-check"><input type="checkbox" checked={hookEvents.includes(ev)} onchange={(e) => (hookEvents = e.currentTarget.checked ? [...hookEvents, ev] : hookEvents.filter((x) => x !== ev))} />{eventLabel(ev)}</label>
      {/each}
    </fieldset>
    <label class="gd-check"><input type="checkbox" bind:checked={hookPictures} />{t('Add the plate picture')}</label>
    <div class="gd-test">
      <button class="vn-btn" disabled={testing || !hookUrl.trim() || hookUrlBad} onclick={() => void test()}><Send />{testing ? t('Sending…') : t('Send a test')}</button>
      {#if tested}
        {#if tested.error}<span class="gd-err" role="status">{t(tested.error)}{tested.code ? ` (HTTP ${tested.code})` : ''}</span>
        {:else}<span class="gd-ok" role="status">{t('Received (HTTP {code}, {ms} ms).', { code: tested.code ?? 200, ms: tested.ms })}</span>{/if}
      {/if}
    </div>
    {#if gate?.webhookStatus && (gate.webhookStatus.sent || gate.webhookStatus.failed)}
      {@const ws = gate.webhookStatus}
      <p class="gd-note">{t('{sent} passes delivered, {failed} failed, {pending} waiting.', { sent: ws.sent, failed: ws.failed, pending: ws.pending })}
        {#if ws.lastError} {t('Last error: {error}', { error: t(ws.lastError) })}{/if}</p>
    {/if}
    <details class="gd-more" open={!!newSecret}>
      <summary>{t('Advanced: security key')}{#if hadSecret || newSecret}<span class="gd-on">{t('On')}</span>{/if}</summary>
      <div class="gd-more__body">
        <span class="vn-field__help">{t('Not required. With a key, the receiving program can check that each message really comes from VNVR (header X-VNVR-Signature, HMAC-SHA256). VNVR never shows a saved key again.')}</span>
        {#if newSecret}
          <div class="gd-secret">
            <code class="vn-mono">{newSecret}</code>
            <button class="vn-btn vn-btn--soft" onclick={() => void copySecret()}><Copy />{copied ? t('Copied') : t('Copy')}</button>
          </div>
          <span class="gd-warn-text">{t('Copy it into the receiving program now. It is saved with the gate and not shown again.')}</span>
        {:else}
          <div class="gd-secret">
            <span>{hadSecret ? t('A key is saved.') : t('No key: messages are not signed.')}</span>
            <button class="vn-btn vn-btn--soft" onclick={makeSecret}><KeyRound />{hadSecret ? t('Make a new key') : t('Make a key')}</button>
          </div>
        {/if}
        <p class="gd-note">{t('A pass that cannot be delivered is tried again 3 times over about 3 minutes, then given up. Passes are not kept for later while VNVR is closed.')}</p>
      </div>
    </details>
    {#if problem && hookOn}<p class="gd-err">{problem}</p>{/if}
  </div>
  {:else if tab === 'alerts'}
  <div class="gd gd--tab">
    <p class="gd-lead">{t('Choose what VNVR tells you about. Alerts show in the notification centre and are sent to Telegram or Zalo if you set them up.')}</p>
    <label class="gd-opt">
      <input type="checkbox" bind:checked={alertUnknown} />
      <span><b>{t('Unknown vehicle comes in')}</b><span>{t('Alert when a plate that is not on the vehicle list comes in.')}</span></span>
    </label>
    <div class="gd-opt">
      <span class="gd-opt__icon"><Clock /></span>
      <span><b>{t('Vehicle inside too long')}</b><span>{t('Mark a vehicle that has not gone out after this time.')}</span></span>
      <select class="vn-input gd-sel" aria-label={t('Vehicle inside too long')} bind:value={overstayHours}>
        {#each OVERSTAY as h (h)}<option value={h}>{h ? t('After {n} hours', { n: h }) : t('Do not mark')}</option>{/each}
      </select>
    </div>
  </div>
  {:else}
  <div class="gd gd--tab">
    <label class="vn-switch gd-master"><input type="checkbox" bind:checked={enabled} /><span class="vn-switch__track"></span>{enabled ? t('Logging vehicles at this gate') : t('Not logging vehicles at this gate')}</label>

    <section class="gd-step">
      <h3><span class="gd-num-badge">1</span>{t('Name and use')}</h3>
      <div class="gd-grid">
        <div class="vn-field">
          <label for="gd-name">{t('Gate name')}</label>
          <input id="gd-name" class="vn-input" maxlength="60" placeholder={t('e.g. Main gate')} bind:value={name} />
        </div>
        <div class="vn-field">
          <label for="gd-cap">{t('Parking places')}</label>
          <input id="gd-cap" class="vn-input gd-num" type="number" min="0" step="1" bind:value={capacity} />
          <span class="vn-field__help">{t('Leave 0 if you do not need free places counted.')}</span>
        </div>
      </div>
      <div class="gd-kinds" role="radiogroup" aria-label={t('Used for')}>
        <label class="gd-kind" class:gd-kind--on={kind === 'depot'}>
          <input type="radio" name="gd-kind" value="depot" bind:group={kind} />
          <span><b>{t('Company vehicles')}</b><span>{t('Who is in or out, roll call, trips.')}</span></span>
        </label>
        <label class="gd-kind" class:gd-kind--on={kind === 'parking'}>
          <input type="radio" name="gd-kind" value="parking" bind:group={kind} />
          <span><b>{t('Car park')}</b><span>{t('Visitors and customers: how many are inside, free places.')}</span></span>
        </label>
        {#if storedOther}
          <label class="gd-kind" class:gd-kind--on={kind === storedOther}>
            <input type="radio" name="gd-kind" value={storedOther} bind:group={kind} />
            <span><b>{t('Other kind ({code})', { code: storedOther })}</b><span>{t('Set by a newer VNVR. Kept as it is when you save.')}</span></span>
          </label>
        {/if}
      </div>
    </section>

    <section class="gd-step">
      <h3><span class="gd-num-badge">2</span>{t('Cameras at the gate')}</h3>
      <p class="gd-lead">{t('Pick the camera that sees vehicles come in and the one that sees them go out. VNVR reads each plate and links the exit to the entry.')}</p>
      {#if lanes.length}
        <div class="gd-lane gd-lane--head" aria-hidden="true"><span>{t('Camera')}</span><span>{t('This camera sees')}</span><span></span></div>
      {/if}
      {#each lanes as l, i (i)}
        <div class="gd-lane">
          <select class="vn-input" aria-label={t('Camera')} value={`${l.deviceId}:${l.channel}`} onchange={(e) => setCamera(i, e.currentTarget.value)}>
            {#each cameras as c (c.key)}
              <option value={c.key} disabled={taken.has(c.key)}>{c.name} · {c.device}{taken.has(c.key) ? ` (${t('another gate')})` : ''}</option>
            {/each}
          </select>
          <select class="vn-input" aria-label={t('This camera sees')} bind:value={lanes[i].role}>
            {#each ROLES as r (r)}<option value={r}>{seesLabel(r)}</option>{/each}
          </select>
          <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Remove {camera}', { camera: camName(l) })} onclick={() => (lanes = lanes.filter((_, j) => j !== i))}><Trash /></button>
        </div>
      {:else}
        <p class="gd-empty">{t('No camera yet.')}</p>
      {/each}
      {#if lanes.length < 8}<button class="vn-btn vn-btn--soft gd-add" disabled={!cameras.length} onclick={addLane}><Plus />{t('Add a camera')}</button>{/if}
      {#if noLine.length}
        <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{t('{camera} has no counting line yet. Draw one in its AI settings, or every vehicle it reads counts as passing.', { camera: noLine.map(camName).join(', ') })}</div></div>
      {/if}
      <p class="gd-tip"><Lightbulb />{t('Tip: put the camera close to the lane so plates look big and sharp. One camera can serve both ways if you draw a counting line across the lane in its AI settings.')}</p>
    </section>

    {#if problem && name}<p class="gd-err">{problem}</p>{/if}
  </div>
  {/if}
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  {#snippet footer()}
    {#if gate && ondelete}<button class="vn-btn vn-btn--ghost gd-del" onclick={() => ondelete(gate)}><Trash />{t('Delete gate')}</button>{/if}
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--ghost" onclick={onclose}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={!!problem || busy} onclick={() => (confirm = true)}>{t('Save')}</button>
  {/snippet}
</Dialog>

<Dialog open={confirm} size="sm" title={gate ? t('Save {name}?', { name: name.trim() }) : t('Add {name}?', { name: name.trim() })} onclose={() => (confirm = false)}>
  <div class="gd">
    <ul class="gd-sum">
      {#each lanes as l, i (i)}<li><b>{camName(l)}</b>: {seesLabel(l.role)}</li>{/each}
      <li>{kind === 'parking' ? t('Car park') : kind === 'depot' ? t('Company vehicles') : t('Other kind ({code})', { code: kind })}{capacity ? `, ${t('{n} places', { n: capacity })}` : ''}</li>
      <li>{alertUnknown ? t('Alerts for vehicles not on the list') : t('No alert for vehicles not on the list')}</li>
      {#if overstayHours}<li>{t('Marks vehicles inside longer than {n} hours', { n: overstayHours })}</li>{/if}
      {#if !enabled}<li>{t('Logging is off: passes are not recorded.')}</li>{/if}
      {#if hookOn}<li>{t('Each pass is sent to {host}', { host: hookHost })}{newSecret ? `, ${t('with a new signature key')}` : ''}{hookPictures ? `, ${t('with the plate picture')}` : ''}</li>
      {#if hookOn && hookPlain}<li class="gd-warn-text">{t('Not encrypted: plates cross the internet readable on the way.')}</li>{/if}
      {:else if gate?.webhook?.enabled}<li>{t('Webhook turned off: passes are no longer sent')}</li>{/if}
    </ul>
    {#if turnOn.length}
      <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>
        {t('AI and plate reading will be turned on for {cameras}. They then run whenever VNVR runs, use more of this computer, and keep a picture of every plate read, for 30 days.', { cameras: turnOn.map(camName).join(', ') })}
      </div></div>
    {/if}
    <p class="gd-note">{t('Plates are read on this computer only. The change is written to the audit log.')}</p>
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (confirm = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void save()}>{turnOn.length ? t('Turn on and save') : t('Save')}</button>
  {/snippet}
</Dialog>

<style>
  .gd { display: flex; flex-direction: column; gap: var(--space-4); }
  /* Same height on every tab, so the dialog does not jump when switching. */
  .gd--tab { min-height: min(540px, 60vh); }
  .gd-lead { margin: 0; color: var(--ink-muted); font-size: 13px; }
  .gd-grid { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: var(--space-3); align-items: start; }
  .gd-master { font-weight: 600; }
  .gd-step { display: flex; flex-direction: column; gap: var(--space-3); padding: var(--space-4); border: 1px solid var(--line-200); border-radius: var(--radius-md); }
  .gd-step h3 { margin: 0; display: flex; align-items: center; gap: var(--space-2); font-size: 15px; font-weight: 600; }
  .gd-num-badge { display: inline-grid; place-items: center; width: 22px; height: 22px; border-radius: 50%; background: var(--brand-fill); color: var(--on-brand-fill); font-size: 12px; font-weight: 700; }
  .gd-kinds { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: var(--space-2); }
  .gd-kind { display: flex; gap: var(--space-2); align-items: flex-start; padding: var(--space-3); border: 1px solid var(--line-200); border-radius: var(--radius-md); cursor: pointer; }
  .gd-kind--on { border-color: var(--brand); background: var(--brand-soft, var(--bg-200)); }
  .gd-kind input { margin-top: 2px; }
  .gd-kind > span, .gd-opt > span:not(.gd-opt__icon) { display: flex; flex-direction: column; gap: 2px; font-size: 14px; flex: 1; }
  .gd-kind > span > span, .gd-opt > span > span { color: var(--ink-muted); font-size: 13px; }
  .gd-opt { display: flex; gap: var(--space-3); align-items: center; padding: var(--space-3) var(--space-4); border: 1px solid var(--line-200); border-radius: var(--radius-md); }
  .gd-opt__icon { display: inline-grid; place-items: center; width: 20px; color: var(--ink-muted); }
  .gd-opt__icon :global(svg) { width: 18px; height: 18px; }
  .gd-lane--head { font-size: 12px; color: var(--ink-muted); font-weight: 500; }
  .gd-empty { margin: 0; font-size: 13px; color: var(--ink-muted); }
  .gd-tip { margin: 0; display: flex; gap: var(--space-2); align-items: flex-start; font-size: 12px; color: var(--ink-muted); }
  .gd-tip :global(svg) { width: 14px; height: 14px; flex-shrink: 0; margin-top: 2px; }
  .gd-more { border: 1px solid var(--line-200); border-radius: var(--radius-md); padding: var(--space-3) var(--space-4); }
  .gd-more summary { cursor: pointer; font-weight: 600; font-size: 14px; }
  .gd-more__body { display: flex; flex-direction: column; gap: var(--space-2); margin-top: var(--space-3); }
  .gd-num { width: 10ch; }
  .gd-set { display: flex; flex-direction: column; gap: var(--space-2); border: 0; padding: 0; margin: 0; }
  .gd-set legend { font-weight: 600; font-size: 14px; margin-bottom: var(--space-2); }
  .gd-lane { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1.2fr) auto; gap: var(--space-2); align-items: center; }
  .gd-add { align-self: flex-start; }
  .gd-check { display: inline-flex; gap: var(--space-2); align-items: center; font-size: 14px; }
  .gd-sel { width: auto; }
  .gd-err { margin: 0; font-size: 13px; color: var(--danger); }
  .gd-sum { margin: 0; padding-left: 18px; display: flex; flex-direction: column; gap: 4px; }
  .gd-note { margin: 0; font-size: 12px; color: var(--ink-muted); }
  .gd-del { color: var(--danger); }
  .gd-on { margin-left: 6px; padding: 0 6px; border-radius: 9px; background: var(--ok-soft, var(--bg-200)); color: var(--ok); font-size: 11px; line-height: 18px; }
  .gd-secret { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .gd-secret code { padding: 4px 8px; border-radius: var(--radius-sm); background: var(--bg-200); word-break: break-all; }
  .gd-warn-text { font-size: 12px; color: var(--warn); }
  .gd-test { display: flex; gap: var(--space-3); align-items: center; flex-wrap: wrap; }
  .gd-ok { font-size: 13px; color: var(--ok); }
  @media (max-width: 640px) { .gd-grid, .gd-kinds { grid-template-columns: 1fr; } }
</style>
