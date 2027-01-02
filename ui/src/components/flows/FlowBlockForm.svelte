<script lang="ts">
  // The settings of the chosen block.
  import type { FlowCam, FlowNode, FlowSender } from '../../core/index.ts';
  import { t } from '../../lib/i18n.svelte.ts';
  import { app } from '../../lib/app.svelte.ts';
  import { aiErrorText } from '../../lib/ai-text.ts';
  import { ruleTypeLabel } from '../../lib/event-labels.ts';
  import { ruleTypeHint } from '../../lib/ai-rules.ts';
  import { flows } from '../../lib/flows/flows.svelte.ts';
  import { calls, startOf } from '../../lib/flows/graph.ts';
  import { SENDERS, WEEK, accountOf, accountsOf, camKey, dayName, deviceKindLabel, isSender, noChat, opLabel, tokenLabel, fieldLabel, portLabel, shown, spanText, stored, thingLabel, thingsOf, tokens, zoneName } from '../../lib/flows/blocks.ts';
  import { insteadText } from '../../lib/flows/voice.ts';
  import { providerName } from '../../lib/alert-text.ts';
  import IdentityDialog, { type IdentityGo } from '../IdentityDialog.svelte';
  import FlowNumber from './FlowNumber.svelte';
  import FlowCallForm from './FlowCallForm.svelte';
  import FlowValues from './FlowValues.svelte';
  import FlowApiForm from './FlowApiForm.svelte';
  import FlowPythonForm from './FlowPythonForm.svelte';
  import EventsOffNote from '../EventsOffNote.svelte';
  import VoiceSelect from './VoiceSelect.svelte';
  import VoiceSetup from './VoiceSetup.svelte';
  import Check from '@lucide/svelte/icons/check';
  import Plus from '@lucide/svelte/icons/plus';
  import Settings2 from '@lucide/svelte/icons/settings-2';
  import QrCode from '@lucide/svelte/icons/qr-code';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import CloudUpload from '@lucide/svelte/icons/cloud-upload';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  interface Props {
    node: FlowNode;
    /** Opens the AI settings of a camera. */
    onai: (c: FlowCam) => void;
  }
  let { node, onai }: Props = $props();
  const c = $derived(node.cfg);
  const d = $derived(flows.data);
  const set = flows.set.bind(flows);
  const id = (k: string) => `flow-${node.id}-${k}`;

  const cams = $derived(startOf(flows.flow!).cfg.cams ?? []);
  const zones = $derived(cams.length === 1 ? (d.zones[camKey(cams[0]!)] ?? []) : []);
  const allCams = $derived(d.devices.flatMap((dev) => dev.channels.map((ch) => ({ cam: { device: dev.id, channel: ch.index } as FlowCam, name: ch.name || dev.name, dev: dev.name, many: dev.channels.length > 1 }))));
  const things = $derived(thingsOf(d));
  const RULES = ['loiter', 'line_cross', 'crowd', 'parked', 'left_zone', 'near_vehicle', 'lying', 'using_phone'];
  /** Areas, or lines for the rule about lines. */
  const places = $derived(zones.filter((z) => (z.type === 'line') === (node.type === 'behave' && c.rule === 'line_cross')));

  /** What a camera's AI looks for, in words. */
  const findsText = (l: readonly string[]) => {
    const others = l.filter((x) => x !== 'person' && !WHEELS.includes(x));
    return [...(l.includes('person') ? ['person'] : []), ...(l.some((x) => WHEELS.includes(x)) ? ['vehicle'] : []), ...others].slice(0, 5).map(thingLabel).join(', ');
  };
  const WHEELS = ['vehicle', 'bicycle', 'car', 'motorbike', 'motorcycle', 'bus', 'truck'];
  let q = $state('');
  const listed = $derived(allCams.filter((x) => !q.trim() || `${x.name} ${x.dev}`.toLowerCase().includes(q.trim().toLowerCase())));
  const same = (a: FlowCam, b: FlowCam) => a.device === b.device && a.channel === b.channel;
  function toggleCam(x: FlowCam) {
    set({ cams: cams.some((y) => same(x, y)) ? cams.filter((y) => !same(x, y)) : [...cams, x] });
    void flows.loadZones();
  }
  const toggle = (l: string[] | undefined, x: string) => ((l ?? []).includes(x) ? (l ?? []).filter((y) => y !== x) : [...(l ?? []), x]);

  /** The account this block, or what Start tells of a failure, goes through. */
  const sender = $derived(isSender(node.type) ? node.type : node.type === 'start' ? c.alarm : undefined);
  const account = $derived(sender && accountOf(sender, c.identity, d));
  let going = $state<IdentityGo | null>(null);
  /** The block the window was opened from gets the new account, if it is still open. */
  let from = '';
  function addAccount() {
    if (!sender) return;
    from = node.id;
    going = { provider: SENDERS[sender] };
  }
  async function saved(i: string) {
    app.notifyVersion++;
    await flows.loadData();
    if (going && !going.id && flows.sel === from && c.identity !== i) set({ identity: i, chats: undefined });
  }
  const alarms = $derived((Object.keys(SENDERS) as FlowSender[]).flatMap((s) => accountsOf(s, d).map((x): [string, string] => [`${s}:${x.id}`, t('In VNVR and through {name} ({provider})', { name: x.name, provider: providerName(x.provider) })])));
  const alarm = $derived(c.alarm ? `${c.alarm}:${account?.id ?? ''}` : '');
  function setAlarm(v: string) {
    const [by, ...rest] = v.split(':');
    set({ alarm: (by || undefined) as FlowSender | undefined, identity: rest.join(':') || undefined, chats: undefined });
  }
  let area = $state<HTMLTextAreaElement>();
  function addToken(k: string, path = '') {
    const label = tokenLabel(k) + (path && `.${path}`);
    const v = area?.value ?? shown(c.text), at = area?.selectionStart ?? v.length;
    set({ text: stored(`${v.slice(0, at)}{${label}}${v.slice(at)}`) });
  }

  /** The usual lengths, to click. */
  const spans = (l: number[], none = ''): [number, string][] => l.map((s) => [s, s ? spanText(s) : none]);
  /** Values only a call to another system gives. */
  const called = $derived(flows.flow!.nodes.some((n) => n.type === 'http' || n.type === 'python'));
  const received = $derived(flows.flow!.nodes.some((n) => n.type === 'call'));
  const LEFTS = ['data', 'answer', 'reply', 'status', 'person', 'plate', 'camera'];
  const OPS = ['is', 'not', 'has', 'hasnot', 'more', 'less', 'empty', 'filled'] as const;

  let speaking = $state(false);
  let speakError = $state('');
  let voices = $state(false);
  async function hear() {
    speaking = true;
    speakError = '';
    try {
      // The tokens have no value yet: read as their names.
      speakError = insteadText(await app.core!.speakTest(shown(c.text).replace(/[{}]/g, ''), c.volume ?? 70, c.voice, c.rate));
    } catch (e) {
      speakError = aiErrorText(e);
    } finally {
      speaking = false;
    }
  }
