<script lang="ts">
  // The camera report (diag.report): the whole text is shown before it is
  // copied, with room for what only the technician knows. The core builds and
  // scrubs it; the notes go through it too.
  import { untrack } from 'svelte';
  import Dialog from './Dialog.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { updates } from '../lib/updates.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { copyText } from '../lib/clipboard.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import ClipboardCopy from '@lucide/svelte/icons/clipboard-copy';

  let reportId = $state('');
  let text = $state('');
  let labelModel = $state('');
  let symptom = $state('');
  let error = $state('');
  /** The text shown does not hold the latest notes yet. */
  let stale = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let asked = 0; // only the answer to the latest question counts

  const deviceName = $derived(app.reportTarget?.deviceId ? app.device(app.reportTarget.deviceId)?.name : undefined);

  async function load() {
    const n = ++asked;
    error = '';
    const notes = { labelModel, symptom };
    try {
      const r = await app.core!.diagReport({ ...(reportId ? { reportId } : { deviceId: app.reportTarget?.deviceId }), ...notes, appVersion: updates.appVersion });
      if (n !== asked) return;
      reportId = r.reportId;
      text = r.text;
      stale = false;
      // Typed while the device was being asked.
      if (notes.labelModel !== labelModel || notes.symptom !== symptom) onNotes();
    } catch (e) {
      if (n === asked) error = errorText(e);
    }
  }

  $effect(() => {
    if (!app.reportTarget) return;
    untrack(() => {
      clearTimeout(timer);
      reportId = text = labelModel = symptom = '';
      stale = false;
      void load();
    });
  });

  function onNotes() {
    if (!reportId) return; // still asking: the answer is followed by these notes
    stale = true;
    clearTimeout(timer);
    timer = setTimeout(() => void load(), 300);
  }

  async function copy() {
    await copyText(text);
    toast(t('Report copied. Send it to the VNVR team by Zalo or email.'));
  }

  function close() {
    asked++;
    clearTimeout(timer);
    app.reportTarget = null;
  }
</script>

<Dialog open={!!app.reportTarget} size="lg" title={deviceName ? t('Report for {name}', { name: deviceName }) : t('Report for the device that was not added')} onclose={close}>
  <p>{t('This report helps the VNVR team make this model work. It holds no password, user name, serial number, address or camera name. Read it, copy it, then send it by Zalo or email.')}</p>
  <div class="app-report__notes">
    <div class="vn-field">
      <label for="report-model">{t('Model on the label')}</label>
      <input id="report-model" class="vn-input" placeholder={t('Optional')} maxlength="100" bind:value={labelModel} oninput={onNotes} autocomplete="off" spellcheck="false" />
    </div>
    <div class="vn-field">
      <label for="report-symptom">{t('Error details')}</label>
      <input id="report-symptom" class="vn-input" placeholder={t('Optional: what goes wrong')} maxlength="1000" bind:value={symptom} oninput={onNotes} autocomplete="off" />
    </div>
  </div>
  {#if error}
    <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>
  {:else if text}
    <textarea class="app-report" readonly rows="16" aria-label={t('Report text')} value={text}></textarea>
  {:else}
    <p class="app-report__wait" role="status"><LoaderCircle class="app-spin" />{app.reportTarget?.deviceId ? t('Asking the device again to fill in the report. This can take a minute.') : t('Loading…')}</p>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={close}>{t('Close')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={!text || stale || !!error} onclick={copy}><ClipboardCopy />{t('Copy report')}</button>
  {/snippet}
</Dialog>

<style>
  .app-report { font-family: var(--font-mono); font-size: 12px; line-height: 17px; width: 100%; box-sizing: border-box; resize: vertical; padding: var(--space-3); border-radius: var(--radius-md); border: 1px solid var(--line-200); background: var(--bg-100); color: var(--ink); white-space: pre-wrap; overflow-wrap: anywhere; }
  /* The symptom takes all the width the model leaves. */
  .app-report__notes { display: grid; grid-template-columns: minmax(0, 260px) minmax(0, 1fr); gap: var(--space-3); margin-bottom: var(--space-3); }
  @media (max-width: 640px) { .app-report__notes { grid-template-columns: minmax(0, 1fr); } }
  .app-report__wait { display: flex; align-items: center; gap: var(--space-2); color: var(--ink-muted); }
</style>
