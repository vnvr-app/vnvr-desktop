<script lang="ts">
  // One kind of backup on Settings > Backup: what it is, its switch, and the
  // rest only once the switch is on. Switching on opens the setup; nothing
  // runs until the button at its end is pressed, and the badge says so.
  import type { Component, Snippet } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';

  interface Props {
    id: string;
    icon: Component<{ class?: string }>;
    title: string;
    what: string;
    note: string;
    on: boolean;
    /** Switched on but not turned on yet. */
    setup: boolean;
    disabled?: boolean;
    onswitch: (on: boolean) => void;
    children: Snippet;
  }
  let { id, icon: Icon, title, what, note, on, setup, disabled = false, onswitch, children }: Props = $props();
</script>

<section class="vn-section" aria-labelledby="{id}-t">
  <div class="vn-card bs-card" class:bs-card--on={on}>
    <div class="bs-head">
      <span class="bs-icon" class:bs-icon--on={on}><Icon class="vn-ico--lg" /></span>
      <div class="bs-text">
        <h2 id="{id}-t">{title}</h2>
        <p>{what}</p>
      </div>
      <span class="vn-badge" class:vn-badge--ok={on} class:vn-badge--warn={setup && !on}>{on ? t('On') : setup ? t('Not on yet') : t('Off')}</span>
      <label class="vn-switch">
        <input type="checkbox" role="switch" aria-labelledby="{id}-t" aria-expanded={on || setup} checked={on || setup} {disabled}
          onchange={(e) => {
            const want = e.currentTarget.checked;
            // The switch shows what is so; turning off is confirmed first.
            e.currentTarget.checked = on || setup;
            onswitch(want);
          }} />
        <span class="vn-switch__track"></span>
      </label>
    </div>
    <p class="app-settings__note">{note}</p>
  </div>
  {#if on || setup}{@render children()}{/if}
</section>

<style>
  .bs-card { gap: var(--space-3); }
  .bs-head { display: flex; align-items: center; gap: var(--space-4); }
  .bs-icon { display: grid; place-items: center; width: 40px; height: 40px; flex: none; border-radius: var(--radius-md); background: var(--bg-200); color: var(--ink-muted); }
  .bs-icon--on { background: var(--brand-soft, var(--bg-200)); color: var(--brand); }
  .bs-text { flex: 1; min-width: 0; }
  .bs-text h2 { margin: 0; font-size: 16px; font-weight: 600; line-height: 22px; }
  .bs-text p { margin: 2px 0 0; font-size: 13px; line-height: 18px; color: var(--ink-muted); }
</style>
