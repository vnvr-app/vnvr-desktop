<script lang="ts">
  // The switches of one tab's kinds of monitoring. They apply to every
  // camera; the cameras keep running and keep their settings.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { moduleHint, moduleLabel, moduleRisk } from '../lib/modules.ts';
  import type { AIModule, AIStatus } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import VisitAlertsDialog from './VisitAlertsDialog.svelte';
  import CameraAlertsDialog from './CameraAlertsDialog.svelte';
  import { alertsKind, partFor } from '../lib/alert-rules.ts';
  import type { EventKind, StoredAlertRule, VisitAlerts } from '../core/index.ts';
  import BellRing from '@lucide/svelte/icons/bell-ring';
  import Bell from '@lucide/svelte/icons/bell';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  interface Props {
    modules: AIModule[];
    status: AIStatus;
    onstatus: (s: AIStatus) => void;
  }
  let { modules, status, onstatus }: Props = $props();

  let asking = $state<AIModule | null>(null);
  let busy = $state(false);
  let error = $state('');
  const isOn = (m: AIModule) => !status.off?.includes(m);

  // ---- what happens on a finding ----
  const KINDS: Partial<Record<AIModule, EventKind>> = { rules: 'violation', vehicle: 'vehicle', person: 'person' };
  let rules = $state.raw<StoredAlertRule[]>([]);
  let visitAlerts = $state.raw<VisitAlerts | null>(null);
  let alerting = $state<AIModule | null>(null);
  app.core?.alertRules().then((r) => (rules = r), () => {});
  app.core?.visitAlerts?.().then((a) => (visitAlerts = a), () => {});

  /** Whether something is told when this kind finds something. */
  function tells(m: AIModule): boolean {
    if (m === 'visits') return !!visitAlerts && (visitAlerts.in || visitAlerts.out || visitAlerts.unknown || visitAlerts.overstay) && (visitAlerts.notice || visitAlerts.message);
    const kind = KINDS[m];
    return !!kind && status.channels.some((c) => c.enabled && alertsKind(partFor(rules, c.deviceId, c.channel, 'ai').part, kind));
  }

  async function set(m: AIModule, on: boolean) {
    if (!app.core) return;
    busy = true;
    error = '';
    try {
      onstatus(await app.core.aiSetModule(m, on));
      asking = null;
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="ms">
  <ul>
    {#each modules as m (m)}
      <li class="vn-card">
        <label class="vn-switch">
          <input type="checkbox" aria-label={moduleLabel(m)} checked={isOn(m)} disabled={busy}
            onchange={(e) => {
              // Off asks first; the switch moves only once it is done.
              if (e.currentTarget.checked) void set(m, true);
              else {
                e.currentTarget.checked = true;
                error = '';
                asking = m;
              }
            }} />
          <span class="vn-switch__track"></span>
        </label>
        <div class="ms-body">
          <span class="ms-text"><b>{moduleLabel(m)}</b><span>{moduleHint(m)}</span></span>
          {#if m === 'visits' || KINDS[m]}
            <button class="vn-btn vn-btn--sm {tells(m) ? 'vn-btn--soft' : 'vn-btn--ghost'} ms-alert" disabled={!isOn(m)} onclick={() => (alerting = m)}>
              {#if tells(m)}<BellRing />{t('Alerts on')}{:else}<Bell />{t('Set alerts')}{/if}
            </button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
  {#if error && !asking}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
</section>

{#if alerting === 'visits'}
  <VisitAlertsDialog onclose={() => (alerting = null)} onsaved={(a) => (visitAlerts = a)} />
{:else if alerting && KINDS[alerting]}
  <CameraAlertsDialog module={alerting} kind={KINDS[alerting]!} {status} onclose={() => (alerting = null)} onsaved={(r) => (rules = r)} />
{/if}

<Dialog open={!!asking} size="sm" title={asking ? t('Stop monitoring: {name}?', { name: moduleLabel(asking) }) : ''} onclose={() => (asking = null)}>
  {#if asking}
    <p>{moduleRisk(asking)}</p>
    <p>{t('Cameras that nothing else needs stop being analysed, so no AI search data is collected from them either.')}</p>
    <p>{t('This applies to every camera. What happens while it is off cannot be recovered later. What was recorded before is kept and hidden from the overview. The change is written to the audit log.')}</p>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {/if}
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (asking = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => asking && void set(asking, false)}>
      {#if busy}<LoaderCircle class="app-spin" />{/if}{t('Turn off')}
    </button>
  {/snippet}
</Dialog>

<style>
  .ms { display: flex; flex-direction: column; gap: var(--space-2); }
  .ms ul { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(min(260px, 100%), 1fr)); gap: var(--space-3); }
  .ms li { display: flex; flex-direction: row; align-items: flex-start; gap: var(--space-3); padding: var(--space-3); }
  .ms-body { display: flex; flex-direction: column; align-items: flex-start; gap: var(--space-2); flex: 1; min-width: 0; }
  .ms-text { display: flex; flex-direction: column; font-size: 13px; }
  .ms-text span { color: var(--ink-muted); font-size: 12px; }
  .ms-alert { margin-left: calc(-1 * var(--space-2)); }
</style>
