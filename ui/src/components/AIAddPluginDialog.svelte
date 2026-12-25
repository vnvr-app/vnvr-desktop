<script lang="ts">
  // Add an HTTP detection plugin on this computer or the local network. The
  // core sends it one test picture before saving it.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { STANDARD_CLASSES, classMap, isLanUrl, type ClassRow } from '../lib/ai.ts';
  import type { AIDetector } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import Plus from '@lucide/svelte/icons/plus';
  import X from '@lucide/svelte/icons/x';

  interface Props {
    open: boolean;
    onclose: () => void;
    onadded: (d: AIDetector, use: boolean) => void;
  }
  let { open, onclose, onadded }: Props = $props();

  let name = $state('');
  let url = $state('');
  let rows = $state<ClassRow[]>([]);
  let minConfidence = $state(0.4);
  let timeoutMs = $state(2000);
  let busy = $state(false);
  let error = $state('');
  let added = $state<AIDetector | null>(null);
  let answerMs = $state<number | null>(null);
  let testError = $state('');

  $effect(() => {
    if (!open) return;
    name = '';
    url = '';
    rows = [{ label: '', cls: '' }];
    minConfidence = 0.4;
    timeoutMs = 2000;
    busy = false;
    error = '';
    added = null;
    answerMs = null;
    testError = '';
  });

  const urlBad = $derived(url.trim() !== '' && !isLanUrl(url));
  const mapped = $derived(classMap(rows));
  const confBad = $derived(!(minConfidence >= 0.05 && minConfidence <= 0.95));
  const timeoutBad = $derived(!(Number.isInteger(timeoutMs) && timeoutMs >= 200 && timeoutMs <= 10000));
  const ready = $derived(!!name.trim() && !!url.trim() && !urlBad && !mapped.bad && !confBad && !timeoutBad);

  async function save() {
    if (!app.core || !ready || !mapped.map) return;
    busy = true;
    error = '';
    try {
      const d = await app.core.aiAddHttp({ name: name.trim(), url: url.trim(), classes: mapped.map, minConfidence, timeoutMs });
      added = d;
      // The answer time, from one more test picture.
      const r = await app.core.aiTestDetector(d.id).catch(() => null);
      if (r?.ok) answerMs = r.ms ?? null;
      else if (r?.error) testError = r.error;
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog {open} title={t('Add plugin')} {onclose}>
  <p>{t('A detection service on this computer or your local network, with the common open HTTP detection API: VNVR sends a picture and gets labelled boxes back.')}</p>
  {#if added}
    <div class="app-ai-result" role="status">
      <CircleCheck />
      <div>
        <b>{added.name}</b>
        <span class="app-ai-result__meta">
          {#if answerMs !== null}{t('Answered the test picture in {ms} ms.', { ms: answerMs })}{:else}{t('Added.')}{/if}
        </span>
        <div class="app-ai-chips">{#each added.classes as c (c)}<span class="app-ai-chip">{classLabel(c)}</span>{/each}</div>
      </div>
    </div>
    {#if testError}<div class="vn-banner vn-banner--warn" role="alert"><div><b>{t('Added, but a test picture failed:')}</b> <span class="vn-mono">{testError}</span></div></div>{/if}
  {:else}
    <div class="app-ai-form">
      <div class="vn-field">
        <label for="ai-http-name">{t('Name')}</label>
        <input id="ai-http-name" class="vn-input" bind:value={name} maxlength="64" placeholder={t('GPU computer')} disabled={busy} />
      </div>
      <div class="vn-field" class:vn-field--error={urlBad}>
        <label for="ai-http-url">{t('Address')}</label>
        <input id="ai-http-url" class="vn-input vn-input--mono" bind:value={url} spellcheck="false" autocomplete="off" placeholder="http://192.168.1.50:32168/v1/vision/detection" disabled={busy} />
        {#if urlBad}<span class="vn-field__help">{t('Use an address on this computer or your local network. VNVR never sends video to the internet.')}</span>{/if}
      </div>
    </div>

    <div class="vn-field">
      <span class="app-ai-label">{t('Labels')}</span>
      <span class="vn-field__help">{t('Map the labels the plugin returns to VNVR classes. Labels not listed are ignored. Leave empty to use the standard labels (person, car…).')}</span>
      <datalist id="ai-class-list">{#each STANDARD_CLASSES as c (c)}<option value={c}>{classLabel(c)}</option>{/each}</datalist>
      <div class="app-ai-map">
        {#each rows as row, i (i)}
          {@const badRow = mapped.bad?.row === i}
          <input class="vn-input vn-input--mono" class:app-ai-bad={badRow && mapped.bad?.field === 'label'} bind:value={row.label} placeholder={t('Plugin label')} aria-label={t('Plugin label')} disabled={busy} />
          <span class="app-ai-map__arrow">→</span>
          <input class="vn-input vn-input--mono" class:app-ai-bad={badRow && mapped.bad?.field === 'class'} bind:value={row.cls} list="ai-class-list" placeholder={t('Class')} aria-label={t('Class')} disabled={busy} />
          <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Remove')} title={t('Remove')} disabled={busy} onclick={() => (rows = rows.filter((_, j) => j !== i))}><X /></button>
        {/each}
      </div>
      {#if mapped.bad}
        <span class="app-ai-err">{mapped.bad.field === 'label' ? t('Each label needs a name and can be listed once.') : t('A class is lower case: letters, digits, - and _, up to 32 characters.')}</span>
      {/if}
      <div><button class="vn-btn vn-btn--soft" disabled={busy} onclick={() => (rows = [...rows, { label: '', cls: '' }])}><Plus />{t('Add label')}</button></div>
    </div>

    <div class="app-ai-form">
      <div class="vn-field" class:vn-field--error={confBad}>
        <label for="ai-http-conf">{t('Minimum confidence')}</label>
        <input id="ai-http-conf" class="vn-input" type="number" min="0.05" max="0.95" step="0.05" bind:value={minConfidence} disabled={busy} />
        <span class="vn-field__help">{t('From 0.05 to 0.95. Higher means fewer but surer detections.')}</span>
      </div>
      <div class="vn-field" class:vn-field--error={timeoutBad}>
        <label for="ai-http-timeout">{t('Timeout (ms)')}</label>
        <input id="ai-http-timeout" class="vn-input" type="number" min="200" max="10000" step="100" bind:value={timeoutMs} disabled={busy} />
        <span class="vn-field__help">{t('From 200 to 10000 ms per picture.')}</span>
      </div>
    </div>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {/if}
  {#snippet footer()}
    {#if added}
      <button class="vn-btn" onclick={() => onadded(added!, false)}>{t('Done')}</button>
      <button class="vn-btn vn-btn--primary" onclick={() => onadded(added!, true)}>{t('Use now')}</button>
    {:else}
      <button class="vn-btn" onclick={onclose}>{t('Cancel')}</button>
      <button class="vn-btn vn-btn--primary" disabled={busy || !ready} onclick={() => void save()}>
        {#if busy}<LoaderCircle class="app-spin" />{t('Testing…')}{:else}{t('Test and add')}{/if}
      </button>
    {/if}
  {/snippet}
</Dialog>
