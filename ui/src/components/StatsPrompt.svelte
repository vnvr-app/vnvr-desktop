<script lang="ts">
  // The one-time question about anonymous statistics: a small card in the
  // corner that blocks nothing and goes away once answered. Settings keeps
  // the switch.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
</script>

<aside class="app-stats-prompt" aria-labelledby="stats-prompt-title">
  <b id="stats-prompt-title">{t('Help improve VNVR?')}</b>
  <p>{t('Send anonymous information such as the app version and operating system. No cameras, pictures or passwords.')}</p>
  <div class="app-stats-prompt__actions">
    <button class="vn-btn vn-btn--ghost" onclick={() => app.setStats(false)}>{t('No thanks')}</button>
    <button class="vn-btn vn-btn--soft" onclick={() => app.setStats(true)}>{t('Agree')}</button>
  </div>
</aside>

<style>
  .app-stats-prompt {
    position: fixed; left: 88px; bottom: 16px; z-index: 30; width: 320px; max-width: calc(100vw - 104px);
    display: grid; gap: 6px; padding: 14px 16px; border-radius: var(--radius-lg);
    background: var(--bg-100); border: 1px solid var(--line-100); box-shadow: var(--shadow-overlay);
    font-size: 13px; line-height: 18px;
  }
  .app-stats-prompt p { margin: 0; color: var(--ink-muted); }
  .app-stats-prompt__actions { display: flex; justify-content: flex-end; align-items: center; gap: 8px; }
</style>
