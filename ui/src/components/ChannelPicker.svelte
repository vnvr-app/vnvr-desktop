<script lang="ts">
  // Which cameras a paired device may see: every camera, or the ones ticked.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { chanKey, parseChanKey, shareable } from '../lib/hub.ts';
  import type { HubChan } from '../core/index.ts';

  interface Props {
    /** Empty: every camera, including ones added later. */
    value: HubChan[];
    onchange: (v: HubChan[]) => void;
    /** "Chosen cameras" is selected (possibly with none ticked yet). */
    some?: boolean;
    /** What choosing every camera means (default: for sharing). */
    allNote?: string;
  }
  let { value, onchange, some = $bindable(false), allNote }: Props = $props();

  const devices = $derived(shareable(app.devices));
  // Opening on a saved list starts in "chosen cameras".
  $effect.pre(() => {
    if (value.length) some = true;
  });
  const picked = $derived(new Set(value.map(chanKey)));

  function toggle(k: string, on: boolean) {
    const next = new Set(picked);
    if (on) next.add(k);
    else next.delete(k);
    onchange([...next].map(parseChanKey));
  }

  function setSome(on: boolean) {
    some = on;
    if (!on) onchange([]);
  }
</script>

<div class="vn-col" style:gap="var(--space-3)">
  <div class="vn-seg" role="group" aria-label={t('Cameras')}>
    <button aria-pressed={!some} onclick={() => setSome(false)}>{t('All cameras')}</button>
    <button aria-pressed={some} onclick={() => setSome(true)}>{t('Chosen cameras')}</button>
  </div>
  {#if some}
    {#each devices as d (d.id)}
      <div class="app-tg-device">
        <b>{d.name}</b>
        <div class="app-checks">
          {#each d.channels as c (c.index)}
            {@const k = chanKey({ deviceId: d.id, channel: c.index })}
            <label class="app-check">
              <input type="checkbox" checked={picked.has(k)} onchange={(e) => toggle(k, e.currentTarget.checked)} />
              <span>{c.name || t('Channel {n}', { n: c.index })}</span>
            </label>
          {/each}
        </div>
      </div>
    {:else}
      <p class="app-settings__note">{t('No devices yet.')}</p>
    {/each}
    {#if !value.length}<p class="app-settings__note">{t('Tick at least one camera.')}</p>{/if}
  {:else}
    <p class="app-settings__note">{allNote ?? t('Cameras you add later are shared too.')}</p>
  {/if}
</div>

<style>
  .app-tg-device { display: flex; flex-direction: column; gap: var(--space-2); }
  .app-tg-device b { font-size: 14px; font-weight: 500; }
  .app-checks { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: var(--space-2) var(--space-4); }
  .app-check { display: flex; align-items: center; gap: var(--space-2); min-width: 0; font-size: 14px; cursor: pointer; }
  .app-check input { flex: none; }
  .app-check span { min-width: 0; overflow-wrap: anywhere; }
</style>
