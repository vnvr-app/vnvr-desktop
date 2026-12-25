<script lang="ts">
  // Settings › General: debug mode. The core keeps the state and turns it off
  // after 24 hours; a core without it (older) hides the section.
  import Dialog from './Dialog.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import type { DiagDebug } from '../core/index.ts';
  import Bug from '@lucide/svelte/icons/bug';

  let debug = $state<DiagDebug | null>(null);
  let confirm = $state(false);
  let busy = $state(false);

  $effect(() => {
    void app.core?.diagDebug().then((d) => (debug = d), () => (debug = null));
  });

  const until = $derived(debug?.until ? new Date(debug.until).toLocaleString(app.language) : '');

  async function set(on: boolean) {
    confirm = false;
    busy = true;
    try {
      debug = await app.core!.setDiagDebug(on);
    } catch (e) {
      toast(errorText(e), { kind: 'danger' });
    } finally {
      busy = false;
    }
  }
</script>

{#if debug}
  <section class="vn-section">
    <div class="vn-section__head"><Bug class="vn-ico--lg" /><h2>{t('Troubleshooting')}</h2></div>
    <div class="vn-card">
      <div class="app-setting app-setting--first">
        <div class="app-setting__label" id="debug-label">
          <b>{t('Debug mode')}</b>
          <span>{debug.on ? t('On until {time}, then it turns itself off.', { time: until }) : t('Writes a detailed log on this computer. Turns itself off after 24 hours.')}</span>
        </div>
        <label class="vn-switch">
          <input type="checkbox" aria-labelledby="debug-label" checked={debug.on} disabled={busy}
            onchange={(e) => {
              const on = e.currentTarget.checked;
              if (on) {
                e.currentTarget.checked = false;
                confirm = true;
              } else void set(false);
            }} />
          <span class="vn-switch__track"></span>
        </label>
      </div>
      <p class="app-settings__note">{t('To report a camera that does not work, you do not need this: open “Error details” in the camera’s menu or where adding it failed, then press “Copy report”.')}</p>
    </div>
  </section>
{/if}

<Dialog open={confirm} size="sm" title={t('Turn on debug mode?')} onclose={() => (confirm = false)}>
  <ul class="app-confirm-list">
    <li>{t('The video engine restarts: live video pauses for a few seconds. It restarts again when debug mode ends.')}</li>
    <li>{t('The log on this computer records more, including the addresses of your devices. Passwords are removed. Nothing is sent anywhere.')}</li>
    <li>{t('It turns itself off after 24 hours.')}</li>
  </ul>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (confirm = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy} onclick={() => set(true)}>{t('Turn on debug mode')}</button>
  {/snippet}
</Dialog>