</script>

{#snippet recipients(by: FlowSender)}
  {#if account}
    {@const why = noChat({ type: by, cfg: c }, d)}
    <div class="vn-field">
      <span class="ff-label">{t('Send to')}</span>
      {#if account.chats.length}
        {#if why}<p class="ff-note ff-warn">{why}</p>{/if}
        <ul class="ff-cams">
          {#each [...account.chats, ...(c.chats ?? []).filter((x) => !account.chats.some((y) => y.id === x)).map((x) => ({ id: x, name: t('Removed chat') }))] as x (x.id)}
            <li><label><input type="checkbox" checked={!!c.chats?.includes(x.id)} onchange={() => { const l = toggle(c.chats, x.id); set({ chats: l.length ? l : undefined }); }} /><span>{x.name || x.id}{#if x.name && by !== 'zchat'}<small>{x.id}</small>{/if}</span></label></li>
          {/each}
        </ul>
        {#if !c.chats?.length}<p class="ff-note ff-warn">{t('Choose at least one person or group to send to.')}</p>{/if}
      {:else}
        <p class="ff-note">{why}</p>
      {/if}
      <button type="button" class="vn-btn vn-btn--soft ff-start" onclick={() => (going = { provider: account.provider, id: account.id, again: account.state === 'lost' && by === 'zchat' })}>{#if account.state === 'lost' && by === 'zchat'}<QrCode />{t('Sign in again', { context: 'button' })}{:else}<Settings2 />{t('Change the chats')}{/if}</button>
    </div>
  {/if}
{/snippet}
{#snippet help(s: string)}<span class="vn-field__help">{s}</span>{/snippet}
{#snippet select(k: string, label: string, value: string, options: [string, string][], change: (v: string) => void, hint = '')}
  <div class="vn-field">
    <label for={id(k)}>{label}</label>
    <select id={id(k)} class="vn-input" {value} onchange={(e) => change(e.currentTarget.value)}>
      {#each options as [v, l] (v)}<option value={v}>{l}</option>{/each}
    </select>
    {#if hint}{@render help(hint)}{/if}
  </div>
{/snippet}
{#snippet span(k: string, label: string, value: number, min: number, usual: [number, string][], change: (v: number) => void, hint = '')}
  <FlowNumber id={id(k)} time {label} {value} {min} {usual} {hint} onchange={change} />
{/snippet}
{#snippet hours()}
  <div class="ff-two">
    <div class="vn-field"><label for={id('from')}>{t('From')}</label><input id={id('from')} type="time" class="vn-input" value={c.from ?? ''} onchange={(e) => set({ from: e.currentTarget.value })} /></div>
    <div class="vn-field"><label for={id('to')}>{t('To')}</label><input id={id('to')} type="time" class="vn-input" value={c.to ?? ''} onchange={(e) => set({ to: e.currentTarget.value })} /></div>
  </div>
{/snippet}
{#snippet words(label: string, placeholder = '')}
  <div class="vn-field">
    <label for={id('text')}>{label}</label>
    <textarea id={id('text')} class="vn-input ff-area" rows="3" maxlength="1000" {placeholder} bind:this={area} value={shown(c.text)} oninput={(e) => set({ text: stored(e.currentTarget.value) }, 'text')} onblur={() => flows.stopTyping()}></textarea>
    <div class="ff-chips" role="group" aria-label={t('Fill in when it runs')}>
      {#each tokens().filter(([k]) => k !== 'picture' && (called || (k !== 'reply' && k !== 'status')) && (received || k !== 'data')) as [k, l] (k)}<button type="button" class="ff-chip" onclick={() => addToken(k)}><Plus />{l}</button>{/each}
    </div>
    <FlowValues {node} kind="data" onpick={(p) => addToken('data', p)} />
    <FlowValues {node} kind="reply" onpick={(p) => addToken('reply', p)} />
    {#if c.text?.includes('{plate}')}{@render help(t('The camera must read plates. This block waits up to 15 seconds for the plate of the vehicle; when none is read, the message says so.'))}{/if}
  </div>
{/snippet}
{#snippet zone()}
  {#if places.length || c.zone}
    {@render select('zone', c.rule === 'line_cross' ? t('Which line') : t('Where in the picture'), c.zone ?? '', [['', c.rule === 'line_cross' ? t('Any line') : t('Whole picture')], ...places.map((z): [string, string] => [z.id, zoneName(zones, z.id)])], (v) => set({ zone: v || undefined }), cams.length > 1 ? t('A zone belongs to one camera.') : '')}
  {/if}
{/snippet}
{#snippet address()}
  <div class="vn-field">
    <label for={id('url')}>URL</label>
    <input id={id('url')} class="vn-input vn-input--mono" inputmode="url" autocomplete="off" spellcheck="false" maxlength="2048" placeholder="https://" value={c.url ?? ''} oninput={(e) => set({ url: e.currentTarget.value.trim() }, 'url')} onblur={() => flows.stopTyping()} />
    {@render help(node.type === 'speak' ? t('VNVR posts the words as JSON; the speaker’s system reads them aloud. The address is kept encrypted.') : t('n8n, Home Assistant or your own software gets the words and the picture as JSON. The address is kept encrypted.'))}
  </div>
{/snippet}

<div class="ff">
  {#if node.type === 'start'}
    <div class="vn-field">
      <span class="ff-label">{t('Cameras')} <span class="ff-count">{t('{n} chosen', { n: cams.length })}</span></span>
      {#if allCams.length > 8}<input class="vn-input ff-find" placeholder={t('Find a camera')} aria-label={t('Find a camera')} bind:value={q} />{/if}
      {#if !allCams.length}
        <p class="ff-note">{t('Add a recorder or camera first.')}</p>
      {:else}
        <ul class="ff-cams">
          {#each listed as x (camKey(x.cam))}
            <li><label><input type="checkbox" checked={cams.some((y) => same(x.cam, y))} onchange={() => toggleCam(x.cam)} /><span>{x.name}{#if x.many}<small>{x.dev}</small>{/if}</span></label></li>
          {/each}
        </ul>
      {/if}
    </div>
    {#if cams.length}
      <div class="vn-field">
        <span class="ff-label">{t('AI monitoring of these cameras')}</span>
        <ul class="ff-cams">
          {#each cams as x (camKey(x))}
            {@const ai = flows.ai[camKey(x)]}
            <li class="ff-ai"><span><b>{allCams.find((y) => same(x, y.cam))?.name ?? x.device}</b><small class:ff-warn={ai && !ai.enabled}>{!ai ? t('Loading…') : ai.enabled ? t('Detects: {things}', { things: findsText(ai.finds) }) : t('AI is off')}</small></span>
              <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('AI settings')} title={t('AI settings')} onclick={() => onai(x)}><Settings2 /></button></li>
          {/each}
        </ul>
        {@render help(t('Monitoring says what the camera sees; the scenario does what comes next. Turning the scenario on also switches on what a camera lacks.'))}
      </div>
    {/if}
    <div class="vn-field">
      <span class="ff-label">{t('When')}</span>
      <div class="vn-seg" role="group" aria-label={t('When')}>
        <button type="button" aria-pressed={!c.from} onclick={() => set({ from: undefined, to: undefined })}>{t('All day')}</button>
        <button type="button" aria-pressed={!!c.from} onclick={() => c.from || set({ from: '22:00', to: '06:00' })}>{t('Between hours')}</button>
      </div>
    </div>
    {#if c.from}{@render hours()}{/if}
    {@render span('rest', t('Rest between two runs'), c.rest ?? 0, 0, spans([0, 60, 300, 1800], t('No rest')), (rest) => set({ rest }), t('On each camera. Keeps somebody who stands there for long from sending message after message.'))}
    {@render select('busy', t('Something new while it runs'), c.busy ?? 'skip', [['skip', t('Ignore it')], ['queue', t('Wait, then run')], ['both', t('Run side by side')]], (v) => set({ busy: v as 'skip' }))}
    {@render select('alarm', t('When a step fails'), alarm, [['', t('Tell me in VNVR')], ...(c.alarm && !account ? [[alarm, t('Removed account')] as [string, string]] : []), ...alarms], setAlarm, `${t('Told at once, then at most once an hour while it goes on failing, and again when it works.')}${alarms.length ? '' : ` ${t('Add an account in Settings, Notifications to be told there too.')}`}`)}
    {#if c.alarm}{#if account}{@render recipients(c.alarm)}{:else}<p class="ff-note ff-warn">{noChat({ type: c.alarm, cfg: c }, d)}</p>{/if}{/if}
  {:else if node.type === 'see'}
    {@render select('class', t('What to detect', { context: 'scenario' }), c.class ?? '', [...(things.some((x) => x.cls === c.class) || !c.class ? [] : [[c.class, thingLabel(c.class)] as [string, string]]), ...things.map((x): [string, string] => [x.cls, `${thingLabel(x.cls)} (${x.model.name})`])], (v) => set({ class: v }), t('This list grows when you add a model on the AI page.'))}
    {@render zone()}
    {@render span('hold', t('How long in view'), c.hold ?? 0, 0, spans([0, 3, 10, 30, 120], t('At once')), (hold) => set({ hold }))}
  {:else if node.type === 'behave'}
    {@render select('rule', t('Behaviour'), c.rule ?? '', RULES.map((r) => [r, ruleTypeLabel(r)]), (v) => set({ rule: v, zone: undefined }), `${ruleTypeHint(c.rule ?? '')} ${t('The zone and the time come from the rule set on the camera.')}`)}
    {@render zone()}
  {:else if node.type === 'device'}
    {@render select('kind', t('What it reports'), c.kind ?? 'loss', [['loss', deviceKindLabel('loss')], ['tamper', deviceKindLabel('tamper')], ['motion', deviceKindLabel('motion')]], (v) => set({ kind: v as 'loss' }))}
    <EventsOffNote deviceIds={cams.map((x) => x.device)} text={t('Its cameras do not start this scenario.')} />
  {:else if node.type === 'clock'}
    <div class="vn-field">
      <span class="ff-label">{t('When')}</span>
      <div class="vn-seg" role="group" aria-label={t('When')}>
        <button type="button" aria-pressed={!c.at} onclick={() => c.at && set({ at: undefined, days: undefined, every: c.every || 300 })}>{t('Again and again')}</button>
        <button type="button" aria-pressed={!!c.at} onclick={() => c.at || set({ at: '07:00' })}>{t('At a set time')}</button>
      </div>
    </div>
    {#if c.at}
      <div class="vn-field"><label for={id('at')}>{t('Time')}</label><input id={id('at')} type="time" class="vn-input" value={c.at} onchange={(e) => e.currentTarget.value && set({ at: e.currentTarget.value })} /></div>
      <div class="vn-field">
        <span class="ff-label">{t('Days')}</span>
        <div class="ff-chips">
          <button type="button" class="ff-chip" aria-pressed={!c.days?.length} onclick={() => set({ days: undefined })}>{t('Every day')}</button>
          {#each WEEK as x (x)}<button type="button" class="ff-chip" aria-pressed={!!c.days?.includes(x)} onclick={() => { const l = c.days?.includes(x) ? c.days.filter((y) => y !== x) : [...(c.days ?? []), x]; set({ days: l.length ? l : undefined }); }}>{dayName(x)}</button>{/each}
        </div>
        {@render help(t('Only in the hours set on Start. For several times a day, add one of these blocks for each.'))}
      </div>
    {:else}
      {@render span('every', t('Run again after'), c.every ?? 300, 1, spans([60, 300, 900, 1800, 3600]), (every) => set({ every }), t('Only in the hours set on Start.'))}
    {/if}
  {:else if node.type === 'call'}
    <FlowCallForm {node} />
  {:else if node.type === 'plate'}
    <p class="ff-note">{t('Runs each time a plate is read on the chosen cameras.')}</p>
  {:else if node.type === 'face'}
    <div class="vn-field">
      <span class="ff-label">{t('Who counts as known')}</span>
      {#if d.people.length}
        <div class="ff-chips">
          <button type="button" class="ff-chip" aria-pressed={!c.people?.length} onclick={() => set({ people: undefined })}>{#if !c.people?.length}<Check />{/if}{t('Everybody saved')}</button>
          {#each d.people as p (p.id)}
            {@const on = !!c.people?.includes(p.id)}
            <button type="button" class="ff-chip" aria-pressed={on} onclick={() => set({ people: toggle(c.people, p.id) })}>{#if on}<Check />{/if}{p.name}</button>
          {/each}
        </div>
        {#if c.people?.length}{@render help(t('Other people you saved count as strangers here.'))}{/if}
      {:else}
        <p class="ff-note">{t('Nobody is saved yet, so everybody is a stranger.')}</p>
        <button type="button" class="vn-btn vn-btn--soft" onclick={() => app.follow(() => { app.aiPeopleTab = 'people'; app.openAI('people'); })}><Plus />{t('Add people')}</button>
      {/if}
    </div>
    {@render span('wait', t('Wait for a clear face'), c.wait ?? 15, 1, spans([5, 15, 30, 60]), (wait) => set({ wait }), t('Then it goes on as “Face not clear”.'))}
    <p class="ff-note"><ShieldCheck />{t('Faces are compared on this computer only.')}</p>
  {:else if node.type === 'ask'}
    {#if d.services.length}
      {@render select('service', t('AI provider'), c.service ?? '', [...(d.services.some((s) => s.id === c.service) ? [] : [['', t('Choose an AI provider')] as [string, string]]), ...d.services.map((s): [string, string] => [s.id, s.name])], (v) => set({ service: v }))}
    {:else}
      <div class="vn-field"><span class="ff-label">{t('AI provider')}</span><p class="ff-note">{t('No AI provider is set up yet.')}</p></div>
    {/if}
    <button type="button" class="vn-btn vn-btn--soft ff-start" onclick={() => app.openModels('providers')}><Plus />{t('Add an AI provider')}</button>
    <div class="vn-field">
      <label for={id('question')}>{t('Question about the picture')}</label>
      <textarea id={id('question')} class="vn-input ff-area" rows="3" maxlength="500" placeholder={t('Is somebody climbing over the gate?')} value={c.question ?? ''} oninput={(e) => set({ question: e.currentTarget.value }, 'question')} onblur={() => flows.stopTyping()}></textarea>
      {@render help(d.services.find((s) => s.id === c.service)?.kind === 'gvision' ? t('This provider finds objects by their English names: Dog, Backpack.') : t('Ask so that “Yes” is what you want to know.'))}
    </div>
    {@render select('fail', t('When the provider fails or has no pictures left today'), c.fail ?? 'unsure', ['unsure', 'yes', 'no'].map((p) => [p, t('Go on as “{port}”', { port: portLabel(p) })]), (v) => set({ fail: v as 'no' }))}
    <p class="ff-note"><CloudUpload />{t('The picture leaves this computer, to the AI provider you choose. The provider may charge for it.')}</p>
  {:else if node.type === 'list'}
    {@render select('group', t('Which vehicles'), c.group ?? '', [['', t('Every listed vehicle')], ...[...new Set([...d.groups, ...(c.group ? [c.group] : [])])].map((g): [string, string] => [g, g])], (v) => set({ group: v || undefined }), t('Vehicles and their groups are in Monitoring, Vehicle management.'))}
  {:else if node.type === 'hours'}
    {@render hours()}
  {:else if node.type === 'snap'}
    {@render select('cam', t('From'), c.cam ? camKey(c.cam) : '', [['', t('The camera that saw it')], ...allCams.map((x): [string, string] => [camKey(x.cam), x.many ? `${x.name} (${x.dev})` : x.name])], (v) => set({ cam: allCams.find((x) => camKey(x.cam) === v)?.cam, ...(v ? { object: undefined } : {}) }))}
    {#if !c.cam}
      <div class="vn-field"><span class="ff-label">{t('How much')}</span>
        <div class="vn-seg" role="group" aria-label={t('How much')}>
          <button type="button" aria-pressed={!c.object} onclick={() => set({ object: undefined })}>{t('Whole picture')}</button>
          <button type="button" aria-pressed={!!c.object} onclick={() => set({ object: true })}>{t('Close up')}</button>
        </div>
        {@render help(t('Close up cuts to what was detected.'))}
      </div>
    {/if}
  {:else if isSender(node.type)}
    {@const accounts = accountsOf(node.type, d)}
    {#if accounts.length}
      {@render select('identity', t('Send as'), account?.id ?? '', [...(account ? [] : [['', c.identity ? t('Removed account') : t('Choose an account')] as [string, string]]), ...accounts.map((x): [string, string] => [x.id, x.account && x.account !== x.name ? `${x.name} (${x.account})` : x.name])], (v) => set({ identity: v, chats: undefined }))}
    {:else}
      <div class="vn-field"><span class="ff-label">{t('Send as')}</span><p class="ff-note">{noChat(node, d)}</p></div>
    {/if}
    <button type="button" class="vn-btn vn-btn--soft ff-start" onclick={addAccount}>{#if node.type === 'zchat'}<QrCode />{accounts.length ? t('Sign in to another account') : t('Sign in to Zalo Chat')}{:else}<Plus />{node.type === 'tele' ? t('Add a Telegram bot') : t('Add a Zalo bot')}{/if}</button>
    {@render recipients(node.type)}
    {@render words(t('Message'))}
    <label class="ff-check"><input type="checkbox" checked={!!c.picture} onchange={(e) => set({ picture: e.currentTarget.checked || undefined })} /><span>{t('Send the picture with it')}</span></label>
  {:else if node.type === 'notice'}
    {@render words(t('Message'))}
    <label class="ff-check"><input type="checkbox" checked={!!c.loud} onchange={(e) => set({ loud: e.currentTarget.checked || undefined })} /><span>{t('With a sound')}</span></label>
  {:else if node.type === 'speak'}
    <div class="vn-field"><span class="ff-label">{t('Which speaker')}</span>
      <div class="vn-seg" role="group" aria-label={t('Which speaker')}>
        <button type="button" aria-pressed={c.where !== 'remote'} onclick={() => set({ where: 'computer' })}>{t('This computer')}</button>
        <button type="button" aria-pressed={c.where === 'remote'} onclick={() => set({ where: 'remote' })}>{t('API or webhook')}</button>
      </div>
      {@render help(c.where === 'remote' ? t('A speaker elsewhere, through its own system.') : t('The speakers of the computer VNVR runs on. The sound must be on.'))}
    </div>
    {#if c.where === 'remote'}{@render address()}{/if}
    {@render words(t('Say this'), t('This area has cameras.'))}
    {#if c.where !== 'remote'}
      <div class="vn-field">
        <label for={id('voice')}>{t('Voice')}</label>
        <VoiceSelect id={id('voice')} value={c.voice ?? ''} inherit onchange={(v) => set({ voice: v || undefined })} />
      </div>
      <button type="button" class="vn-btn vn-btn--soft ff-start" onclick={() => (voices = true)}><Settings2 />{t('Voices of Microsoft and Google')}</button>
      <div class="vn-field">
        <FlowNumber id={id('rate')} label={t('Reading speed')} suffix="%" min={50} max={200} value={c.rate ?? d.speech?.rate ?? 100} onchange={(rate) => set({ rate }, 'rate')} />
        <input aria-label={t('Reading speed')} type="range" min="50" max="200" step="1" value={c.rate ?? d.speech?.rate ?? 100} oninput={(e) => set({ rate: Number(e.currentTarget.value) }, 'rate')} onchange={() => flows.stopTyping()} />
      </div>
    {/if}
    <div class="vn-field">
      <FlowNumber id={id('volume')} label={t('Volume')} suffix="%" min={1} max={100} value={c.volume ?? 70} onchange={(volume) => set({ volume }, 'volume')} />
      <input aria-label={t('Volume')} type="range" min="1" max="100" step="1" value={c.volume ?? 70} oninput={(e) => set({ volume: Number(e.currentTarget.value) }, 'volume')} onchange={() => flows.stopTyping()} />
    </div>
    {#if c.where !== 'remote'}
      <button type="button" class="vn-btn vn-btn--soft ff-start" disabled={speaking || !c.text?.trim()} onclick={() => void hear()}>{#if speaking}<LoaderCircle class="app-spin" />{:else}<Volume2 />{/if}{t('Play it now')}</button>
      {#if speakError}<div class="vn-banner vn-banner--danger" role="alert"><div>{speakError}</div></div>{/if}
    {/if}
  {:else if node.type === 'hook'}
    {@render address()}
    {@render words(t('Message'))}
    <label class="ff-check"><input type="checkbox" checked={!!c.picture} onchange={(e) => set({ picture: e.currentTarget.checked || undefined })} /><span>{t('Send the picture with it')}</span></label>
  {:else if node.type === 'http'}
    <FlowApiForm {node} />
  {:else if node.type === 'python'}
    <FlowPythonForm {node} />
  {:else if node.type === 'cond'}
    {@render select('left', t('Value'), c.left ?? 'answer', LEFTS.map((k) => [k, tokenLabel(k)]), (v) => set({ left: v as 'reply', pick: undefined }))}
    {#if c.left === 'reply' || c.left === 'data'}
      <div class="vn-field">
        <label for={id('pick')}>Field</label>
        <input id={id('pick')} class="vn-input vn-input--mono" maxlength="200" autocomplete="off" spellcheck="false" placeholder={t('Optional, for example data.0.name')} value={c.pick ?? ''} oninput={(e) => set({ pick: e.currentTarget.value.trim() || undefined }, 'pick')} onblur={() => flows.stopTyping()} />
        <FlowValues {node} kind={c.left} picked={c.pick ?? ''} onpick={(p) => set({ pick: c.pick === p ? undefined : p })} />
      </div>
    {/if}
    {@render select('op', t('Condition'), c.op ?? 'has', OPS.map((k) => [k, opLabel(k)]), (v) => set({ op: v as 'is' }))}
    {#if c.op !== 'empty' && c.op !== 'filled'}
      <div class="vn-field"><label for={id('value')}>{fieldLabel('value')}</label><input id={id('value')} class="vn-input" maxlength="1000" autocomplete="off" inputmode={c.op === 'more' || c.op === 'less' ? 'decimal' : undefined} value={c.value ?? ''} oninput={(e) => set({ value: e.currentTarget.value }, 'value')} onblur={() => flows.stopTyping()} /></div>
    {/if}
    {@render help(c.op === 'more' || c.op === 'less' ? t('Both have to be numbers, else it goes on as “No”.') : t('Capital and small letters count as the same. Spaces, dots and dashes in a number plate do not matter.'))}
  {:else if node.type === 'mark'}
    <div class="vn-field">
      <label for={id('label')}>{fieldLabel('label')}</label>
      <input id={id('label')} class="vn-input" maxlength="60" value={c.label ?? ''} oninput={(e) => set({ label: e.currentTarget.value }, 'label')} onblur={() => flows.stopTyping()} />
      {@render help(t('Shown on the Events page, with the picture.'))}
    </div>
  {:else if node.type === 'wait'}
    {@render span('secs', t('How long'), c.secs ?? 30, 1, spans([10, 30, 60, 300, 1800, 3600]), (secs) => set({ secs }), t('Then the next block does its work. Put “Take a picture” after it to see how things are by then.'))}
  {:else if node.type === 'once'}
    {@render span('gap', t('Yes only once in'), c.gap ?? 600, 1, spans([60, 300, 600, 3600, 86400]), (gap) => set({ gap }), t('On each camera. Goes on as “Yes” the first time and as “No” until this time is over, so the same thing is not reported again and again. A test run always goes on as “Yes”.'))}
  {:else}
    <p class="ff-note">{t('This way ends here.')}</p>
  {/if}
  {#if calls(node)}
    {@render span('limit', t('Wait at most'), c.limit ?? 0, 0, spans([0, 10, 30, 60, 120], t('No limit of its own')), (v) => set({ limit: v || undefined }))}
    <FlowNumber id={id('retry')} label={t('Tries again when it fails')} suffix={t('times', { context: 'unit' })} max={1000} value={c.retry ?? 0} usual={[[0, t('Do not try again')], [1, '1'], [2, '2'], [3, '3']]} onchange={(v) => set({ retry: v || undefined })} />
    {#if c.retry && ['zalo', 'tele', 'zchat', 'hook', 'http', 'python', 'speak'].includes(node.type)}{@render help(t('When the other side got it but answered too late, the same thing may arrive twice.'))}{/if}
  {/if}
</div>

<IdentityDialog go={going} onclose={() => (going = null)} onsaved={(i) => void saved(i)} />
<VoiceSetup open={voices} onclose={() => (voices = false)} />

<style>
  .ff { display: flex; flex-direction: column; gap: var(--space-4); }
  .ff .vn-field label, .ff-label { font-size: 13px; font-weight: 600; line-height: 18px; }
  .ff-count { font-weight: 400; color: var(--ink-muted); }
  .ff .vn-input { height: 36px; font-size: 13px; }
  .ff .ff-area { height: auto; padding: 8px 10px; resize: vertical; line-height: 19px; }
  .ff-two { display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-3); }
  .ff-start { align-self: flex-start; }
  .ff .vn-seg { align-self: flex-start; }
  .ff-cams { list-style: none; margin: 0; padding: 4px 0; border: 1px solid var(--line-100); border-radius: var(--radius-md); max-height: 236px; overflow: auto; }
  .ff-cams li { display: flex; align-items: center; gap: var(--space-2); padding: 0 4px 0 10px; min-height: 36px; }
  .ff .ff-cams label { flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; padding: 6px 0; font-weight: 400; cursor: pointer; }
  .ff-cams label span { overflow-wrap: anywhere; min-width: 0; }
  .ff-cams .ff-ai { min-height: 48px; }
  .ff-ai > span { flex: 1; min-width: 0; overflow-wrap: anywhere; font-size: 13px; line-height: 18px; }
  .ff-ai b { font-weight: 600; }
  .ff-cams small.ff-warn { color: var(--warn); }
  .ff-cams small { display: block; font-size: 12px; line-height: 16px; color: var(--ink-muted); }
  .ff input[type='checkbox'] { width: 18px; height: 18px; margin: 0; flex: none; accent-color: var(--brand-fill); }
  .ff input[type='range'] { width: 100%; accent-color: var(--brand-fill); }
  .ff-check { display: flex; align-items: center; gap: 10px; font-size: 13px; cursor: pointer; }
  .ff-chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .ff-chip { display: inline-flex; align-items: center; gap: 5px; border: 1px solid var(--line-100); background: var(--bg-200); color: var(--ink); border-radius: 99px; padding: 3px 11px; font: inherit; font-size: 13px; line-height: 20px; cursor: pointer; }
  .ff-chip:hover { border-color: var(--brand); }
  .ff-chip[aria-pressed='true'] { background: var(--brand-soft); border-color: var(--brand); color: var(--brand); }
  .ff-chip :global(svg) { width: 14px; height: 14px; }
  .ff-note { display: flex; align-items: center; gap: 10px; margin: 0; padding: 10px 12px; border-radius: var(--radius-md); background: var(--bg-200); font-size: 13px; line-height: 19px; }
  .ff-note :global(svg) { width: 18px; height: 18px; flex: none; color: var(--ink-muted); }
</style>
