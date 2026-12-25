<script lang="ts">
  // Signal at places of a site: stand there with the computer on the site's
  // Wi-Fi and time a camera or the router. Saved with the project.
  import { app } from '../../../lib/app.svelte.ts';
  import { t, currentLanguage } from '../../../lib/i18n.svelte.ts';
  import { dayLabel, clockLabel } from '../../../lib/dates.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { signal, type SurveyRow } from '../../../lib/installer-shared/diag/survey.ts';
  import type { Doc } from '../../../lib/installer-shared/records/types.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { failText } from './text.ts';
  import Trash2 from '@lucide/svelte/icons/trash-2';

  let { projectId }: { projectId: string } = $props();

  let docId = $state<string>();
  let rows = $state<SurveyRow[] | null>(null);
  let place = $state('');
  let host = $state('');
  let busy = $state(false);
  let removing = $state<number | null>(null);

  $effect(() => {
    const id = projectId;
    rows = null;
    docId = undefined;
    host = site.data.devices.find((d) => d.projectId === id && d.host)?.host ?? '';
    void app.core!
      .site<{ documents: Doc<{ rows: SurveyRow[] }>[] }>('doc.list', { projectId: id })
      .then((r) => {
        if (id !== projectId) return;
        const d = r.documents.find((x) => x.kind === 'survey');
        docId = d?.id;
        rows = d?.data.rows ?? [];
      })
      .catch((e) => toast(failText(e), { kind: 'danger' }));
  });

  async function keep(next: SurveyRow[]) {
    const d = await app.core!.site<Doc>('doc.save', { id: docId, projectId, kind: 'survey', data: { rows: $state.snapshot(next) } });
    docId = d.id;
    rows = next;
  }

  async function measure(e: SubmitEvent) {
    e.preventDefault();
    if (busy || rows === null || !place.trim() || !host.trim()) return;
    busy = true;
    try {
      const r = await app.core!.site<{ sent: number; received: number; ms?: number }>('field.ping', { host: host.trim() });
      await keep([...rows, { place: place.trim(), host: host.trim(), sent: r.sent, received: r.received, ms: r.ms, at: Date.now() }]);
      place = '';
    } catch (e) {
      toast(failText(e), { kind: 'danger' });
    } finally {
      busy = false;
    }
  }

  async function remove(i: number) {
    removing = null;
    try {
      await keep(rows!.filter((_, n) => n !== i));
    } catch (e) {
      toast(failText(e), { kind: 'danger' });
    }
  }

  const GRADE = {
    good: ['vn-badge--ok', () => t('Good')],
    fair: ['vn-badge--warn', () => t('Fair')],
    weak: ['vn-badge--danger', () => t('Weak')],
  } as const;
  const when = (at: number) => `${dayLabel(at, currentLanguage())} ${clockLabel(at, currentLanguage())}`;
</script>

<div class="vn-col">
  <p class="app-inspector__note">{t('Carry the computer to each place on the site’s Wi-Fi and measure there. It times the answers; it does not read Wi-Fi signal strength.')}</p>
  <form class="vn-col" onsubmit={measure} novalidate>
    <div class="vn-field">
      <label for="survey-place">{t('Place')}</label>
      <input id="survey-place" class="vn-input" placeholder={t('For example: front gate')} bind:value={place} maxlength="60" />
    </div>
    <div class="vn-field">
      <label for="survey-host">{t('Address to reach')}</label>
      <input id="survey-host" class="vn-input vn-input--mono" placeholder="192.168.1.1" bind:value={host} autocomplete="off" spellcheck="false" />
    </div>
    <div class="app-actions"><button type="submit" class="vn-btn vn-btn--primary" disabled={busy || rows === null || !place.trim() || !host.trim()}>{busy ? t('Measuring…') : t('Measure and save')}</button></div>
  </form>
  {#if rows?.length === 0}<p class="app-inspector__note">{t('No measurements yet.')}</p>{/if}
  <div>
    {#each rows ?? [] as r, i (r.at)}
      {@const [badge, word] = GRADE[signal(r)]}
      <div class="vn-row">
        <div class="vn-row__main">
          <b>{r.place}</b>
          <span>{r.received ? t('{received} of {sent} answers, {ms} ms', { received: r.received, sent: r.sent, ms: r.ms ?? 1 }) : t('No answer')} · {when(r.at)}</span>
        </div>
        <span class="vn-badge {badge}">{word()}</span>
        {#if removing === i}
          <button class="vn-btn vn-btn--danger" onclick={() => remove(i)}>{t('Delete')}</button>
          <button class="vn-btn vn-btn--ghost" onclick={() => (removing = null)}>{t('Cancel')}</button>
        {:else}
          <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Delete')} onclick={() => (removing = i)}><Trash2 /></button>
        {/if}
      </div>
    {/each}
  </div>
</div>
