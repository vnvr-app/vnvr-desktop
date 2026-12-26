<script lang="ts">
  // Settings > Audit log: who did what and when, with filters, the hash chain
  // check, CSV export and how long entries are kept.
  import { revealLabel } from '../lib/reveal.ts';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { AUDIT_GROUPS, AUDIT_RANGES, AUDIT_RETENTION, actorLabel, auditKindLabel, detailText, groupLabel, sinceDays, type AuditGroup } from '../lib/audit.ts';
  import { revealPath, SettingKey, type AuditEntry, type AuditQuery, type AuditVerify } from '../core/index.ts';
  import ScrollText from '@lucide/svelte/icons/scroll-text';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import Download from '@lucide/svelte/icons/download';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import CircleCheck from '@lucide/svelte/icons/circle-check';

  let entries = $state<AuditEntry[]>([]);
  let next = $state<number | undefined>(undefined);
  let unavailable = $state(false);
  let loading = $state(false);
  let error = $state('');
  let days = $state(30);
  let group = $state<AuditGroup | ''>('');
  let actor = $state('');
  let verify = $state<AuditVerify | null>(null);
  let verifying = $state(false);
  let exporting = $state(false);
  let retention = $state(365);

  const query = (): AuditQuery => ({
    from: sinceDays(days),
    kinds: group ? [group] : undefined,
    actor: actor || undefined,
  });

  // Paired devices seen in the loaded entries, for the "who" filter.
  let remoteActors = $state<Array<{ id: string; name: string }>>([]);
  function noteActors(list: AuditEntry[]) {
    for (const e of list)
      if (e.actor.kind === 'remote' && e.actor.id && !remoteActors.some((a) => a.id === e.actor.id))
        remoteActors = [...remoteActors, { id: e.actor.id, name: e.actor.name || e.actor.id }];
  }

  async function load(more = false) {
    if (!app.core) return;
    loading = true;
    error = '';
    try {
      const r = await app.core.auditList({ ...query(), limit: 100, ...(more && next ? { before: next } : {}) });
      entries = more ? [...entries, ...r.entries] : r.entries;
      next = r.next;
      noteActors(r.entries);
      unavailable = false;
    } catch (e) {
      if (!more && !entries.length) unavailable = true;
      else error = errorText(e);
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    void days;
    void group;
    void actor;
    void load();
  });

  $effect(() => {
    if (!app.core) return;
    let gone = false;
    void app.core.getSetting(SettingKey.auditRetentionDays).then((v) => {
      if (!gone && v && Number(v) > 0) retention = Number(v);
    }).catch(() => undefined);
    // New entries appear at the top when they match the filters.
    const off = app.core.onAudit((e) => {
      const q = query();
      if (q.kinds && !q.kinds.some((k) => e.kind === k || e.kind.startsWith(`${k}.`))) return;
      if (q.actor && (q.actor === 'local' || q.actor === 'system' ? e.actor.kind !== q.actor : e.actor.id !== q.actor)) return;
      if (entries.some((x) => x.id === e.id)) return;
      entries = [e, ...entries];
      noteActors([e]);
    });
    return () => { gone = true; off(); };
  });

  async function check() {
    verifying = true;
    try {
      verify = await app.core!.auditVerify();
    } catch (e) {
      toast(errorText(e), { kind: 'danger' });
    } finally {
      verifying = false;
    }
  }

  async function exportCsv() {
    exporting = true;
    try {
      const r = await app.core!.auditExport(query());
      const name = r.path.split(/[\\/]/).pop() ?? r.path;
      toast(t('Audit log saved: {name} ({count, plural, one {# entry} other {# entries}})', { name, count: r.count }), {
        action: { label: revealLabel(), run: () => void revealPath(r.path).catch(() => undefined) },
      });
    } catch (e) {
      toast(errorText(e), { kind: 'danger' });
    } finally {
      exporting = false;
    }
  }

  async function setRetention(v: number) {
    const was = retention;
    retention = v;
    try {
      await app.core!.setSetting(SettingKey.auditRetentionDays, String(v));
    } catch (e) {
      retention = was;
      toast(errorText(e), { kind: 'danger' });
    }
  }

  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { dateStyle: 'short', timeStyle: 'medium' }));
  const rangeLabel = (d: number) => (d === 1 ? t('Last 24 hours') : d === 0 ? t('All') : t('Last {count} days', { count: d }));
  const keepLabel = (d: number) => (d % 365 === 0 ? t('{count, plural, one {# year} other {# years}}', { count: d / 365 }) : t('{count, plural, one {# day} other {# days}}', { count: d }));
  const problemText = (v: AuditVerify) =>
    v.problem === 'edited'
      ? t('Entry {id} was changed after it was written.', { id: v.badId ?? '' })
      : v.problem === 'missing'
        ? t('Entries are missing before entry {id}.', { id: v.badId ?? '' })
        : v.problem === 'truncated'
          ? t('The newest entries were deleted.')
          : t('The oldest entries were deleted outside VNVR.');
