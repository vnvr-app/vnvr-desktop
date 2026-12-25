<script lang="ts">
  // VNVR AI settings of one camera (plan
  // ai-page P2): on/off, what to detect, how sensitive, the zones drawn on
  // the latest picture, and the camera's AI alerts. Opened from the AI
  // page rows and the camera's right panel.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { kindChoices, linesOf } from '../lib/zones.ts';
  import { cooldownLabel, sensitivityLabel } from '../lib/alert-text.ts';
  import type { AIChannelConfig, AISensitivity } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import ZoneEditor from './ZoneEditor.svelte';
  import AIRulesEditor from './AIRulesEditor.svelte';
  import { pruneRules, ruleProblems } from '../lib/ai-rules.ts';
  import type { AIRule, AIRuleType } from '../core/index.ts';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import RectangleEllipsis from '@lucide/svelte/icons/rectangle-ellipsis';

  interface Props {
    open: boolean;
    deviceId: string;
    channel: number;
    onclose: () => void;
    /** After a save (the AI page refreshes its rows). */
    onsaved?: () => void;
  }
  let { open, deviceId, channel, onclose, onsaved }: Props = $props();

  const SENS: AISensitivity[] = ['low', 'medium', 'high'];
  const COOLDOWNS = [0, 10, 30, 60, 300];

  let enabled = $state(false);
  let cfg = $state<AIChannelConfig>({ kinds: [], sensitivity: 'medium', zones: [], cooldownSec: 0 });
  let classes = $state<string[]>([]);
  let picture = $state('');
  let taking = $state(false);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state('');
  /** Counting lines when the dialog opened: adding the first one asks first (10 fps). */
  let savedLines = $state(0);
  /** Rule types (ai.rules.types) and the rules as saved (turning a running one off asks first). */
  let ruleTypes = $state<AIRuleType[]>([]);
  let savedRules = $state<AIRule[]>([]);
  /** Rules dropped because their zone was removed, until the next save. */
  let droppedRules = $state(0);
  let confirmCount = $state(false);
  /** Turning plate reading on asks first: it costs much more CPU. */
  let confirmPlates = $state(false);

  const device = $derived(app.devices.find((d) => d.id === deviceId));
  const name = $derived(device?.channels.find((c) => c.index === channel)?.name || t('Channel {n}', { n: channel }));
  const choices = $derived(kindChoices(classes));
  const all = $derived(!cfg.kinds.length);

  $effect(() => {
    if (!open || !app.core) return;
    const core = app.core;
    let gone = false;
    loaded = false;
    error = '';
    picture = '';
    taking = true;
    core.getAISettings(deviceId, channel).then(
      (s) => {
        if (gone) return;
        enabled = s.enabled;
        cfg = structuredClone(s.config ?? { kinds: [], sensitivity: 'medium', zones: [], cooldownSec: 0 });
        savedLines = linesOf(cfg.zones).length;
        cfg.rules ??= [];
        savedRules = $state.snapshot(cfg.rules);
        droppedRules = 0;
        classes = s.classes ?? [];
        loaded = true;
      },
      (e) => { if (!gone) error = errorText(e); },
    );
    core.snapshot(deviceId, channel).then(
      (s) => { if (!gone) { picture = `data:${s.mime};base64,${s.data}`; taking = false; } },
      () => { if (!gone) taking = false; },
    );
    core.aiRuleTypes().then((x) => { if (!gone) ruleTypes = x; }, () => {});
    return () => { gone = true; };
  });

  function setKind(k: string, on: boolean) {
    // From "everything" the first untick keeps all the others.
    const cur = cfg.kinds.length ? cfg.kinds : choices;
    const next = on ? [...cur.filter((x) => x !== k), k] : cur.filter((x) => x !== k);
    cfg.kinds = choices.every((c) => next.includes(c)) ? [] : choices.filter((c) => next.includes(c));
  }

  /** Counting needs AI at 10 frames a second on this camera instead of 5: say so before the first line is saved. */
  function askSave() {
    if (enabled && savedLines === 0 && linesOf(cfg.zones).length > 0) confirmCount = true;
    else void save();
  }

  async function save() {
    confirmCount = false;
    if (!app.core) return;
    busy = true;
    error = '';
    try {
      await app.core.patchAISettings({ deviceId, channel, enabled, ...$state.snapshot(cfg) });
      onsaved?.();
      onclose();
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  const noKind = $derived(!all && !cfg.kinds.length);
  const badRules = $derived((cfg.rules ?? []).some((r) => ruleProblems(r, ruleTypes, cfg.zones).length > 0));

  /** New zones from the editor; rules whose zone is gone go with it (the core does the same). */
  function setZones(z: typeof cfg.zones) {
    cfg.zones = z;
    const kept = pruneRules(cfg.rules ?? [], z);
    droppedRules += (cfg.rules?.length ?? 0) - kept.length;
    cfg.rules = kept;
  }
</script>

<Dialog {open} size="lg" title={t('AI settings: {name}', { name })} {onclose}>
  {#if loaded}
    <div class="app-aich">
      <label class="app-aich__check app-aich__main">
        <input type="checkbox" bind:checked={enabled} />
        <span><b>{t('Detect with VNVR AI on this camera')}</b></span>
      </label>

      <fieldset class="app-aich__set">
        <legend>{t('Detect')}</legend>
        <div class="app-aich__checks">
          {#each choices as k (k)}
            <label class="app-aich__check">
              <input type="checkbox" checked={all || cfg.kinds.includes(k)} onchange={(e) => setKind(k, e.currentTarget.checked)} />
              <span>{classLabel(k)}</span>
            </label>
          {/each}
        </div>
      </fieldset>

      <div class="app-aich__row">
        <div class="app-aich__set">
          <span class="app-aich__label" id="aich-sens">{t('Sensitivity')}</span>
          <div class="vn-seg" role="group" aria-labelledby="aich-sens">
            {#each SENS as s (s)}
              <button type="button" aria-pressed={cfg.sensitivity === s} onclick={() => (cfg.sensitivity = s)}>{sensitivityLabel(s)}</button>
            {/each}
          </div>
          <span class="app-aich__note">
            {cfg.sensitivity === 'low'
              ? t('Fewer false alarms; may miss people far away or in the dark.')
              : cfg.sensitivity === 'high'
                ? t('Catches more, also far away or in the dark; more false alarms.')
                : t('A balance for most cameras.')}
          </span>
        </div>
        <div class="app-aich__set">
          <label class="app-aich__label" for="aich-cool">{t('Wait between detections')}</label>
          <select id="aich-cool" class="vn-input" bind:value={cfg.cooldownSec}>
            {#each COOLDOWNS as s (s)}<option value={s}>{cooldownLabel(s)}</option>{/each}
          </select>
        </div>
      </div>

      <section class="app-aich__set">
        <span class="app-aich__label">{t('Zones and counting lines')}</span>
        <ZoneEditor zones={cfg.zones} {picture} loading={taking} onchange={setZones} />
      </section>

      {#if ruleTypes.length}
        <AIRulesEditor rules={cfg.rules ?? []} zones={cfg.zones} types={ruleTypes} {classes} camera={name} saved={savedRules} onchange={(r) => (cfg.rules = r)} />
        {#if droppedRules}<div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{t('{count, plural, one {# rule was removed} other {# rules were removed}} with the zone or line it used.', { count: droppedRules })}</div></div>{/if}
      {/if}

      <section class="app-aich__alert">
        <RectangleEllipsis />
        <div>
          <b>{t('Read licence plates')}</b>
          <span>{cfg.plates ? t('On: vehicles’ plates are read and can be searched in Playback.') : t('Off. Needs a camera close to the road: plates at least about 90 pixels wide.')}</span>
        </div>
        <label class="app-aich__check">
          <input type="checkbox" checked={!!cfg.plates} onchange={(e) => { if (e.currentTarget.checked) { e.currentTarget.checked = false; confirmPlates = true; } else cfg.plates = false; }} />
          <span>{t('Read plates')}</span>
        </label>
      </section>

      <p class="app-aich__note">{t('Alerts are set on each kind of monitoring, under Vehicle management and People.')}</p>
    </div>
  {:else if !error}
    <p>{t('Loading…')}</p>
  {/if}
  {#if noKind}<div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>{t('Nothing is chosen: this camera will report nothing.')}</div></div>{/if}
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}

  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={onclose}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy || !loaded || badRules} title={badRules ? t('A rule needs fixing first.') : undefined} onclick={askSave}>{t('Save')}</button>
  {/snippet}
</Dialog>

<Dialog open={confirmCount} title={t('Start counting on {name}?', { name })} onclose={() => (confirmCount = false)}>
  <div class="app-aich">
    <p>{t('Counting lines on this camera: {count}. People and vehicles crossing them are counted in or out, every hour. Counting starts when you save; earlier video is not counted.', { count: linesOf(cfg.zones).length })}</p>
    <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>
      {t('To catch fast motorbikes, VNVR AI checks this camera 10 times a second instead of 5: about twice the processor or graphics work for this camera. With many counting cameras this computer may fall behind; the Monitoring page shows when it does.')}
    </div></div>
    <p class="app-aich__note">{t('The counts are kept for 400 days on this computer and are shown on the Monitoring page under Counting.')}</p>
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (confirmCount = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void save()}>{t('Save and start counting')}</button>
  {/snippet}
</Dialog>

<Dialog open={confirmPlates} title={t('Read licence plates on {name}?', { name })} onclose={() => (confirmPlates = false)}>
  <div class="app-aich">
    <p>{t('VNVR AI will look for the plate of every car, motorbike, bus and truck on this camera, read it up to 8 times while the vehicle is in view, and keep the plate, a picture of it and of the vehicle for 30 days on this computer.')}</p>
    <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>
      {t('This camera will be analysed on its main stream at up to 1920 pixels instead of the small sub stream. On the test computer each plate looked at took about {ms} ms on two processor cores, and on a busy street this camera needed about {x} times the work of detection alone. Turn it on for one or two cameras at the gate or the road, not every camera.', { ms: 40, x: 3 })}
    </div></div>
    <p class="app-aich__note">{t('A plate is only shown when it was read clearly; otherwise the result says it needs checking. Plates too small, at an angle or blurred are not read: the plate search then says this camera cannot read plates.')}</p>
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (confirmPlates = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" onclick={() => { cfg.plates = true; confirmPlates = false; }}>{t('Read plates')}</button>
  {/snippet}
</Dialog>


<style>
  .app-aich { display: flex; flex-direction: column; gap: var(--space-4); }
  .app-aich__check { display: inline-flex; align-items: center; gap: var(--space-2); font-size: 14px; cursor: pointer; }
  .app-aich__main b { font-weight: 500; }
  .app-aich__checks { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-5); }
  .app-aich__set { border: 0; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .app-aich__set legend, .app-aich__label { font-size: 14px; font-weight: 500; padding: 0; }
  .app-aich__set .vn-seg { align-self: flex-start; }
  .app-aich__row { display: grid; grid-template-columns: 1fr auto; gap: var(--space-4); }
  .app-aich__note { font-size: 13px; color: var(--ink-muted); margin: 0; }
  .app-aich__alert { display: grid; grid-template-columns: 20px 1fr auto; align-items: center; gap: var(--space-3); padding: var(--space-3); border: 1px solid var(--line-100); border-radius: var(--radius-md); }
  .app-aich__alert div { display: flex; flex-direction: column; gap: 2px; font-size: 13px; color: var(--ink-muted); }
  .app-aich__alert b { font-size: 14px; font-weight: 500; color: var(--ink); }
  .app-aich__alert :global(svg) { width: 20px; height: 20px; }
</style>
