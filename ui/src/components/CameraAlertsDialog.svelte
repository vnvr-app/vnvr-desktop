<script lang="ts">
  // Which cameras alert for one kind of finding (people, vehicles or
  // violations). The same AI alert rules as before, shown by kind: zones,
  // hours and the pause between alerts stay per camera, under "Details".
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { moduleLabel } from '../lib/modules.ts';
  import { alertsKind, normalizePart, partFor, withKind } from '../lib/alert-rules.ts';
  import type { AIModule, AIStatus, EventKind, StoredAlertRule } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import AlertRuleDialog from './AlertRuleDialog.svelte';
  import NotifyMissing from './NotifyMissing.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    module: AIModule;
    kind: EventKind;
    status: AIStatus;
    onclose: () => void;
    onsaved: (rules: StoredAlertRule[]) => void;
  }
  let { module, kind, status, onclose, onsaved }: Props = $props();

  let rules = $state<StoredAlertRule[] | null>(null);
  /** Cameras switched here and not saved yet. */
  let picked = $state<Record<string, boolean>>({});
  let details = $state<{ deviceId: string; channel: number } | null>(null);
  let asking = $state(false);
  let busy = $state(false);
  let error = $state('');

  function load() {
    app.core?.alertRules().then((r) => ((rules = r), onsaved(r)), (e) => (error = aiErrorText(e)));
  }
  load();

  const cameras = $derived(
    app.devices
      .filter((d) => !d.remote)
      .flatMap((d) => d.channels.filter((c) => status.channels.some((s) => s.deviceId === d.id && s.channel === c.index && s.enabled)).map((c) => ({ key: `${d.id}:${c.index}`, deviceId: d.id, channel: c.index, name: c.name, device: d.name }))),
  );
  type Cam = (typeof cameras)[number];
  const partOf = (c: Cam) => partFor(rules ?? [], c.deviceId, c.channel, 'ai').part;
  const saved = (c: Cam) => alertsKind(partOf(c), kind);
  const on = (c: Cam) => picked[c.key] ?? saved(c);
  const changes = $derived(cameras.filter((c) => on(c) !== saved(c)));

  async function save() {
    const core = app.core;
    if (!core) return;
    busy = true;
    error = '';
    try {
      let next = rules ?? [];
      for (const c of changes) {
        const part = normalizePart(withKind(partOf(c), kind, on(c)), 'ai', c.channel);
        const mine = await core.setAlertRule(c.deviceId, c.channel, 'ai', part);
        next = [...next.filter((r) => r.deviceId !== c.deviceId), ...mine];
      }
      onsaved(next);
      onclose();
    } catch (e) {
      error = aiErrorText(e);
      asking = false;
      load();
    } finally {
      busy = false;
    }
  }
</script>

<Dialog open title={t('Alerts: {name}', { name: moduleLabel(module) })} {onclose}>
  <div class="ca">
    {#if !rules && !error}
      <p>{t('Loading…')}</p>
    {:else if !cameras.length}
      <p>{t('No camera has AI on. Turn it on in the Cameras tab first.')}</p>
    {:else}
      <NotifyMissing />
      <ul>
        {#each cameras as c (c.key)}
          <li>
            <label><input type="checkbox" checked={on(c)} onchange={(e) => (picked[c.key] = e.currentTarget.checked)} /><span><b>{c.name}</b><small>{c.device}</small></span></label>
            <button class="vn-btn vn-btn--ghost vn-btn--sm" disabled={!!changes.length} title={changes.length ? t('Save your choices first.') : t('Zones, hours and the pause between alerts')}
              onclick={() => (details = { deviceId: c.deviceId, channel: c.channel })}>{t('Details')}</button>
          </li>
        {/each}
      </ul>
    {/if}
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={onclose}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={!changes.length} onclick={() => (asking = true)}>{t('Save')}</button>
  {/snippet}
</Dialog>

<Dialog open={asking} size="sm" title={t('Save these alerts?')} onclose={() => (asking = false)}>
  <ul>
    {#each changes as c (c.key)}<li>{on(c) ? t('{name}: alerts on', { name: c.name }) : t('{name}: no more alerts', { name: c.name })}</li>{/each}
  </ul>
  <p>{t('Alerts go to every notification channel that is on.')}</p>
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (asking = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void save()}>{t('Save')}</button>
  {/snippet}
</Dialog>

{#if details}
  <AlertRuleDialog open deviceId={details.deviceId} channel={details.channel} scope="ai" onclose={() => (details = null)} onsaved={load} />
{/if}

<style>
  .ca { display: flex; flex-direction: column; gap: var(--space-3); font-size: 13px; }
  .ca p { margin: 0; }
  .ca ul { list-style: none; margin: 0; padding: 0; }
  .ca li { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); padding: 6px 0; border-bottom: 1px solid var(--line-100); }
  .ca label { display: flex; align-items: center; gap: var(--space-2); }
  .ca label span { display: flex; flex-direction: column; }
  .ca small { color: var(--ink-muted); }
</style>
