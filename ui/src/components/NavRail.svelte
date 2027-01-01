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
  import Workflow from '@lucide/svelte/icons/workflow';
  import BrainCircuit from '@lucide/svelte/icons/brain-circuit';
  import Network from '@lucide/svelte/icons/network';
  import Wrench from '@lucide/svelte/icons/wrench';
  import Settings from '@lucide/svelte/icons/settings';
  import HardHat from '@lucide/svelte/icons/hard-hat';
  import AccountMenu from './AccountMenu.svelte';
  import UsageStatus from './UsageStatus.svelte';
  import { innerWidth } from 'svelte/reactivity/window';
  import { usageLook, usagePlace } from '../lib/usage-style.svelte.ts';
  import type { AIState } from '../core/index.ts';
  import { flows } from '../lib/flows/flows.svelte.ts';
  import { aiStateLabel } from '../lib/ai-text.ts';

  // A dot on the Monitor item says at a glance whether AI is running or stopped.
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
  // How many scenarios are on. Their page follows them itself.
  $effect(() => {
    const core = app.core;
    if (!core || app.page === 'scenarios') return;
    void flows.load();
    return core.onFlows(() => void flows.load());
  });
  const active = $derived(flows.list.filter((f) => f.on).length);
  const activeText = $derived(flows.paused ? t('{count, plural, one {# scenario on, paused with Monitoring} other {# scenarios on, paused with Monitoring}}', { count: active }) : t('{count, plural, one {# scenario on} other {# scenarios on}}', { count: active }));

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

  const usage = $derived(usagePlace(usageLook.style, innerWidth.current ?? 0));

  const items: { page: Page; icon: Component<any>; label: () => string }[] = [
    { page: 'home', icon: House, label: () => t('Home') },
    { page: 'live', icon: LayoutGrid, label: () => t('Live', { context: 'navigation' }) },
    { page: 'playback', icon: History, label: () => t('Playback') },
    { page: 'events', icon: Bell, label: () => t('Events') },
    { page: 'ai', icon: ShieldCheck, label: () => t('Monitor', { context: 'navigation' }) },
    { page: 'scenarios', icon: Workflow, label: () => t('Scenarios') },
    { page: 'models', icon: BrainCircuit, label: () => t('AI') },
    { page: 'hub', icon: Network, label: () => t('Hub') },
    { page: 'tools', icon: Wrench, label: () => t('Tools') },
    { page: 'site', icon: HardHat, label: () => t('Installer') },
    { page: 'settings', icon: Settings, label: () => t('Settings') },
  ];
</script>

<nav class="app-rail" aria-label={t('Main')}>
  {#each items as item (item.page)}
    <button class="app-rail__item" class:app-rail__item--ai={item.page === 'models'} aria-current={app.page === item.page ? 'page' : undefined} onclick={() => { app.goto(item.page); if (item.page === 'hub') app.openHub(); }}>
      <item.icon class="vn-ico--lg" />
      <span class="app-rail__label">{item.label()}{#if item.page === 'ai' && aiTone && aiState}<span class="app-rail__dot app-rail__dot--{aiTone}" title={t('AI: {state}', { state: aiStateLabel(aiState) })}></span><span class="app-visually-hidden">, {aiStateLabel(aiState)}</span>{/if}</span>
      {#if item.page === 'scenarios' && active}<span class="app-rail__count" class:app-rail__count--off={flows.paused} title={activeText} aria-hidden="true">{active}</span><span class="app-visually-hidden">, {activeText}</span>{/if}
    </button>
  {/each}
  <span class="app-spacer"></span>
  {#if usage.rail}<UsageStatus look={usage.rail} />{/if}
  <AccountMenu />
</nav>
