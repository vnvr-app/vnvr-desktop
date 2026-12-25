<script lang="ts">
  // Models & plugins: the built-in model, model packs and HTTP plugins. One is
  // in use for the whole computer (per-channel choice comes later).
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText, detectorKindLabel } from '../lib/ai-text.ts';
  import { classLabel } from '../lib/event-labels.ts';
  import { formatBytes } from '../lib/ai.ts';
  import type { AIDetector, AIStatus } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import AIAddPackDialog from './AIAddPackDialog.svelte';
  import AIAddPluginDialog from './AIAddPluginDialog.svelte';
  import Boxes from '@lucide/svelte/icons/boxes';
  import Cpu from '@lucide/svelte/icons/cpu';
  import Package from '@lucide/svelte/icons/package';
  import Plug from '@lucide/svelte/icons/plug';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash from '@lucide/svelte/icons/trash';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  interface Props {
    /** The detector in use (from ai.status). */
    active: string | undefined;
    /** A new status after switching detector. */
    onstatus: (s: AIStatus) => void;
  }
  let { active, onstatus }: Props = $props();

  let list = $state<AIDetector[]>([]);
  let listActive = $state('');
  let loadError = $state('');
  let busy = $state<string | null>(null);
  let actionError = $state('');
  let tests = $state<Record<string, { busy: boolean; ok?: boolean; text?: string }>>({});
  let removing = $state<AIDetector | null>(null);
  let addPack = $state(false);
  let addHttp = $state(false);

  const inUse = $derived(active ?? listActive);

  async function load() {
    if (!app.core) return;
    try {
      const r = await app.core.aiDetectors();
      list = r.detectors ?? [];
      listActive = r.active;
      loadError = '';
    } catch (e) {
      loadError = aiErrorText(e);
    }
  }

  $effect(() => {
    if (app.core) void load();
  });

  async function use(d: AIDetector) {
    if (!app.core) return;
    busy = d.id;
    actionError = '';
    try {
      onstatus(await app.core.aiSelectDetector(d.id));
      listActive = d.id;
    } catch (e) {
      actionError = aiErrorText(e);
    } finally {
      busy = null;
    }
  }

  async function test(d: AIDetector) {
    if (!app.core) return;
    tests[d.id] = { busy: true };
    try {
      const r = await app.core.aiTestDetector(d.id);
      // The sidecar's own English words: shown as they are.
      tests[d.id] = r.ok
        ? { busy: false, ok: true, text: r.ms !== undefined ? t('Works · {ms} ms per picture', { ms: Math.round(r.ms) }) : t('Works') }
        : { busy: false, ok: false, text: r.error ?? t('Did not work') };
    } catch (e) {
      tests[d.id] = { busy: false, ok: false, text: aiErrorText(e) };
    }
  }

  async function remove() {
    const d = removing;
    if (!app.core || !d) return;
    busy = d.id;
    actionError = '';
    try {
      await app.core.aiRemoveDetector(d.id);
      removing = null;
      await load();
    } catch (e) {
      actionError = aiErrorText(e);
      removing = null;
    } finally {
      busy = null;
    }
  }

  async function added(d: AIDetector, useNow: boolean) {
    addPack = false;
    addHttp = false;
    await load();
    if (useNow) await use(d);
  }

  const kindIcon = (k: AIDetector['kind']) => (k === 'builtin' ? Cpu : k === 'pack' ? Package : Plug);
  const origin = (d: AIDetector) => {
    if (d.kind === 'http') return d.url ?? '';
    return (d.source ?? '').replace(/^https?:\/\//, '');
  };
</script>

<section class="vn-section">
  <div class="vn-section__head">
    <Boxes class="vn-ico--lg" />
    <h2>{t('Models & plugins')}</h2>
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--soft" onclick={() => (addPack = true)}><Plus />{t('Add model pack')}</button>
    <button class="vn-btn vn-btn--soft" onclick={() => (addHttp = true)}><Plus />{t('Add plugin')}</button>
  </div>
  <div class="vn-card app-ai-card">
    {#if loadError}
      <div class="vn-banner vn-banner--danger" role="alert"><div>{loadError}</div></div>
    {/if}
    {#each list as d (d.id)}
      {@const Icon = kindIcon(d.kind)}
      {@const res = tests[d.id]}
      <div class="vn-row app-ai-det">
        <span class="app-ai-det__icon"><Icon /></span>
        <div class="vn-row__main">
          <div class="app-ai-det__title">
            <b>{d.name}</b>
            {#if d.version}<span class="vn-mono app-ai-muted">{d.version}</span>{/if}
            <span class="vn-badge">{detectorKindLabel(d.kind)}</span>
            {#if d.id === inUse}<span class="vn-badge vn-badge--ok"><span class="vn-badge__dot"></span>{t('In use')}</span>{/if}
          </div>
          <div class="app-ai-chips">{#each d.classes as c (c)}<span class="app-ai-chip">{classLabel(c)}</span>{/each}</div>
          <span class="app-ai-det__meta">
            {#if d.license}{t('License: {license}', { license: d.license })}{/if}
            {#if d.license && origin(d)} · {/if}
            {#if origin(d)}<span class="vn-mono" title={d.source ?? d.url}>{origin(d)}</span>{/if}
            {#if d.bytes} · {formatBytes(d.bytes)}{/if}
          </span>
          {#if d.error}<span class="app-ai-err">{t(d.error)}</span>{/if}
          {#if res && !res.busy}<span class={res.ok ? 'app-ai-ok' : 'app-ai-err'}>{res.text}</span>{/if}
        </div>
        <div class="app-ai-det__actions">
          {#if d.id !== inUse}
            <button class="vn-btn vn-btn--soft" disabled={busy !== null || !!d.error} onclick={() => void use(d)}>
              {#if busy === d.id}<LoaderCircle class="app-spin" />{/if}{t('Use')}
            </button>
          {/if}
          <button class="vn-btn vn-btn--ghost" disabled={res?.busy} onclick={() => void test(d)}>
            {#if res?.busy}<LoaderCircle class="app-spin" />{/if}{t('Test')}
          </button>
          {#if d.kind !== 'builtin'}
            <button class="vn-btn vn-btn--ghost vn-btn--icon" disabled={d.id === inUse || busy !== null} aria-label={t('Remove {name}', { name: d.name })}
              title={d.id === inUse ? t('In use: choose another detector first.') : t('Remove {name}', { name: d.name })} onclick={() => (removing = d)}><Trash /></button>
          {/if}
        </div>
      </div>
    {/each}
    {#if actionError}<div class="vn-banner vn-banner--danger" role="alert"><div>{actionError}</div></div>{/if}
    <p class="app-ai-small">{t('Add your own ONNX model as a model pack, or a detection service on your local network as a plugin. Video never leaves your network.')}</p>
  </div>
</section>

<AIAddPackDialog open={addPack} onclose={() => (addPack = false)} onadded={(d, u) => void added(d, u)} />
<AIAddPluginDialog open={addHttp} onclose={() => (addHttp = false)} onadded={(d, u) => void added(d, u)} />

<Dialog open={!!removing} size="sm" title={t('Remove {name}?', { name: removing?.name ?? '' })} onclose={() => (removing = null)}>
  <p>{removing?.kind === 'pack' ? t('The model files are deleted from VNVR. Past detections and their pictures are kept.') : t('VNVR stops using this plugin. Past detections and their pictures are kept.')}</p>
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (removing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger" disabled={busy !== null} onclick={() => void remove()}>{t('Remove')}</button>
  {/snippet}
</Dialog>
