<script lang="ts">
  // Before a scenario works on its own: what it will do, what leaves this
  // computer, and what is switched on at its cameras.
  import type { FlowState } from '../../core/index.ts';
  import { t, currentLanguage } from '../../lib/i18n.svelte.ts';
  import { app } from '../../lib/app.svelte.ts';
  import { providerName } from '../../lib/alert-text.ts';
  import { aiErrorText } from '../../lib/ai-text.ts';
  import { toast } from '../../lib/toast.svelte.ts';
  import { flows } from '../../lib/flows/flows.svelte.ts';
  import { applyNeeds, fixable } from '../../lib/flows/needs.ts';
  import { SHAPES, alarmOf, asksByClock, callsIn, sendsOf, startOf } from '../../lib/flows/graph.ts';
  import { SENDERS, accountOf, camKey, camName, chatsText, host, isSender, needText, noChat, phrase, serviceName, typeLabel, usedVoice } from '../../lib/flows/blocks.ts';
  import Dialog from '../Dialog.svelte';
  import CodeXml from '@lucide/svelte/icons/code-xml';
  import CloudUpload from '@lucide/svelte/icons/cloud-upload';
  import RadioReceiver from '@lucide/svelte/icons/radio-receiver';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    /** 'on': turn it on; 'save': keep a changed one working; 'fix': only what the cameras lack. */
    go: { flow: FlowState; mode: 'on' | 'save' | 'fix' | 'run' } | null;
    onclose: () => void;
    ondone: (s: FlowState) => void;
    /** 'run' was agreed to. */
    onrun?: () => void;
    /** Only show the way instead. */
    onsim?: () => void;
  }
  let { go, onclose, ondone, onrun, onsim }: Props = $props();

  let busy = $state(false);
  let error = $state('');
  $effect(() => {
    if (go) error = '';
  });

  const d = $derived(flows.data);
  const f = $derived(go?.flow);
  const cams = $derived(f ? (startOf(f).cfg.cams ?? []) : []);
  const acts = $derived(f ? [...new Set(f.nodes.filter((n) => SHAPES[n.type].action && !n.off).map((n) => phrase(n, d)))] : []);
  const out = $derived.by(() => {
    if (!f) return [];
    const l = sendsOf(f, usedVoice(flows.data)).filter((n) => !noChat(n, d)).map((n) => {
      const c = n.cfg;
      if (isSender(n.type)) {
        const name = accountOf(n.type, c.identity, d)?.name ?? '', provider = providerName(SENDERS[n.type]), to = chatsText(n, d);
        return c.picture ? t('A message with the picture through {name} ({provider}): {to}', { name, provider, to }) : t('A message through {name} ({provider}): {to}', { name, provider, to });
      }
      switch (n.type) {
        case 'ask':
          return t('Pictures and the question to {name}', { name: serviceName(d, c.service) });
        case 'http':
          return t('What the request holds, to {host}', { host: host(c.url) });
        case 'python':
          return !c.internet ? '' : c.hosts?.includes('*') ? t('What the Python code sends, to any site') : t('What the Python code sends, to {hosts}', { hosts: c.hosts?.join(', ') ?? '' });
        case 'speak':
          if (c.where !== 'remote') return t('The words to say to {name}', { name: (c.voice || usedVoice(d)).startsWith('google:') ? 'Google Cloud' : 'Microsoft Azure' });
          return t('The words to {host}', { host: host(c.url) });
        default:
          return c.picture ? t('The words and the picture to {host}', { host: host(c.url) }) : t('The words to {host}', { host: host(c.url) });
      }
    });
    const by = go?.mode === 'run' ? undefined : alarmOf(f);
    if (by) l.push(t('When a step fails, a message through {name}: {to}', { name: accountOf(by, startOf(f).cfg.identity, d)?.name ?? providerName(SENDERS[by]), to: chatsText({ type: by, cfg: startOf(f).cfg }, d) }));
    return [...new Set(l.filter(Boolean))];
  });
  const open = $derived(!!f && go?.mode !== 'run' && callsIn(f).length > 0);
  const coded = $derived(!!f?.nodes.some((n) => n.type === 'python' && !n.off));
  const auto = $derived((f?.needs ?? []).filter((x) => fixable(x, d)));
  const byHand = $derived((f?.needs ?? []).filter((x) => !fixable(x, d)));
  /** One line per camera, so ten cameras stay readable. */
  const lines = (l: FlowState['needs']) => {
    const m = new Map<string, { who: string; what: string[] }>();
    for (const x of l) {
      const k = x.what === 'module' ? '' : camKey(x.cam), who = x.what === 'module' ? t('This computer') : camName(d, x.cam);
      const e = m.get(k) ?? { who, what: [] }, s = needText(x);
      if (!e.what.includes(s)) e.what.push(s);
      m.set(k, e);
    }
    return [...m.values()];
  };
  /** Chats a message has nobody to go to. */
  const alone = $derived(f ? [...new Set(f.nodes.filter((n) => !n.off).map((n) => noChat(n, d)).filter(Boolean))] : []);
  const perDay = $derived(f ? asksByClock(f) : 0);
  /** Providers whose daily limit is used up before the day ends. */
  const short = $derived(f && perDay ? d.services.filter((s) => s.dailyMax < perDay && f.nodes.some((n) => n.type === 'ask' && !n.off && n.cfg.service === s.id)) : []);
  const asks = $derived(!!f?.nodes.some((n) => n.type === 'ask' && !n.off));

  async function yes() {
    const core = app.core;
    if (!core || !go) return;
    if (go.mode === 'run') return onrun?.();
    busy = true;
    error = '';
    try {
      const { flow, mode } = go;
      if (auto.length && mode !== 'save') {
        const room = await applyNeeds(core, flow.needs, d);
        if (!room) toast(t('A camera already uses 4 models, the most it can have. Change its models by hand.'), { kind: 'danger' });
      }
      const s = mode === 'on' ? await core.turnFlow(flow.id, true, true) : mode === 'save' ? await core.saveFlow($state.snapshot(flow) as FlowState, true) : (await core.flows()).flows.find((x) => x.id === flow.id)!;
      toast(mode === 'on' ? t('{name} is on.', { name: flow.name }) : mode === 'save' ? t('Saved.') : t('The cameras are set.'));
      if (s.on && callsIn(s).length && (await core.flowCalls()).error) toast(t('The port for incoming webhooks is used by another program. Open the “{name}” block and choose another one.', { name: typeLabel('call') }), { kind: 'danger' });
      ondone(s);
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open={!!go} title={go?.mode === 'run' ? t('Run “{name}” once, for real?', { name: f?.name ?? '' }) : go?.mode === 'on' ? t('Turn on “{name}”?', { name: f?.name ?? '' }) : go?.mode === 'save' ? t('Save “{name}” and keep it on?', { name: f?.name ?? '' }) : t('Set up the cameras for “{name}”?', { name: f?.name ?? '' })} onclose={() => busy || onclose()}>
  {#if f}
    <div class="go">
      {#if go?.mode !== 'fix'}
        <section>
          <h4>{go?.mode === 'run' ? t('This happens now, if the run gets to it') : t('VNVR will do this by itself, without asking again')}</h4>
          <ul>{#each acts as a (a)}<li>{a.charAt(0).toLocaleUpperCase() + a.slice(1)}</li>{/each}</ul>
          <p>{t('Cameras: {names}', { names: cams.map((c) => camName(d, c)).join(', ') })}</p>
        </section>
        {#if out.length}
          <section class="go__out">
            <h4><CloudUpload />{t('This leaves the computer')}</h4>
            <ul>{#each out as a (a)}<li>{a}</li>{/each}</ul>
            <p>{t('People may be in these pictures. You are responsible for telling them and for whom you send to.')}{#if asks}{' '}{t('An AI can answer wrongly, and the provider may charge for each picture.')}{/if}</p>
            {#if perDay && go?.mode !== 'run'}<p>{t('On the clock alone, it asks the AI about {count} times a day.', { count: perDay.toLocaleString(currentLanguage()) })}</p>{/if}
            {#if go?.mode !== 'run'}{#each short as s (s.id)}<p class="warn">{t('{name} stops at {max} pictures a day, so part of the day is not watched. Raise the limit or ask less often.', { name: s.name, max: s.dailyMax.toLocaleString(currentLanguage()) })}</p>{/each}{/if}
          </section>
        {/if}
        {#if coded}
          <section class="go__out">
            <h4><CodeXml />{t('Your Python code runs on this computer')}</h4>
            <p>{t('In the sandbox, each time the scenario gets there. You confirmed the code and are responsible for what it does.')}</p>
          </section>
        {/if}
        {#if open}
          <section class="go__out">
            <h4><RadioReceiver />{t('Others can start it from outside')}</h4>
            <p>{t('VNVR opens a port on this computer while the scenario is on. Any device on your own network that has the secret address can start the scenario. Nothing on the internet can, unless you put a tunnel in front of it.')}</p>
          </section>
        {/if}
      {/if}
      {#if auto.length}
        <section>
          <h4>{t('This is switched on, because the scenario needs it')}</h4>
          <ul>{#each lines(auto) as l (l.who)}<li><b>{l.who}</b>: {l.what.join('; ')}</li>{/each}</ul>
          <p>{t('It makes the computer work more. Turning the scenario off does not undo it.')}</p>
        </section>
      {/if}
      {#if byHand.length || alone.length}
        <section>
          <h4><TriangleAlert />{t('You still have to do this')}</h4>
          <ul>
            {#each lines(byHand) as l (l.who)}<li><b>{l.who}</b>: {l.what.join('; ')}</li>{/each}
            {#each alone as a (a)}<li>{a} {t('Open its block, or Settings, Notifications.')}</li>{/each}
          </ul>
          <p>{t('Until then these blocks do nothing.')}</p>
        </section>
      {/if}
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
    </div>
  {/if}
  {#snippet footer()}
    <button class="vn-btn" disabled={busy} onclick={onclose}>{t('Cancel')}</button>
    {#if go?.mode === 'run'}<button class="vn-btn" onclick={() => onsim?.()}>{t('Only simulate')}</button>{/if}
    <button class="vn-btn vn-btn--primary" disabled={busy || (go?.mode === 'fix' && !auto.length)} onclick={() => void yes()}>{go?.mode === 'run' ? t('Run now') : go?.mode === 'on' ? t('Turn on') : go?.mode === 'save' ? t('Save') : t('Set up')}</button>
  {/snippet}
</Dialog>

<style>
  .go { display: flex; flex-direction: column; gap: var(--space-4); }
  section { display: flex; flex-direction: column; gap: 6px; }
  h4 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 14px; line-height: 20px; font-weight: 600; }
  h4 :global(svg) { width: 18px; height: 18px; flex: none; color: var(--warn); }
  ul { margin: 0; padding-left: 20px; font-size: 14px; line-height: 21px; }
  li { overflow-wrap: anywhere; }
  p { margin: 0; font-size: 13px; line-height: 19px; color: var(--ink-muted); }
  .go__out { padding: var(--space-3) var(--space-4); border-radius: var(--radius-md); background: var(--warn-soft); }
  .go__out p { color: var(--ink); }
  .warn { font-weight: 600; }
</style>
