<script lang="ts">
  // Security of one device: what the last check found,
  // "Check again", and the optional fixes. A fix changes the device only after
  // a click and a confirmation that says what stops working.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { actionCopy, bySeverity, findingCopy, openFindings, severityBadge, severityLabel } from '../lib/security.ts';
  import { openAdvisory } from '../core/tauri.ts';
  import type { Device, SecurityAction, SecurityFinding } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let { device }: { device: Device } = $props();

  const report = $derived(app.security[device.id]);
  const checking = $derived(!!app.securityChecking[device.id] || !!app.securityChecking['*']);
  const open = $derived(openFindings(report).sort(bySeverity));
  const kept = $derived((report?.findings ?? []).filter((f) => f.acknowledged));
  let error = $state('');
  let busy = $state(false);
  let showKept = $state(false);
  let confirm = $state<{ action: SecurityAction; finding: SecurityFinding } | null>(null);

  // The first time a device is shown, check it (read-only on the device).
  let asked = new Set<string>();
  $effect(() => {
    const id = device.id;
    if (!app.core || device.remote || report || asked.has(id)) return;
    asked.add(id);
    void check();
  });
  $effect(() => {
    void device.id;
    error = '';
    showKept = false;
  });

  async function check() {
    error = '';
    try {
      await app.checkSecurity(device.id);
    } catch (e) {
      error = errorText(e);
    }
  }

  async function ack(f: SecurityFinding, on: boolean) {
    if (!app.core) return;
    busy = true;
    error = '';
    try {
      app.security[device.id] = await app.core.securityAck(device.id, f.id, on);
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  async function applyFix() {
    if (!app.core || !confirm) return;
    busy = true;
    error = '';
    try {
      app.security[device.id] = await app.core.securityFix(device.id, confirm.action);
      confirm = null;
    } catch (e) {
      error = errorText(e);
    } finally {
      busy = false;
    }
  }

  const when = (iso: string) =>
    new Intl.DateTimeFormat(currentLanguage(), { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso));
  const dialogCopy = $derived(confirm ? actionCopy(confirm.action, confirm.finding.params?.service) : null);
</script>

<section class="vn-section">
  <div class="vn-section__head"><ShieldCheck class="vn-ico--lg" /><h2>{t('Security')}</h2></div>
  <div class="vn-card">
    <div class="app-sec__status">
      {#if !report}
        <span class="app-inspector__note">{checking ? t('Checking…') : t('Not checked yet.')}</span>
      {:else if open.length === 0}
        <span class="vn-badge vn-badge--ok"><ShieldCheck class="app-sec__badge-ico" />{t('No findings')}</span>
      {:else}
        <span class="app-sec__count">{t('{count, plural, one {# finding} other {# findings}}', { count: open.length })}</span>
      {/if}
      <span class="app-spacer"></span>
      <button class="vn-btn vn-btn--soft" disabled={checking} onclick={check}>
        {#if checking}<LoaderCircle class="app-spin" />{:else}<RefreshCw />{/if}{t('Check again')}
      </button>
    </div>
    {#if report}
      <p class="app-inspector__note">{t('Last checked {time}', { time: when(report.checkedAt) })}</p>
    {/if}
    {#if report?.error}
      <div class="vn-banner vn-banner--warn" role="status"><div><b>{t('The last check could not reach the device.')}</b> {t(report.error)}</div></div>
    {/if}

    {#if open.length}
      <ul class="app-sec__list">
        {#each open as f (f.id)}
          {@const c = findingCopy(f)}
          <li class="app-sec__item">
            <div class="app-sec__head">
              <span class="vn-badge {severityBadge(f.severity)}">{severityLabel(f.severity)}</span>
              <b>{c.title}</b>
            </div>
            <p class="app-sec__text">{c.detail}</p>
            <p class="app-sec__text app-sec__fix">{c.fix}</p>
            {#if f.links?.length}
              <div class="app-sec__links">
                {#each f.links as l (l.url)}
                  <button class="app-link" onclick={() => void openAdvisory(l.url)}><ExternalLink class="app-sec__link-ico" />{l.label}</button>
                {/each}
                {#if f.params?.kev === 'true'}<span class="app-inspector__note">{t('Known to be exploited in attacks.')}</span>{/if}
              </div>
            {/if}
            <div class="app-actions">
              {#if f.action}
                <button class="vn-btn" disabled={busy || checking} onclick={() => (confirm = { action: f.action!, finding: f })}>{actionCopy(f.action, f.params?.service).button}</button>
              {/if}
              <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={() => void ack(f, true)} title={t('Stop counting this until it changes')}>{t('Keep as is')}</button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}

    {#if kept.length}
      <button class="app-link app-sec__kept-toggle" aria-expanded={showKept} onclick={() => (showKept = !showKept)}>
        {t('{count, plural, one {# finding kept as is} other {# findings kept as is}}', { count: kept.length })}
      </button>
      {#if showKept}
        <ul class="app-sec__list">
          {#each kept as f (f.id)}
            <li class="app-sec__item app-sec__item--kept">
              <div class="app-sec__head"><span class="vn-badge">{severityLabel(f.severity)}</span><b>{findingCopy(f).title}</b></div>
              <div class="app-actions"><button class="vn-btn vn-btn--ghost" disabled={busy} onclick={() => void ack(f, false)}>{t('Show again')}</button></div>
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  </div>
</section>

<Dialog open={confirm !== null} title={dialogCopy?.title ?? ''} size="sm" onclose={() => (confirm = null)}>
  {#if dialogCopy}
    <p>{dialogCopy.body}</p>
    <div class="vn-banner vn-banner--warn"><div><b>{t('What stops working:')}</b> {dialogCopy.stops}</div></div>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (confirm = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={applyFix}>
      {#if busy}<LoaderCircle class="app-spin" />{/if}{dialogCopy?.confirm ?? ''}
    </button>
  {/snippet}
</Dialog>
