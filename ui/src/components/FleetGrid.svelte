<script lang="ts" module>
  // Edits not saved yet outlive a switch to another tab in this session.
  import type { FleetVehicle } from '../core/index.ts';
  export interface GridRow {
    key: number;
    id?: number;
    plate: string;
    name: string;
    group: string;
    note: string;
    /** The saved vehicle, for an existing row. */
    orig?: FleetVehicle;
    removed?: boolean;
  }
  let keep: { rows: GridRow[]; seq: number } | null = null;
</script>

<script lang="ts">
  // The vehicle list as a small spreadsheet:
  // type in the cells, Enter goes down (adding a row at the end), the arrow
  // keys move between cells, a block pasted from a spreadsheet fills the
  // cells from the one in focus. Nothing is saved until "Save changes",
  // which shows what will be added, changed and removed.
  import { tick, untrack } from 'svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { aiErrorText } from '../lib/ai-text.ts';
  import { displayPlate, normalizePlate } from '../lib/plates.ts';
  import { plateLike, splitDelimited, type FleetRow } from '../lib/gates.ts';
  import { fileBase64, saveExportFile } from '../lib/export-file.ts';
  import Dialog from './Dialog.svelte';
  import Plus from '@lucide/svelte/icons/plus';
  import Trash from '@lucide/svelte/icons/trash-2';
  import Undo from '@lucide/svelte/icons/undo-2';
  import Search from '@lucide/svelte/icons/search';
  import Upload from '@lucide/svelte/icons/file-up';
  import FileDown from '@lucide/svelte/icons/file-down';
  import FileSpreadsheet from '@lucide/svelte/icons/file-spreadsheet';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Info from '@lucide/svelte/icons/info';

  interface Props {
    /** Called with the saved count, so the roll call can refresh. */
    onchange?: (n: number) => void;
  }
  let { onchange }: Props = $props();

  const COLS = ['plate', 'name', 'group', 'note'] as const;
  type Col = (typeof COLS)[number];
  const MAX: Record<Col, number> = { plate: 16, name: 60, group: 60, note: 200 };
  const PAGE = 200;

  let rows = $state<GridRow[]>(keep?.rows ?? []);
  let seq = keep?.seq ?? 0;
  let q = $state('');
  let shown = $state(PAGE);
  let error = $state('');
  let notice = $state('');
  let noticeBad = $state<number[]>([]);
  let loaded = $state(!!keep);
  let gridEl: HTMLTableElement | undefined = $state();

  $effect(() => {
    // Keep the draft across a remount while it has changes.
    const r = rows;
    keep = dirty ? { rows: $state.snapshot(r) as GridRow[], seq } : null;
  });

  const fromVehicle = (v: FleetVehicle): GridRow => ({
    key: ++seq, id: v.id, plate: displayPlate(v.plate), name: v.name ?? '', group: v.group ?? '', note: v.note ?? '', orig: v,
  });
  const blankRow = (): GridRow => ({ key: ++seq, plate: '', name: '', group: '', note: '' });

  async function load(force = false) {
    const core = app.core;
    if (!core) return;
    if (dirty && !force) return; // never overwrite edits with a reload
    try {
      const f = await core.fleet('');
      rows = f.vehicles.map(fromVehicle);
      if (!rows.length) rows = [blankRow(), blankRow(), blankRow()];
      loaded = true;
      error = '';
    } catch (e) {
      error = aiErrorText(e);
    }
  }
  $effect(() => {
    if (!keep) untrack(() => void load());
  });
  $effect(() => app.core?.onGates(() => void load()));

  // ---- State of a row ----

  const isEmpty = (r: GridRow) => !r.plate.trim() && !r.name.trim() && !r.group.trim() && !r.note.trim();
  function changed(r: GridRow): boolean {
    if (!r.orig) return false;
    const o = r.orig;
    return normalizePlate(r.plate) !== o.plate || r.name.trim() !== (o.name ?? '') || r.group.trim() !== (o.group ?? '') || r.note.trim() !== (o.note ?? '');
  }
  type RowState = 'new' | 'changed' | 'removed' | '';
  const stateOf = (r: GridRow): RowState => (r.removed ? 'removed' : !r.id ? (isEmpty(r) ? '' : 'new') : changed(r) ? 'changed' : '');

  /** Plates used more than once (live rows), for the duplicate warning. */
  const dupes = $derived.by(() => {
    const n = new Map<string, number>();
    for (const r of rows) if (!r.removed && r.plate.trim()) n.set(normalizePlate(r.plate), (n.get(normalizePlate(r.plate)) ?? 0) + 1);
    return new Set([...n].filter(([, c]) => c > 1).map(([p]) => p));
  });
  function plateProblem(r: GridRow): string {
    if (r.removed || isEmpty(r)) return '';
    if (!r.plate.trim()) return t('Type the plate');
    if (!plateLike(r.plate)) return t('Not a plate: 4 to 12 letters and digits');
    if (dupes.has(normalizePlate(r.plate))) return t('This plate is on another row');
    return '';
  }

  const added = $derived(rows.filter((r) => stateOf(r) === 'new'));
  const edited = $derived(rows.filter((r) => stateOf(r) === 'changed'));
  const removed = $derived(rows.filter((r) => r.removed && r.id));
  const problems = $derived(rows.filter((r) => plateProblem(r)).length);
  const dirty = $derived(added.length + edited.length + removed.length > 0);
  const saved = $derived(rows.filter((r) => r.id).length);

  // ---- Filtering and paging ----

  const visible = $derived.by(() => {
    const s = q.trim().toLowerCase();
    if (!s) return rows;
    const p = normalizePlate(s);
    return rows.filter((r) => isEmpty(r) || (p && normalizePlate(r.plate).includes(p)) || [r.name, r.group, r.note].some((x) => x.toLowerCase().includes(s)));
  });
  const page = $derived(visible.slice(0, shown));

  // ---- Keyboard ----

  function cellInput(ri: number, ci: number): HTMLInputElement | null {
    return gridEl?.querySelector<HTMLInputElement>(`input[data-r="${ri}"][data-c="${ci}"]`) ?? null;
  }
  async function focusCell(ri: number, ci: number, select = true) {
    await tick();
    const el = cellInput(ri, ci);
    if (!el) return;
    el.focus();
    if (select) el.select();
  }
  async function addRow(focus = true) {
    q = '';
    rows.push(blankRow());
    shown = Math.max(shown, rows.length);
    if (focus) await focusCell(rows.length - 1, 0);
  }

  let before = '';
  function onFocus(e: FocusEvent) {
    before = (e.currentTarget as HTMLInputElement).value;
  }
  function onKey(e: KeyboardEvent, ri: number, ci: number) {
    const el = e.currentTarget as HTMLInputElement;
    const last = page.length - 1;
    const atStart = el.selectionStart === 0 && el.selectionEnd === 0;
    const atEnd = el.selectionStart === el.value.length && el.selectionEnd === el.value.length;
    if (e.isComposing) return;
    switch (e.key) {
      case 'Enter':
        e.preventDefault();
        if (e.shiftKey) {
          if (ri > 0) void focusCell(ri - 1, ci);
        } else if (ri < last) void focusCell(ri + 1, ci);
        else if (!isEmpty(page[ri])) void addRow(false).then(() => focusCell(page.length - 1, ci));
        break;
      case 'ArrowDown':
        e.preventDefault();
        if (ri < last) void focusCell(ri + 1, ci);
        break;
      case 'ArrowUp':
        e.preventDefault();
        if (ri > 0) void focusCell(ri - 1, ci);
        break;
      case 'ArrowLeft':
        if (atStart && (ci > 0 || ri > 0)) {
          e.preventDefault();
          if (ci > 0) void focusCell(ri, ci - 1);
          else void focusCell(ri - 1, COLS.length - 1);
        }
        break;
      case 'ArrowRight':
        if (atEnd && (ci < COLS.length - 1 || ri < last)) {
          e.preventDefault();
          if (ci < COLS.length - 1) void focusCell(ri, ci + 1);
          else void focusCell(ri + 1, 0);
        }
        break;
      case 'Escape':
        if (el.value !== before) {
          e.preventDefault();
          e.stopPropagation();
          page[ri][COLS[ci]] = before;
        }
        break;
    }
  }
  function onBlur(r: GridRow, c: Col) {
    if (c === 'plate' && plateLike(r.plate)) r.plate = displayPlate(normalizePlate(r.plate));
    else r[c] = r[c].trim();
  }

  /** A block copied from a spreadsheet fills the cells from this one. */
  async function onPaste(e: ClipboardEvent, ri: number, ci: number) {
    const text = e.clipboardData?.getData('text/plain') ?? '';
    if (!/[\t\n]/.test(text.replace(/\r?\n$/, ''))) return;
    e.preventDefault();
    const cells = splitDelimited(text.replace(/\r?\n$/, '').includes('\t') ? text : text.replace(/,/g, '\t'));
    let start = rows.indexOf(page[ri]);
    if (start < 0) start = rows.length;
    q = '';
    cells.forEach((line, i) => {
      const at = start + i;
      while (rows.length <= at) rows.push(blankRow());
      const r = rows[at];
      if (r.removed) r.removed = false;
      line.forEach((v, j) => {
        const c = COLS[ci + j];
        if (c) r[c] = v.trim().slice(0, MAX[c]);
      });
      if (plateLike(r.plate)) r.plate = displayPlate(normalizePlate(r.plate));
    });
    shown = Math.max(shown, start + cells.length + 1);
    notice = t('{n} rows pasted. Check them, then save the changes.', { n: cells.length });
    noticeBad = [];
    await focusCell(start + cells.length - 1, ci, false);
  }

  function removeRow(r: GridRow) {
    if (r.id) r.removed = true;
    else {
      rows = rows.filter((x) => x !== r);
      if (!rows.length) rows = [blankRow()];
    }
  }
  function discard() {
    keep = null;
    notice = '';
    void load(true);
  }

  // ---- Import, template, export ----

  let fileEl: HTMLInputElement | undefined = $state();
  let busy = $state(false);
  async function importFile(file: File) {
    const core = app.core;
    if (!core) return;
    error = '';
    busy = true;
    try {
      const r = await core.parseFleetFile(file.name, await fileBase64(file));
      let nNew = 0;
      let nUpd = 0;
      q = '';
      rows = rows.filter((x) => !isEmpty(x) || x.id);
      for (const v of r.rows) {
        const cur = rows.find((x) => !x.removed && normalizePlate(x.plate) === v.plate);
        if (cur) {
          Object.assign(cur, { name: v.name ?? cur.name, group: v.group ?? cur.group, note: v.note || cur.note });
          nUpd++;
        } else {
          rows.push({ key: ++seq, plate: displayPlate(v.plate), name: v.name ?? '', group: v.group ?? '', note: v.note ?? '' });
          nNew++;
        }
      }
      shown = Math.max(shown, rows.length);
      notice = r.rows.length
        ? t('Read {n} vehicles from {file}: {added} new, {updated} already on the list. Check them, then save the changes.', { n: r.rows.length, file: file.name, added: nNew, updated: nUpd })
        : t('No vehicle found in {file}.', { file: file.name });
      noticeBad = r.bad ?? [];
    } catch (e) {
      error = aiErrorText(e);
    } finally {
      busy = false;
      if (fileEl) fileEl.value = '';
    }
  }
  const labels = () => [t('Plate'), t('Vehicle name'), t('Group'), t('Note')];
  let savedFile = $state('');
  async function download(template: boolean) {
    const core = app.core;
    if (!core) return;
    error = '';
    try {
      savedFile = await saveExportFile(core, await core.exportFleet('xlsx', labels(), template));
    } catch (e) {
      error = aiErrorText(e);
    }
  }

  // ---- Save ----

  let confirming = $state(false);
  async function save() {
    const core = app.core;
    if (!core) return;
    busy = true;
    try {
      const put: FleetRow[] = [];
      const del: number[] = removed.map((r) => r.id!);
      for (const r of [...added, ...edited]) {
        const v = { plate: normalizePlate(r.plate), name: r.name.trim(), group: r.group.trim(), note: r.note.trim() };
        // A new plate for a saved vehicle: the old entry goes, the new one comes.
        if (r.orig && v.plate !== r.orig.plate) del.push(r.id!);
        put.push(v);
      }
      if (put.length) await core.setFleet(put);
      for (const id of del) await core.deleteFleetVehicle(id);
      const n = put.length + del.length;
      confirming = false;
      keep = null;
      notice = t('Saved: {added} added, {changed} changed, {removed} removed.', { added: added.length, changed: edited.length, removed: removed.length });
      noticeBad = [];
      await load(true);
      onchange?.(n);
    } catch (e) {
      error = aiErrorText(e);
      confirming = false;
    } finally {
      busy = false;
    }
  }
