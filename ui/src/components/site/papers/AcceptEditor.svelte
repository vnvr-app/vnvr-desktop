<script lang="ts">
  // A new handover and acceptance record: what was checked, both signatures.
  import { t } from '../../../lib/i18n.svelte.ts';
  import { errorText } from '../../../lib/errors.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { site } from '../../../lib/site/store.svelte.ts';
  import { mine, paperText, stateOf, type Draft } from '../../../lib/site/papers.svelte.ts';
  import { cleanPlan } from '../../../lib/site/papers.ts';
  import { acceptanceHtml, planHtml } from '../../../lib/installer-shared/papers/html.ts';
  import { paperDevices, type Acceptance } from '../../../lib/installer-shared/papers/model.ts';
  import type { Doc, Project } from '../../../lib/installer-shared/records/types.ts';
  import Editor from './Editor.svelte';
  import PaperActions from './PaperActions.svelte';
  import Checklist from './Checklist.svelte';
  import Installer from './Installer.svelte';
  import SignaturePad from './SignaturePad.svelte';
  import Confirm, { type Ask } from './Confirm.svelte';

  let { draft = $bindable(), project, onclose, onsaved }: { draft: Draft; project: Project; onclose: () => void; onsaved: (id: string) => Promise<void> } = $props();
  let ask = $state<Ask | null>(null);

  const customer = $derived(site.data.customers.find((c) => c.id === project.customerId));
  const own = $derived(site.data.devices.filter((d) => d.projectId === project.id && !d.mine));
  const plan = $derived(cleanPlan(project.plan));
  const hasPlan = $derived(!!plan && !!planHtml(plan, [], paperText()));
  const installerSign = $derived(draft.installerSign ?? mine.sign);
  const isNew = $derived(draft.installerSign !== null && draft.installerSign.join() !== mine.sign.join());
  const signed = $derived(draft.items.length > 0 && !!draft.name.trim() && draft.customerSign.length > 0 && installerSign.length > 0);

  const paper = (): Acceptance => ({
    installer: { name: draft.name.trim(), phone: draft.phone.trim() || undefined, address: draft.address.trim() || undefined },
    customer: { name: customer?.name ?? '', phone: customer?.phone },
    project: { name: project.name, address: project.address || customer?.address },
    devices: paperDevices(own),
    items: draft.items.map((i) => ({ label: i.label, ok: i.ok })),
    note: draft.note.trim(),
    warrantyMonths: project.warrantyMonths,
    customerSign: [...draft.customerSign],
    installerSign: [...installerSign],
    plan: draft.withPlan && hasPlan ? plan : undefined,
    at: draft.at,
  });
  const html = $derived(acceptanceHtml(paper(), paperText()));

  async function write() {
    const d = await site.call<Doc>('doc.save', { projectId: project.id, kind: 'acceptance', data: paper() });
    // Only after the record is in: a refused save must not change the settings.
    try {
      await mine.fill({ name: draft.name, phone: draft.phone, address: draft.address });
      if (isNew && draft.remember) await mine.saveSign(installerSign);
    } catch (e) {
      toast(t(errorText(e)), { kind: 'danger' });
    }
    toast(t('Saved to the project.'));
    await onsaved(d.id);
  }
  const save = () =>
    (ask = {
      title: t('Save the signed record?'),
      lines: [
        `${t('Customer')}: ${customer?.name ?? ''}`,
        `${t('Project')}: ${project.name}`,
        t('{ok} of {count} items passed', { ok: draft.items.filter((i) => i.ok).length, count: draft.items.length }),
        t('{count, plural, one {# device} other {# devices}}', { count: own.length }),
        ...(isNew && draft.remember ? [t('Your signature is saved for next time.')] : []),
      ],
      risk: t('A saved record is kept as signed and cannot be edited. To correct it, make a new one.'),
      ok: t('Save record'),
      run: write,
    });

  function back() {
    if (stateOf(draft) === draft.clean) return onclose();
    ask = { title: t('Leave without saving?'), lines: [`${t('Project')}: ${project.name}`], risk: t('The ticks and signatures on this record are lost.'), ok: t('Leave'), danger: true, run: onclose };
  }
</script>

<Editor title={t('Acceptance record')} {html} onback={back}>
  <section class="vn-card">
    <h3 class="vn-card__title">{t('Devices')}</h3>
    {#if !own.length}
      <div class="vn-banner vn-banner--warn">{t('No devices yet.')}</div>
    {:else}
      <ul>{#each own as d (d.id)}<li>{[d.name, d.model].filter(Boolean).join(' · ')}</li>{/each}</ul>
    {/if}
  </section>
  <section class="vn-card">
    <h3 class="vn-card__title">{t('Tick what passed')}</h3>
    <Checklist bind:draft />
    {#if hasPlan}
      <label class="tick"><input type="checkbox" bind:checked={draft.withPlan} />{t('Include the floor plan')}</label>
    {/if}
  </section>
  <section class="vn-card">
    <h3 class="vn-card__title">{t('Handed over by')}</h3>
    <Installer bind:draft />
  </section>
  <section class="vn-card">
    <h3 class="vn-card__title">{t('Signatures')}</h3>
    <SignaturePad label={t('Customer’s signature')} value={draft.customerSign} onchange={(v) => (draft.customerSign = v)} />
    <SignaturePad label={t('Your signature')} value={installerSign} onchange={(v) => (draft.installerSign = v)} />
    {#if isNew && mine.sign.length}
      <div><button class="vn-btn" onclick={() => (draft.installerSign = null)}>{t('Use my saved signature')}</button></div>
    {/if}
    {#if isNew && installerSign.length}
      <label class="tick"><input type="checkbox" bind:checked={draft.remember} />{t('Remember this signature')}</label>
    {/if}
  </section>
  {#if !signed}<p class="muted">{t('Your name and both signatures are needed to save the record.')}</p>{/if}
  <div class="actions">
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={!signed} onclick={save}>{t('Save record')}</button>
    <PaperActions {html} name={`${t('Acceptance record')} ${customer?.name ?? ''}`} disabled={!draft.name.trim()} />
  </div>
</Editor>
<Confirm {ask} onclose={() => (ask = null)} />

<style>
  h3 { margin: 0; }
  ul { margin: 0; padding-left: var(--space-5); overflow-wrap: anywhere; }
  .tick { display: flex; gap: var(--space-2); align-items: center; font-size: 14px; cursor: pointer; }
  .muted { margin: 0; color: var(--ink-muted); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
</style>
