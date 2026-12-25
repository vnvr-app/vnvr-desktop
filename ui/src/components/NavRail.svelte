<script lang="ts">
  // Left icon rail: main destinations on top, the account at the foot.
  // Settings is always the last destination. Help is in the top bar.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import type { Page } from '../lib/layout.ts';
  import type { Component } from 'svelte';
  import LayoutGrid from '@lucide/svelte/icons/layout-grid';
  import House from '@lucide/svelte/icons/house';
  import History from '@lucide/svelte/icons/history';
  import Bell from '@lucide/svelte/icons/bell';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import Network from '@lucide/svelte/icons/network';
  import Wrench from '@lucide/svelte/icons/wrench';
  import Settings from '@lucide/svelte/icons/settings';
  import HardHat from '@lucide/svelte/icons/hard-hat';
  import AccountMenu from './AccountMenu.svelte';
  import type { AIState } from '../core/index.ts';
  import { aiStateLabel } from '../lib/ai-text.ts';

  // A dot on the AI item says at a glance whether AI is running or stopped.
  let aiState = $state<AIState | null>(null);
  $effect(() => {
    const core = app.core;
    aiState = null;
    if (!core) return;
    void core.aiStatus().then(
      (s) => (aiState = s.state),
      () => (aiState = null),
    );
    return core.onAIStatus((s) => (aiState = s.state));
  });
  /** No dot when AI is not set up (off, not downloaded). */
  const aiTone = $derived.by(() => {
    switch (aiState) {
      case 'running':
        return 'ok';
      case 'paused':
        return 'warn';
      case 'failed':
        return 'danger';
      case 'starting':
      case 'downloading':
        return 'brand';
      default:
        return '';
    }
  });

  const items: { page: Page; icon: Component<any>; label: () => string }[] = [
    { page: 'home', icon: House, label: () => t('Home') },
    { page: 'live', icon: LayoutGrid, label: () => t('Live', { context: 'navigation' }) },
    { page: 'playback', icon: History, label: () => t('Playback') },
    { page: 'events', icon: Bell, label: () => t('Events') },
    { page: 'ai', icon: ShieldCheck, label: () => t('Monitor', { context: 'navigation' }) },
    { page: 'hub', icon: Network, label: () => t('Hub') },
    { page: 'tools', icon: Wrench, label: () => t('Tools') },
    { page: 'site', icon: HardHat, label: () => t('Installer') },
    { page: 'settings', icon: Settings, label: () => t('Settings') },
  ];
</script>

<nav class="app-rail" aria-label={t('Main')}>
  {#each items as item (item.page)}
    <button class="app-rail__item" aria-current={app.page === item.page ? 'page' : undefined} onclick={() => { app.goto(item.page); if (item.page === 'hub') app.openHub(); }}>
      <item.icon class="vn-ico--lg" />
      <span class="app-rail__label">{item.label()}{#if item.page === 'ai' && aiTone && aiState}<span class="app-rail__dot app-rail__dot--{aiTone}" title={t('AI: {state}', { state: aiStateLabel(aiState) })}></span><span class="app-visually-hidden">, {aiStateLabel(aiState)}</span>{/if}</span>
    </button>
  {/each}
  <span class="app-spacer"></span>
  <AccountMenu />
</nav>
