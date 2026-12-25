<script lang="ts">
  // Live wall: the saved view on screen (switch, new, rename, delete) and the
  // grid template it uses (square grids and templates with a big picture).
  import { tick } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { ALL_LAYOUTS, TEMPLATES, tileCount, type Layout } from '../lib/wall.ts';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import Check from '@lucide/svelte/icons/check';
  import Plus from '@lucide/svelte/icons/plus';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Trash from '@lucide/svelte/icons/trash-2';
  import Monitor from '@lucide/svelte/icons/monitor';
  import Star from '@lucide/svelte/icons/star';

  let menu = $state<'' | 'view' | 'layout'>('');
  let renaming = $state(false);
  let draft = $state('');
  let confirmDelete = $state(false);
  let wrap: HTMLElement | undefined = $state();
  let input: HTMLInputElement | undefined = $state();

  const view = $derived(app.currentView);

  function open(which: 'view' | 'layout') {
    confirmDelete = false;
    menu = menu === which ? '' : which;
  }

  function onWindowClick(e: MouseEvent) {
    if (menu && wrap && !wrap.contains(e.target as Node)) menu = '';
  }

  async function startRename() {
    if (!view) return;
    menu = '';
    draft = view.name;
    renaming = true;
    await tick();
    input?.select();
  }

  function finishRename(save: boolean) {
    if (save && view) app.renameView(view.id, draft);
    renaming = false;
  }

  function remove() {
    if (!view) return;
    if (!confirmDelete) {
      confirmDelete = true;
      return;
    }
    app.deleteView(view.id);
    confirmDelete = false;
    menu = '';
  }

  function pickLayout(l: Layout) {
    app.changeLayout(l);
    menu = '';
  }

  const layoutName = (l: Layout) =>
    TEMPLATES[l].tiles.some((x) => x.w > 1)
      ? t('{big} big, {small} small', { big: TEMPLATES[l].tiles.filter((x) => x.w > 1).length, small: TEMPLATES[l].tiles.filter((x) => x.w === 1).length })
      : t('{count} tiles', { count: tileCount(l) });
</script>

<svelte:window onclick={onWindowClick} />

{#snippet preview(l: Layout)}
  {@const tp = TEMPLATES[l]}
  <span class="app-tpl" style:grid-template-columns="repeat({tp.cols}, 1fr)" style:grid-template-rows="repeat({tp.rows}, 1fr)" style:aspect-ratio="{tp.cols * 16} / {tp.rows * 9}" aria-hidden="true">
    {#each tp.tiles as tile, i (i)}
      <span class:app-tpl__big={tile.w > 1} style:grid-column="{tile.x + 1} / span {tile.w}" style:grid-row="{tile.y + 1} / span {tile.h}"></span>
    {/each}
  </span>
{/snippet}

<div class="app-viewbar" bind:this={wrap}>
  {#if renaming}
    <input
      class="vn-input app-viewbar__name-input"
      bind:this={input}
      bind:value={draft}
      aria-label={t('View name')}
      maxlength="60"
      onkeydown={(e) => {
        if (e.key === 'Enter') finishRename(true);
        else if (e.key === 'Escape') finishRename(false);
      }}
      onblur={() => finishRename(true)}
    />
  {:else}
    <div class="app-menu-wrap">
      <button class="vn-btn vn-btn--ghost app-viewbar__btn" aria-haspopup="menu" aria-expanded={menu === 'view'} title={t('Saved views')} onclick={() => open('view')}>
        <Monitor size={15} /><span class="app-viewbar__name">{view?.name ?? t('View')}</span>
        {#if view && view.id === app.defaultViewId}<Star class="app-viewbar__star" size={12} fill="currentColor" aria-label={t('Default')} />{/if}
        <ChevronDown size={14} />
      </button>
      {#if menu === 'view'}
        <div class="app-menu app-viewbar__menu" role="menu" aria-label={t('Saved views')}>
          {#each app.views as v (v.id)}
            <button role="menuitemradio" aria-checked={v.id === app.viewId} onclick={() => { app.switchView(v.id); menu = ''; }}>
              <span class="app-viewbar__name">{v.name}</span>
              {#if v.id === app.defaultViewId}<span class="vn-badge vn-badge--brand app-viewbar__default" title={t('Opens when you go to Live')}>{t('Default')}</span>{/if}
              <small class="app-viewbar__count">{t('{count, plural, one {# camera} other {# cameras}}', { count: v.slots.filter(Boolean).length })}</small>
              {#if v.id === app.viewId}<Check class="app-menu__check" size={14} />{/if}
            </button>
          {/each}
          <hr class="app-viewbar__sep" />
          <button role="menuitem" onclick={() => { app.createView(); menu = ''; }}><Plus size={14} />{t('New view')}</button>
          <button role="menuitem" onclick={startRename}><Pencil size={14} />{t('Rename this view')}</button>
          {#if view}
            {@const isDefault = view.id === app.defaultViewId}
            <button role="menuitemcheckbox" aria-checked={isDefault} title={t('Opens when you go to Live')} onclick={() => { app.toggleDefaultView(view.id); menu = ''; }}>
              <Star size={14} fill={isDefault ? 'currentColor' : 'none'} />{isDefault ? t('Stop using as default') : t('Set as default')}
            </button>
          {/if}
          {#if app.views.length > 1}
            <button role="menuitem" class:app-viewbar__danger={confirmDelete} onclick={remove}><Trash size={14} />{confirmDelete ? t('Click again to delete') : t('Delete this view')}</button>
          {/if}
        </div>
      {/if}
    </div>
  {/if}

  <div class="app-menu-wrap">
    <button class="vn-btn vn-btn--ghost app-viewbar__btn" aria-haspopup="menu" aria-expanded={menu === 'layout'} title={t('Grid template')} aria-label={t('Grid template')} disabled={app.wallCols > 0} onclick={() => open('layout')}>
      {@render preview(app.layout)}<ChevronDown size={14} />
    </button>
    {#if menu === 'layout'}
      <div class="app-menu app-viewbar__layouts" role="menu" aria-label={t('Grid template')}>
        {#each ALL_LAYOUTS as l (l)}
          <button role="menuitemradio" aria-checked={app.layout === l} title={layoutName(l)} aria-label={layoutName(l)} onclick={() => pickLayout(l)}>
            {@render preview(l)}
          </button>
        {/each}
      </div>
    {/if}
  </div>
</div>
