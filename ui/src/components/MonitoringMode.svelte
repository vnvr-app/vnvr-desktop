<script lang="ts">
  // What the AI actually does now: which cameras are left alone because
  // nothing needs them, and whether monitoring goes on after VNVR is quit.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { isWeb } from '../core/platform.ts';
  import type { AIStatus } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  interface Props {
    status: AIStatus;
    onstatus: (s: AIStatus) => void;
  }
  let { status, onstatus }: Props = $props();

  let asking = $state<boolean | null>(null);
  let busy = $state(false);
  let error = $state('');

  const enabled = $derived(status.channels.some((c) => c.enabled) || !!status.idle);

  async function set(on: boolean) {
    if (!app.core) return;
    busy = true;
    error = '';
    try {
      onstatus(await app.core.aiSetBackground(on));
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      busy = false;
      asking = null;
    }
  }
</script>

{#if status.idle}
  <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>
    {t('{count, plural, one {# camera is not analysed: nothing switched on needs it.} other {# cameras are not analysed: nothing switched on needs them.}}', { count: status.idle })}
    {t('No events, alerts or AI search data are collected from them. AI search can still go through recordings.')}
  </div></div>
{/if}

<!-- A server has no app to quit: it always monitors. -->
{#if !isWeb}
<section class="vn-card mm">
  {#if !status.background && enabled}
    <div class="mm-warn" role="note"><TriangleAlert /><div>{t('Monitoring only runs while VNVR is open on this computer, also for phones and other computers connected to it.')}</div></div>
  {/if}
  <div class="mm-row">
    <div class="mm-text">
      <b>{t('Keep monitoring after VNVR is quit')}</b>
      <small>{status.background ? t('On: detection and alerts go on after VNVR is closed, using this computer’s processor and network.') : t('Off: quitting VNVR stops detection and alerts until it is opened again.')}</small>
    </div>
    <label class="vn-switch">
      <input type="checkbox" role="switch" aria-label={t('Keep monitoring after VNVR is quit')} checked={!!status.background} disabled={busy}
        onchange={(e) => { const on = e.currentTarget.checked; e.currentTarget.checked = !on; asking = on; }} />
      <span class="vn-switch__track"></span>
    </label>
  </div>
</section>
{/if}
{#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}

<Dialog open={asking !== null} size="sm" title={asking ? t('Keep monitoring after VNVR is quit?') : t('Stop monitoring when VNVR is quit?')} onclose={() => (asking = null)}>
  {#if asking}
    <p>{t('The VNVR background service stays running and may start when you sign in. Cameras keep being analysed, which uses the processor, memory, network and disk.')}</p>
    <p>{t('People, vehicles and plates are recorded and alerts sent with no VNVR window open. Nothing runs while this computer is off or asleep.')}</p>
  {:else}
    <p>{t('After VNVR is quit nothing is detected and no alert is sent, and that time cannot be filled in later.')}</p>
  {/if}
  {#snippet footer()}
    <button class="vn-btn" onclick={() => (asking = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void set(!!asking)}>{asking ? t('Turn on') : t('Turn off')}</button>
  {/snippet}
</Dialog>

<style>
  .mm { gap: 0; padding: 0; overflow: hidden; }
  .mm-warn { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); background: var(--warn-soft); color: var(--warn); font-size: 13px; }
  .mm-warn :global(svg) { width: 18px; height: 18px; flex: none; }
  .mm-row { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); padding: var(--space-3) var(--space-4); }
  .mm-text { display: flex; flex-direction: column; gap: 2px; }
  .mm small { color: var(--ink-muted); }
</style>