</script>

<section class="vn-section">
  <div class="vn-section__head"><ScrollText class="vn-ico--lg" /><h2>{t('Audit log')}</h2></div>
  <div class="vn-card">
    {#if unavailable}
      <p class="app-settings__note">{t('The audit log is not available with this VNVR service.')}</p>
    {:else}
      <p class="app-settings__note" style:margin-top="0">
        {t('Who did what on this computer and from paired devices: devices, recording, remote access, exports. Passwords are never written here.')}
      </p>
      <div class="app-audit__filters">
        <div class="vn-field">
          <label for="audit-range">{t('Time')}</label>
          <select id="audit-range" class="vn-input" bind:value={days}>
            {#each AUDIT_RANGES as d (d)}<option value={d}>{rangeLabel(d)}</option>{/each}
          </select>
        </div>
        <div class="vn-field">
          <label for="audit-kind">{t('What')}</label>
          <select id="audit-kind" class="vn-input" bind:value={group}>
            <option value="">{t('Everything')}</option>
            {#each AUDIT_GROUPS as g (g)}<option value={g}>{groupLabel(g)}</option>{/each}
          </select>
        </div>
        <div class="vn-field">
          <label for="audit-actor">{t('Who')}</label>
          <select id="audit-actor" class="vn-input" bind:value={actor}>
            <option value="">{t('Everyone')}</option>
            <option value="local">{t('This computer')}</option>
            <option value="system">{t('VNVR service')}</option>
            {#each remoteActors as a (a.id)}<option value={a.id}>{a.name}</option>{/each}
          </select>
        </div>
        <span class="app-spacer"></span>
        <button class="vn-btn" disabled={verifying} onclick={check}><ShieldCheck />{t('Check integrity')}</button>
        <button class="vn-btn" disabled={exporting} onclick={exportCsv}><Download />{t('Export CSV')}</button>
      </div>

      {#if verify}
        {#if verify.ok}
          <div class="vn-banner" role="status"><CircleCheck /><div><b>{t('The log is intact.')}</b> {t('{count, plural, one {# entry was checked.} other {# entries were checked.}}', { count: verify.checked })}</div></div>
        {:else}
          <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div><b>{problemText(verify)}</b> {t('Export the log now and keep the file; then check who has access to this computer.')}</div></div>
        {/if}
      {/if}
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}

      {#if entries.length}
        <div class="app-audit__list" role="list">
          {#each entries as e (e.id)}
            <div class="vn-row app-audit__row" role="listitem">
              <span class="vn-mono app-audit__time">{timeFmt.format(new Date(e.time))}</span>
              <div class="vn-row__main">
                <b>{auditKindLabel(e.kind)}{e.target ? ` · ${e.target}` : ''}</b>
                {#if detailText(e)}<span class="vn-mono app-audit__detail">{detailText(e)}</span>{/if}
              </div>
              <span class="vn-badge" class:vn-badge--brand={e.actor.kind === 'remote'}>{actorLabel(e.actor)}</span>
            </div>
          {/each}
        </div>
        {#if next}
          <div class="app-actions"><button class="vn-btn vn-btn--ghost" disabled={loading} onclick={() => load(true)}>{t('Show older entries')}</button></div>
        {/if}
      {:else if !loading}
        <p class="app-settings__note">{t('Nothing matches these filters.')}</p>
      {/if}

      <div class="app-setting">
        <label class="app-setting__label" for="audit-keep"><b>{t('Keep entries')}</b><span>{t('Older entries are deleted once a day; the check still works after that.')}</span></label>
        <select id="audit-keep" class="vn-input" value={retention} onchange={(e) => void setRetention(Number(e.currentTarget.value))}>
          {#each AUDIT_RETENTION as d (d)}<option value={d}>{keepLabel(d)}</option>{/each}
        </select>
      </div>
    {/if}
  </div>
</section>

<style>
  .app-audit__filters {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--space-3);
    margin-bottom: var(--space-4);
  }
  .app-audit__filters .vn-field {
    min-width: 160px;
  }
  .app-audit__list {
    max-height: 480px;
    overflow: auto;
  }
  .app-audit__time {
    flex: none;
    width: 150px;
    color: var(--ink-muted);
    font-size: 13px;
  }
  .app-audit__detail {
    font-size: 12px;
    overflow-wrap: anywhere;
  }
</style>
