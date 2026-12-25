<script lang="ts">
  // Shown instead of a blank page while there are no devices: what the page is
  // for, and the three ways to add the first device.
  import type { Component } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import Keyboard from '@lucide/svelte/icons/keyboard';
  import Cloud from '@lucide/svelte/icons/cloud';
  import PackageOpen from '@lucide/svelte/icons/package-open';
  import Cctv from '@lucide/svelte/icons/cctv';

  interface Props {
    title: string;
    text: string;
    icon?: Component<any>;
  }
  let { title, text, icon: Icon = Cctv }: Props = $props();
</script>

<div class="app-empty app-empty--devices">
  <div class="vn-card">
    <div class="vn-card__title"><Icon class="vn-ico--lg" />{title}</div>
    <p>{text}</p>
    <div class="app-actions">
      <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={() => app.openAddDevice('scan')}><ScanSearch />{t('Find my cameras')}</button>
      <button class="vn-btn vn-btn--lg" onclick={() => app.openAddDevice('manual')}><Keyboard />{t('Add by IP or RTSP')}</button>
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => app.openAddDevice('cloud')}><Cloud />{t('Via vendor cloud')}</button>
      <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => app.openReceive()}><PackageOpen />{t('Receive handover')}</button>
    </div>
    {#if !app.setupOpen}
      <p class="app-empty__more">{t('New to VNVR?')} <button class="app-link" onclick={() => app.openSetup()}>{t('Run setup')}</button></p>
    {/if}
  </div>
</div>
