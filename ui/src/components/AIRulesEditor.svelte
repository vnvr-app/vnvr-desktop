<script lang="ts">
  // The rules of one camera: each rule is a
  // type, one zone or line, the classes it applies to, the type's own
  // parameters and the hours it runs. The form is built from the table of
  // types (ai.rules.types); traffic types are listed as coming. Changes apply
  // when the AI settings are saved. Turning off or removing a rule that runs
  // asks first.
  import { t } from '../lib/i18n.svelte.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { kindChoices } from '../lib/zones.ts';
  import { cellsToSchedule, scheduleToCells } from '../lib/alert-rules.ts';
  import {
    MAX_RULES, MAX_RULE_NAME, SCHEDULES, changeType, dirLabel, newRule, paramLabel, ruleProblems, ruleSummary, ruleTypeHint,
    ruleTypeLabel, schedulePreset, scheduleLabel, zonesFor, type SchedulePreset,
  } from '../lib/ai-rules.ts';
  import type { AIRule, AIRuleParam, AIRuleType, Zone } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import WeekGrid from './WeekGrid.svelte';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash from '@lucide/svelte/icons/trash';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Siren from '@lucide/svelte/icons/siren';

  interface Props {
    rules: AIRule[];
    zones: Zone[];
    types: AIRuleType[];
    /** Classes of the active detector. */
    classes: string[];
    /** The camera's name, for the warnings. */
    camera: string;
    /** Rules as saved (running): turning one off or removing it asks first. */
    saved: AIRule[];
    onchange: (rules: AIRule[]) => void;
  }
  let { rules, zones, types, classes, camera, saved, onchange }: Props = $props();

  const ready = $derived(types.filter((x) => x.ready));
  const coming = $derived(types.filter((x) => !x.ready));
  let openId = $state<string | null>(null);
  let custom = $state<Record<string, boolean>>({});
  let ask = $state<{ rule: AIRule; action: 'off' | 'remove' } | null>(null);

  const typeOf = (r: AIRule) => types.find((x) => x.type === r.type);
  const zoneName = (id: string) => {
    const i = zones.findIndex((z) => z.id === id);
    if (i < 0) return id;
    const z = zones[i];
    return z.name || (z.type === 'line' ? t('Line {n}', { n: zones.slice(0, i + 1).filter((x) => x.type === 'line').length }) : t('Zone {n}', { n: zones.slice(0, i + 1).filter((x) => x.type !== 'line').length }));
  };
  const running = (r: AIRule) => saved.some((s) => s.id === r.id && s.enabled);

  function update(id: string, f: (r: AIRule) => AIRule) {
    onchange(rules.map((r) => (r.id === id ? f(r) : r)));
  }

  /** A new rule: the first ready type that has a zone to point at (a line first if there is one). */
  function add() {
    const fit = ready.find((x) => zonesFor(x, zones).length) ?? ready.find((x) => x.type === 'loiter') ?? ready[0];
    if (!fit) return;
    const r = newRule(fit, zones, rules);
    onchange([...rules, r]);
    openId = r.id;
  }

  function setEnabled(r: AIRule, on: boolean) {
    if (!on && running(r)) ask = { rule: r, action: 'off' };
    else update(r.id, (x) => ({ ...x, enabled: on }));
  }

  function remove(r: AIRule) {
    if (running(r)) ask = { rule: r, action: 'remove' };
    else onchange(rules.filter((x) => x.id !== r.id));
  }

  function confirmAsk() {
    if (!ask) return;
    const { rule, action } = ask;
    if (action === 'off') update(rule.id, (x) => ({ ...x, enabled: false }));
    else onchange(rules.filter((x) => x.id !== rule.id));
    ask = null;
  }

  function setType(r: AIRule, type: string) {
    const x = types.find((y) => y.type === type);
    if (x) update(r.id, (old) => changeType(old, x, zones, rules));
  }

  function setClass(r: AIRule, c: string, on: boolean) {
    const cur = r.classes ?? [];
    const next = on ? [...cur.filter((x) => x !== c), c] : cur.filter((x) => x !== c);
    update(r.id, (x) => ({ ...x, classes: next }));
  }

  function setParam(r: AIRule, p: AIRuleParam, v: number | string) {
    update(r.id, (x) => ({ ...x, params: { ...(x.params ?? {}), [p.name]: v } }));
  }

  function setPreset(r: AIRule, p: SchedulePreset) {
    custom[r.id] = p === 'custom';
    if (p !== 'custom') update(r.id, (x) => ({ ...x, schedule: SCHEDULES[p] }));
    else update(r.id, (x) => ({ ...x, schedule: x.schedule || SCHEDULES.night }));
  }

  function choicesOf(type: AIRuleType | undefined): string[] {
    return type?.choices ?? kindChoices(classes);
  }

  function unit(u?: string): string {
    switch (u) {
      case 's':
        return t('seconds');
      case 'min':
        return t('minutes');
      default:
        return u ?? '';
    }
  }

  function problemText(r: AIRule): string {
    const ps = ruleProblems(r, types, zones);
    if (!ps.length) return '';
    if (ps.includes('zone')) return typeOf(r)?.zone === 'line' ? t('Choose a counting line. Draw one above first if there is none.') : t('Choose a zone. Draw one above first if there is none.');
    if (ps.includes('classes')) return t('One of the chosen classes does not fit this rule.');
    if (ps.includes('name')) return t('The name is too long.');
    if (ps.includes('type')) return t('This rule type is not available yet.');
    const p = typeOf(r)?.params.find((x) => ps.includes(`param:${x.name}`));
    return p ? t('{name}: from {min} to {max}.', { name: paramLabel(p.name), min: p.min ?? 0, max: p.max ?? 0 }) : '';
  }
