<script lang="ts">
  // What records, quotes and handover packages say about the installer: name,
  // phone, address and signature. Shown in the installer pages and in Settings.
  import { t } from '../../lib/i18n.svelte.ts';
  import { app } from '../../lib/app.svelte.ts';
  import { errorText } from '../../lib/errors.ts';
  import { toast } from '../../lib/toast.svelte.ts';
  import { mine } from '../../lib/site/papers.svelte.ts';
  import type { Signature } from '../../lib/installer-shared/papers/model.ts';
  import type { Profile } from '../../lib/installer-shared/papers/profile.ts';
  import Confirm, { type Ask } from './papers/Confirm.svelte';
  import SignaturePad from './papers/SignaturePad.svelte';

  let ask = $state<Ask | null>(null);
  let form = $state<Profile>({ name: '', phone: '', address: '' });
  let sign = $state<Signature>([]);

  const changed = $derived((['name', 'phone', 'address'] as const).filter((k) => form[k].trim() !== mine.profile[k]));
  const signChanged = $derived(sign.join() !== mine.sign.join());
  const fail = (e: unknown) => toast(t(errorText(e)), { kind: 'danger' });

  $effect(() => {
    if (!app.core) return;
    mine.load().then(() => {
      form = { ...mine.profile };
      sign = [...mine.sign];
    }, fail);
  });

  const labels = (): Record<keyof Profile, string> => ({ name: t('Shop name or your name'), phone: t('Phone'), address: t('Shop address') });
  async function writeProfile() {
    await mine.saveProfile(form);
    form = { ...mine.profile };
    toast(t('Saved.'));
  }
  function saveProfile(e: SubmitEvent) {
    e.preventDefault();
    // Filling in blanks needs no warning; replacing something does.
    const replaced = changed.filter((k) => mine.profile[k]);
    if (!replaced.length) return void writeProfile().catch(fail);
    ask = {
      title: t('Change your details?'),
      lines: replaced.map((k) => `${labels()[k]}: ${mine.profile[k]} → ${form[k].trim() || '–'}`),
      risk: t('Records and quotes already saved keep the old details.'),
      ok: t('Change'),
      run: writeProfile,
    };
  }

  async function writeSign() {
    await mine.saveSign(sign);
    sign = [...mine.sign];
    toast(sign.length ? t('Signature saved.') : t('Signature removed.'));
  }
  function saveSign() {
    if (!mine.sign.length) return void writeSign().catch(fail);
    ask = {
      title: sign.length ? t('Replace your signature?') : t('Remove your saved signature?'),
      lines: [sign.length ? t('New records use the new one.') : t('The next record asks you to sign.')],
      risk: t('Records already saved keep the signature they were signed with.'),
      ok: sign.length ? t('Replace') : t('Remove signature'),
      danger: !sign.length,
      run: writeSign,
    };
  }
</script>

<section class="vn-card">
  <h2 class="vn-card__title">{t('Your details')}</h2>
  <p class="muted">{t('Filled in on records and quotes, where you can still change them.')}</p>
  <form class="vn-col" onsubmit={saveProfile}>
    <div class="vn-field">
      <label for="my-name">{t('Shop name or your name')}</label>
      <input id="my-name" class="vn-input" bind:value={form.name} maxlength="100" />
    </div>
    <div class="vn-field">
      <label for="my-phone">{t('Phone')}</label>
      <input placeholder={t('Optional')} id="my-phone" class="vn-input" type="tel" bind:value={form.phone} maxlength="32" />
    </div>
    <div class="vn-field">
      <label for="my-address">{t('Shop address')}</label>
      <input placeholder={t('Optional')} id="my-address" class="vn-input" bind:value={form.address} maxlength="200" />
    </div>
    <div><button class="vn-btn vn-btn--primary" type="submit" disabled={!changed.length}>{t('Save my details')}</button></div>
  </form>
</section>
<section class="vn-card">
  <SignaturePad label={t('Your signature')} value={sign} onchange={(v) => (sign = v)} />
  <div><button class="vn-btn vn-btn--primary" disabled={!signChanged} onclick={saveSign}>{t('Save signature')}</button></div>
</section>
<Confirm {ask} onclose={() => (ask = null)} />

<style>
  h2 { margin: 0; }
  .muted { margin: 0; color: var(--ink-muted); }
</style>