</script>

<div class="fg">
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  <div class="fg-bar">
    <label class="fg-search"><Search /><input class="vn-input" placeholder={t('Plate, name or group')} aria-label={t('Search vehicles')} bind:value={q} /></label>
    <span class="fg-count">{t('{n} vehicles saved', { n: saved })}</span>
    <span class="app-spacer"></span>
    <input bind:this={fileEl} type="file" accept=".xlsx,.xls,.csv,.tsv,.txt" hidden onchange={(e) => { const f = e.currentTarget.files?.[0]; if (f) void importFile(f); }} />
    <button class="vn-btn vn-btn--soft" disabled={busy} onclick={() => fileEl?.click()}><Upload />{t('Import from file')}</button>
    <button class="vn-btn vn-btn--ghost" onclick={() => void download(true)}><FileDown />{t('Template')}</button>
    <button class="vn-btn vn-btn--ghost" disabled={!saved} onclick={() => void download(false)}><FileSpreadsheet />{t('Export Excel')}</button>
  </div>
  {#if savedFile}<p class="fg-muted" role="status">{t('Saved {name}', { name: savedFile })}</p>{/if}

  {#if notice}
    <div class="vn-banner vn-banner--info" role="status"><Info /><div>
      {notice}
      {#if noticeBad.length}<br />{t('Rows {lines} have no plate and were skipped.', { lines: noticeBad.slice(0, 12).join(', ') + (noticeBad.length > 12 ? ` (+${noticeBad.length - 12})` : '') })}{/if}
    </div></div>
  {/if}
  {#if loaded && !saved && !dirty}
    <p class="fg-muted">{t('Type your vehicles in the table, paste rows copied from a spreadsheet, or import an Excel or CSV file. Download the template to see the columns.')}</p>
  {/if}

  <div class="fg-wrap">
    <table class="fg-grid" bind:this={gridEl} aria-label={t('Vehicle list')}>
      <colgroup><col class="fg-c-n" /><col class="fg-c-plate" /><col /><col class="fg-c-group" /><col /><col class="fg-c-state" /><col class="fg-c-act" /></colgroup>
      <thead>
        <tr><th scope="col">#</th><th scope="col">{t('Plate')} <span class="fg-req" aria-hidden="true">*</span></th><th scope="col">{t('Vehicle name')}</th><th scope="col">{t('Group')}</th><th scope="col">{t('Note')}</th><th scope="col"><span class="app-visually-hidden">{t('Change')}</span></th><th scope="col"><span class="app-visually-hidden">{t('Remove')}</span></th></tr>
      </thead>
      <tbody>
        {#each page as r, ri (r.key)}
          {@const st = stateOf(r)}
          {@const bad = plateProblem(r)}
          <tr class="fg-row fg-row--{st || 'same'}">
            <td class="fg-n">{ri + 1}</td>
            {#each COLS as c, ci (c)}
              <td class="fg-cell" class:fg-cell--bad={c === 'plate' && bad}>
                <input
                  class:vn-mono={c === 'plate'}
                  data-r={ri}
                  data-c={ci}
                  maxlength={MAX[c]}
                  disabled={r.removed}
                  aria-label={`${[t('Plate'), t('Vehicle name'), t('Group'), t('Note')][ci]} ${ri + 1}`}
                  aria-invalid={c === 'plate' && !!bad}
                  title={c === 'plate' && bad ? bad : undefined}
                  autocomplete="off"
                  spellcheck="false"
                  bind:value={r[c]}
                  onfocus={onFocus}
                  onkeydown={(e) => onKey(e, ri, ci)}
                  onblur={() => onBlur(r, c)}
                  onpaste={(e) => void onPaste(e, ri, ci)}
                />
              </td>
            {/each}
            <td class="fg-state">
              {#if st === 'new'}<span class="vn-badge vn-badge--ok">{t('New')}</span>
              {:else if st === 'changed'}<span class="vn-badge vn-badge--brand">{t('Changed')}</span>
              {:else if st === 'removed'}<span class="vn-badge vn-badge--danger">{t('To remove')}</span>{/if}
            </td>
            <td class="fg-act">
              {#if r.removed}
                <button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Undo')} aria-label={t('Keep {plate}', { plate: r.plate })} onclick={() => (r.removed = false)}><Undo /></button>
              {:else}
                <button class="vn-btn vn-btn--ghost vn-btn--icon" tabindex="-1" title={t('Remove row')} aria-label={t('Remove {plate}', { plate: r.plate || String(ri + 1) })} onclick={() => removeRow(r)}><Trash /></button>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  <div class="fg-foot">
    <button class="vn-btn vn-btn--ghost" onclick={() => void addRow()}><Plus />{t('Add row')}</button>
    {#if visible.length > shown}
      <button class="vn-btn vn-btn--ghost" onclick={() => (shown += PAGE)}>{t('Show {n} more rows', { n: Math.min(PAGE, visible.length - shown) })}</button>
    {/if}
    <span class="fg-muted fg-keys">{t('Enter: next row · arrows: move · paste a block from Excel to fill many cells')}</span>
  </div>

  {#if dirty}
    <div class="fg-save" role="region" aria-label={t('Unsaved changes')}>
      <span>
        {t('Not saved:')}
        {#if added.length}<b>{t('{n} new', { n: added.length })}</b>{/if}
        {#if edited.length}<b>{t('{n} changed', { n: edited.length })}</b>{/if}
        {#if removed.length}<b>{t('{n} to remove', { n: removed.length })}</b>{/if}
        {#if problems}<span class="fg-err">{t('{n} rows need a fix', { n: problems })}</span>{/if}
      </span>
      <span class="app-spacer"></span>
      <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={discard}>{t('Discard changes')}</button>
      <button class="vn-btn vn-btn--primary" disabled={busy || problems > 0} onclick={() => (confirming = true)}>{t('Save changes')}</button>
    </div>
  {/if}
</div>

<Dialog open={confirming} size="sm" title={t('Save the vehicle list?')} onclose={() => (confirming = false)}>
  <div class="fg-dlg">
    {#each [{ k: 'new', list: added, title: t('{n} vehicles added', { n: added.length }) }, { k: 'changed', list: edited, title: t('{n} vehicles changed', { n: edited.length }) }, { k: 'removed', list: removed, title: t('{n} vehicles removed', { n: removed.length }) }] as g (g.k)}
      {#if g.list.length}
        <div>
          <b>{g.title}</b>
          <ul class="fg-list">
            {#each g.list.slice(0, 6) as r (r.key)}<li><span class="vn-mono">{r.plate.trim() || '—'}</span>{#if r.name.trim()} · {r.name.trim()}{/if}{#if g.k === 'changed' && r.orig && normalizePlate(r.plate) !== r.orig.plate} <span class="fg-muted">({t('was {plate}', { plate: displayPlate(r.orig.plate) })})</span>{/if}</li>{/each}
            {#if g.list.length > 6}<li class="fg-muted">{t('and {n} more', { n: g.list.length - 6 })}</li>{/if}
          </ul>
        </div>
      {/if}
    {/each}
    {#if removed.length || edited.some((r) => r.orig && normalizePlate(r.plate) !== r.orig.plate)}
      <p class="fg-warn"><TriangleAlert />{t('A removed vehicle leaves the roll call, and its next visits count as not on the list (with an alert where a gate asks for one). Past visits stay in the log.')}</p>
    {/if}
    <p class="fg-muted">{t('The list is shared by every gate. Past visits are linked again by plate. The change is written to the audit log.')}</p>
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (confirming = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void save()}>{t('Save changes')}</button>
  {/snippet}
</Dialog>

<style>
  .fg { display: flex; flex-direction: column; gap: var(--space-3); }
  .fg-bar { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .fg-search { display: inline-flex; align-items: center; gap: 6px; }
  .fg-search .vn-input { width: 24ch; }
  .fg-count { font-size: 13px; color: var(--ink-muted); }
  .fg-muted { color: var(--ink-muted); font-size: 12px; margin: 0; }
  .fg-err { color: var(--danger); font-weight: 600; }
  .fg-wrap { border: 1px solid var(--line-200); border-radius: var(--radius-md); overflow: auto; max-height: 60vh; background: var(--bg-100); }
  .fg-grid { width: 100%; border-collapse: collapse; table-layout: fixed; font-size: 13px; }
  .fg-c-n { width: 44px; }
  .fg-c-plate { width: 150px; }
  .fg-c-group { width: 18%; }
  .fg-c-state { width: 96px; }
  .fg-c-act { width: 44px; }
  .fg-grid thead th {
    position: sticky; top: 0; z-index: 1; background: var(--bg-200); text-align: left; font-size: 12px; font-weight: 600;
    color: var(--ink-muted); padding: 8px; border-bottom: 1px solid var(--line-200); border-right: 1px solid var(--line-100);
  }
  .fg-req { color: var(--danger); }
  .fg-grid td { border-bottom: 1px solid var(--line-100); border-right: 1px solid var(--line-100); padding: 0; height: 34px; }
  .fg-n { text-align: center; color: var(--ink-muted); font-size: 12px; background: var(--bg-200); }
  .fg-cell input {
    width: 100%; height: 34px; border: 0; background: transparent; color: var(--ink); padding: 0 8px; font: inherit; outline: none;
  }
  .fg-cell input.vn-mono { font-family: var(--font-mono); }
  .fg-cell:focus-within { box-shadow: inset 0 0 0 2px var(--brand); background: var(--bg-100); }
  .fg-cell--bad { background: color-mix(in srgb, var(--danger) 10%, transparent); box-shadow: inset 0 0 0 1px var(--danger); }
  .fg-row--new .fg-n { box-shadow: inset 3px 0 0 var(--ok); }
  .fg-row--changed .fg-n { box-shadow: inset 3px 0 0 var(--brand); }
  .fg-row--removed .fg-n { box-shadow: inset 3px 0 0 var(--danger); }
  .fg-row--removed input { text-decoration: line-through; color: var(--ink-muted); }
  .fg-state, .fg-act { text-align: center; }
  .fg-foot { display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; }
  .fg-keys { margin-left: auto; }
  .fg-save {
    position: sticky; bottom: 0; display: flex; gap: var(--space-2); align-items: center; flex-wrap: wrap; padding: var(--space-3);
    background: var(--bg-100); border: 1px solid var(--brand); border-radius: var(--radius-md); box-shadow: var(--shadow-overlay);
  }
  .fg-save b { margin-left: var(--space-2); }
  .fg-save .fg-err { margin-left: var(--space-2); }
  .fg-dlg { display: flex; flex-direction: column; gap: var(--space-3); }
  .fg-dlg p { margin: 0; }
  .fg-list { margin: 4px 0 0; padding-left: 18px; display: flex; flex-direction: column; gap: 2px; }
  .fg-warn { display: flex; gap: 8px; align-items: flex-start; color: var(--warn); font-size: 13px; }
  .fg-warn :global(svg) { width: 16px; height: 16px; flex: none; margin-top: 2px; }
</style>
