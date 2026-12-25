<script lang="ts">
  // The anonymous statistics row, in first-run setup and Settings › General.
  import { t } from '../lib/i18n.svelte.ts';

  let { checked, onchange, id }: { checked: boolean; onchange: (on: boolean) => void; id: string } = $props();
</script>

<div class="app-setting">
  <div class="app-setting__label" {id}>
    <b>{t('Help improve VNVR')}</b>
    <span>{t('Send anonymous information such as the app version and operating system. No cameras, pictures or passwords.')}</span>
  </div>
  <label class="vn-switch">
    <input type="checkbox" aria-labelledby={id} {checked} onchange={(e) => onchange(e.currentTarget.checked)} />
    <span class="vn-switch__track"></span>
  </label>
</div>