</script>

<section class="app-rules" aria-labelledby="rules-title">
  <div class="app-rules__head">
    <Siren />
    <div>
      <b id="rules-title">{t('Rules')}</b>
      <span>{t('Find behaviour worth a look: someone loitering, a vehicle parked too long, a crowd, a line crossed. Each finding is a violation to review on the Monitoring page, and can send an alert.')}</span>
    </div>
    <button type="button" class="vn-btn" disabled={rules.length >= MAX_RULES || !ready.length} onclick={add}><Plus />{t('Add rule')}</button>
  </div>

  {#if !rules.length}
    <p class="app-rules__note">{t('No rules on this camera.')}</p>
  {/if}

  <ul class="app-rules__list">
    {#each rules as r (r.id)}
      {@const type = typeOf(r)}
      {@const problem = problemText(r)}
      {@const isOpen = openId === r.id}
      {@const fit = type ? zonesFor(type, zones) : []}
      {@const preset = custom[r.id] ? 'custom' : schedulePreset(r.schedule)}
      <li class="app-rules__rule" class:app-rules__rule--off={!r.enabled} class:app-rules__rule--bad={!!problem}>
        <div class="app-rules__row">
          <input type="checkbox" checked={r.enabled} aria-label={t('Rule on')} onchange={(e) => setEnabled(r, e.currentTarget.checked)} />
          <button type="button" class="app-rules__sum" aria-expanded={isOpen} onclick={() => (openId = isOpen ? null : r.id)}>
            <span>{ruleSummary(r, zoneName)}</span>
            <ChevronDown class={isOpen ? 'app-rules__chev app-rules__chev--open' : 'app-rules__chev'} />
          </button>
          <button type="button" class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Remove rule')} title={t('Remove rule')} onclick={() => remove(r)}><Trash /></button>
        </div>
        {#if problem}<p class="app-rules__problem" role="alert"><TriangleAlert />{problem}</p>{/if}

        {#if isOpen}
          <div class="app-rules__form">
            <label class="app-rules__field">
              <span>{t('Type')}</span>
              <select class="vn-input" value={r.type} onchange={(e) => setType(r, e.currentTarget.value)}>
                {#each ready as x (x.type)}<option value={x.type}>{ruleTypeLabel(x.type)}</option>{/each}
                {#if coming.length}
                  <optgroup label={t('Coming later (traffic)')}>
                    {#each coming as x (x.type)}<option value={x.type} disabled>{ruleTypeLabel(x.type)}</option>{/each}
                  </optgroup>
                {/if}
              </select>
              <small>{ruleTypeHint(r.type)}</small>
            </label>

            <label class="app-rules__field">
              <span>{type?.zone === 'line' ? t('Counting line') : t('Zone')}</span>
              <select class="vn-input" value={r.zones[0] ?? ''} onchange={(e) => update(r.id, (x) => ({ ...x, zones: [e.currentTarget.value] }))}>
                {#if !fit.length}<option value="" disabled>{type?.zone === 'line' ? t('No counting line yet') : t('No zone yet')}</option>{/if}
                {#each fit as z (z.id)}<option value={z.id}>{zoneName(z.id)}</option>{/each}
              </select>
            </label>

            <label class="app-rules__field">
              <span>{t('Name')}</span>
              <input class="vn-input" maxlength={MAX_RULE_NAME} placeholder={t('Optional')} value={r.name ?? ''}
                oninput={(e) => update(r.id, (x) => ({ ...x, name: e.currentTarget.value }))} />
            </label>

            {#each type?.params ?? [] as p (p.name)}
              <div class="app-rules__field">
                <span id="rp-{r.id}-{p.name}">{paramLabel(p.name)}</span>
                {#if p.kind === 'enum'}
                  <div class="vn-seg" role="group" aria-labelledby="rp-{r.id}-{p.name}">
                    {#each p.options ?? [] as o (o)}
                      <button type="button" aria-pressed={(r.params?.[p.name] ?? p.defaultStr) === o} onclick={() => setParam(r, p, o)}>{dirLabel(o)}</button>
                    {/each}
                  </div>
                {:else}
                  <span class="app-rules__num">
                    <input class="vn-input" type="number" aria-labelledby="rp-{r.id}-{p.name}" min={p.min} max={p.max} step={p.step ?? 'any'}
                      value={r.params?.[p.name] ?? p.default} oninput={(e) => setParam(r, p, e.currentTarget.valueAsNumber)} />
                    {#if p.unit}<span>{unit(p.unit)}</span>{/if}
                  </span>
                {/if}
              </div>
            {/each}

            <fieldset class="app-rules__field app-rules__wide">
              <legend>{t('Applies to')}</legend>
              <div class="app-rules__checks">
                {#each choicesOf(type) as c (c)}
                  <label class="app-rules__check">
                    <input type="checkbox" checked={(r.classes ?? []).includes(c)} onchange={(e) => setClass(r, c, e.currentTarget.checked)} />
                    <span>{classLabel(c)}</span>
                  </label>
                {/each}
              </div>
            </fieldset>

            <div class="app-rules__field app-rules__wide">
              <label for="rs-{r.id}">{t('Runs')}</label>
              <select id="rs-{r.id}" class="vn-input" value={preset} onchange={(e) => setPreset(r, e.currentTarget.value as SchedulePreset)}>
                {#each ['always', 'night', 'working', 'offHours', 'custom'] as const as p (p)}<option value={p}>{scheduleLabel(p)}</option>{/each}
              </select>
              {#if preset === 'custom'}
                <WeekGrid value={scheduleToCells(r.schedule)} label={t('Rule hours')} onLabel={t('On')} offLabel={t('Off')}
                  onchange={(v) => update(r.id, (x) => ({ ...x, schedule: cellsToSchedule(v) }))} />
              {/if}
              <small>{t('Times follow this computer’s clock.')}</small>
            </div>
          </div>
        {/if}
      </li>
    {/each}
  </ul>
  {#if rules.length}
    <p class="app-rules__note">{t('A zone drawn for a rule also limits what this camera reports: AI only reports people and vehicles inside the drawn zones.')}</p>
  {/if}
</section>

<Dialog open={!!ask} size="sm" title={ask?.action === 'off' ? t('Turn off this rule?') : t('Remove this rule?')} onclose={() => (ask = null)}>
  {#if ask}
    <p>
      {t('“{rule}” on {camera} stops finding violations when you save: {what} in {zone}.', {
        rule: ask.rule.name || ruleTypeLabel(ask.rule.type), camera, what: ruleTypeLabel(ask.rule.type), zone: zoneName(ask.rule.zones[0] ?? ''),
      })}
    </p>
    <p class="app-rules__note">{t('Violations found so far stay on the Monitoring page. Alerts for this rule stop too.')}</p>
  {/if}
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (ask = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger" onclick={confirmAsk}>{ask?.action === 'off' ? t('Turn off') : t('Remove')}</button>
  {/snippet}
</Dialog>

<style>
  .app-rules { display: flex; flex-direction: column; gap: var(--space-3); }
  .app-rules__head { display: grid; grid-template-columns: 20px 1fr auto; align-items: center; gap: var(--space-3); }
  .app-rules__head > :global(svg) { width: 20px; height: 20px; }
  .app-rules__head div { display: flex; flex-direction: column; gap: 2px; font-size: 13px; color: var(--ink-muted); }
  .app-rules__head b { font-size: 14px; font-weight: 500; color: var(--ink); }
  .app-rules__note { font-size: 13px; color: var(--ink-muted); margin: 0; }
  .app-rules__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .app-rules__rule { border: 1px solid var(--line-100); border-radius: var(--radius-md); padding: var(--space-2) var(--space-3); display: flex; flex-direction: column; gap: var(--space-2); }
  .app-rules__rule--off .app-rules__sum { color: var(--ink-muted); }
  .app-rules__rule--bad { border-color: var(--danger-500, #c0392b); }
  .app-rules__row { display: grid; grid-template-columns: auto 1fr auto; align-items: center; gap: var(--space-2); }
  .app-rules__sum { display: flex; align-items: center; justify-content: space-between; gap: var(--space-2); background: none; border: 0; padding: var(--space-1) 0; font: inherit; font-size: 14px; color: var(--ink); text-align: left; cursor: pointer; min-width: 0; }
  .app-rules__sum span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .app-rules :global(.app-rules__chev) { width: 16px; height: 16px; flex: none; transition: transform 0.15s; }
  .app-rules :global(.app-rules__chev--open) { transform: rotate(180deg); }
  .app-rules__problem { display: flex; align-items: center; gap: var(--space-2); margin: 0; font-size: 13px; color: var(--danger-600, #a93226); }
  .app-rules__problem :global(svg) { width: 16px; height: 16px; flex: none; }
  .app-rules__form { display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-3) var(--space-4); padding: var(--space-2) 0 var(--space-1); }
  .app-rules__field { display: flex; flex-direction: column; gap: var(--space-1); font-size: 13px; border: 0; margin: 0; padding: 0; min-width: 0; }
  .app-rules__field > span, .app-rules__field > label, .app-rules__field legend { font-weight: 500; color: var(--ink); padding: 0; }
  .app-rules__field small { color: var(--ink-muted); font-size: 12px; }
  .app-rules__field .vn-seg { align-self: flex-start; }
  .app-rules__wide { grid-column: 1 / -1; }
  .app-rules__num { display: flex; align-items: center; gap: var(--space-2); }
  .app-rules__num input { width: 110px; }
  .app-rules__checks { display: flex; flex-wrap: wrap; gap: var(--space-2) var(--space-4); }
  .app-rules__check { display: inline-flex; align-items: center; gap: var(--space-2); cursor: pointer; font-size: 14px; }
</style>
