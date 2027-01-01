<script lang="ts">
  // Settings > Backup, recordings: clips of events and, if wanted, everything
  // recorded, sent to a storage of the user's own (core/internal/offsite).
  import { onDestroy, untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { RpcError } from '../core/client.ts';
  import { ErrorCode, EVENT_KINDS } from '../core/types.ts';
  import { formatBytes } from '../lib/ai.ts';
  import { chanKey } from '../lib/hub.ts';
  import { fill } from '../lib/schedule.ts';
  import { DRIVE_NAMES, groupHelp, groupLabel, KEEP_DAYS, LIMITS, sameConfig, sentText } from '../lib/offsite.ts';
  import type { BackupInfo, OffsiteConfig, OffsiteEstimate, OffsiteGroup, OffsiteInfo } from '../core/index.ts';
  import BackupSwitch from './BackupSwitch.svelte';
  import BackupDrives from './BackupDrives.svelte';
  import ChannelPicker from './ChannelPicker.svelte';
  import WeekGrid from './WeekGrid.svelte';
  import Dialog from './Dialog.svelte';
  import Film from '@lucide/svelte/icons/film';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import Check from '@lucide/svelte/icons/check';
  import Minus from '@lucide/svelte/icons/minus';

  interface Props {
    backup: BackupInfo;
    onbackup: (i: BackupInfo) => void;
    info: OffsiteInfo;
    onchange: (i: OffsiteInfo) => void;
    onview: () => void;
  }
  let { backup, onbackup, info, onchange, onview }: Props = $props();

  function errText(e: unknown): string {
    const err = RpcError.from(e);
    return err.code === ErrorCode.Invalid && !/^Invalid parameters/.test(err.message) ? t(err.message) : errorText(e);
  }

  let draft = $state<OffsiteConfig>(untrack(() => structuredClone($state.snapshot(info.config))));
  let setup = $state(false);
  let someCameras = $state(untrack(() => info.config.cameras.length > 0));
  let changingPass = $state(false);
  let pass1 = $state('');
  let pass2 = $state('');
  let error = $state('');
  let saved = $state('');
  let busy = $state(false);

  const on = $derived(info.config.enabled);
  const st = $derived(info.status);
  const connected = $derived((backup.clouds ?? []).filter((c) => c.connected));
  const target = $derived(connected.find((c) => c.kind === draft.drive));
  const place = $derived(draft.drive ? `${DRIVE_NAMES[draft.drive]}${target?.account ? ` (${target.account})` : ''}` : '');

  const needPass = $derived(draft.encrypt && (!info.hasPassword || changingPass));
  const passProblem = $derived(!needPass ? '' : [...pass1].length < 8 ? t('At least 8 characters.') : pass1 !== pass2 ? t('The two passwords do not match.') : '');
  const missing = $derived(
    [
      !target && t('a connected storage'),
      !draft.groups.length && !draft.everyday && t('what to send'),
      someCameras && !draft.cameras.length && t('at least one camera'),
      !!draft.schedule && !draft.schedule.includes('c') && t('some hours'),
      !!passProblem && t('the encryption password'),
    ].filter(Boolean) as string[],
  );
  const dirty = $derived(!sameConfig($state.snapshot(draft), info.config) || (changingPass && !!pass1) || (someCameras && !draft.cameras.length));
  const chosen = $derived(info.cameras.filter((c) => !draft.cameras.length || draft.cameras.some((x) => chanKey(x) === chanKey(c))));
  const unrecorded = $derived(chosen.filter((c) => !c.recorded));

  function reset() {
    draft = structuredClone($state.snapshot(info.config));
    someCameras = draft.cameras.length > 0;
    changingPass = false;
    pass1 = pass2 = error = '';
  }

  function switched(want: boolean) {
    saved = '';
    if (want) {
      setup = true;
      // One storage connected already: that is the one.
      if (!draft.drive && connected.length === 1) draft.drive = connected[0].kind;
    } else if (on) confirmOff = true;
    else {
      setup = false;
      reset();
    }
  }

  // What the choices would use, worked out from what this computer recorded.
  let est = $state<OffsiteEstimate | null>(null);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let asked = 0;
  const shown = $derived(on || setup);
  $effect(() => {
    const c = $state.snapshot(draft);
    if (!shown || !app.core) return;
    clearTimeout(timer);
    timer = setTimeout(() => {
      const mine = ++asked;
      app.core!.estimateOffsite({ ...c, enabled: false, maxGB: Number(c.maxGB) || 0 }).then((e) => { if (mine === asked) est = e; }, () => { if (mine === asked) est = null; });
    }, 300);
  });
  onDestroy(() => clearTimeout(timer));
  const perDay = $derived(est ? est.clipsPerDay + est.everydayPerDay : 0);
  const free = $derived(est?.space?.total ? est.space.total - est.space.used + (on ? st.sentBytes : 0) : 0);
  const tooBig = $derived(!!est && free > 0 && est.total > free);
  const tooSlow = $derived(!!est && draft.limitMbps > 0 && est.mbps > draft.limitMbps);

  const GROUPS: OffsiteGroup[] = ['alerts', 'incidents', 'events'];
  function toggle(g: OffsiteGroup, yes: boolean) {
    draft.groups = yes ? [...draft.groups, g] : draft.groups.filter((x) => x !== g && !(g === 'events' && x === 'motion'));
  }

  const keepText = (d: number) => (d ? t('{count, plural, one {# day} other {# days}}', { count: d }) : t('Until I delete them'));
  const limitText = (m: number) => (m ? `${m} Mbps` : t('No limit'));

  let confirming = $state(false);
  let alsoRecord = $state(true);
  // How those cameras record here. Everyday recordings need all of it.
  let recordMode = $state<'continuous' | 'events'>('continuous');
  const recordAs = $derived(draft.everyday ? 'continuous' : recordMode);
  let confirmOff = $state(false);
  function ask() {
    error = saved = '';
    alsoRecord = true;
    recordMode = 'continuous';
    confirming = true;
  }

  async function save() {
    const core = app.core!;
    busy = true;
    error = '';
    try {
      const c: OffsiteConfig = { ...$state.snapshot(draft), enabled: true, maxGB: Number(draft.maxGB) || 0 };
      const list = unrecorded.map((x) => ({ ...x }));
      const record = alsoRecord && list.length > 0;
      // Events only: every kind, or a covered camera, a lost picture and AI
      // rule violations would have no recording to cut a clip from.
      const how = recordAs === 'events' ? { mode: recordAs, eventKinds: [...EVENT_KINDS] } : { mode: recordAs };
      const next = await core.setOffsite(c, needPass && pass1 ? pass1 : undefined);
      confirming = false;
      onchange(next);
      setup = false;
      reset();
      saved = t('Saved.');
      if (record) {
        for (const x of list) await core.setLocalRecording(x.deviceId, x.channel, true, how);
        await core.setRecordingConfig({ enabled: true });
        onchange(await core.offsite());
      }
    } catch (e) {
      error = errText(e);
    } finally {
      busy = false;
      confirming = false;
    }
  }

  async function turnOff() {
    busy = true;
    error = '';
    try {
      onchange(await app.core!.setOffsite({ ...$state.snapshot(info.config), enabled: false }));
      reset();
    } catch (e) {
      error = errText(e);
    } finally {
      busy = false;
      confirmOff = false;
    }
  }

  async function retry() {
    busy = true;
    error = '';
    try {
      onchange(await app.core!.retryOffsite());
    } catch (e) {
      error = errText(e);
    } finally {
      busy = false;
    }
  }

  const whenFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }));
  const when = (iso: string) => whenFmt.format(new Date(iso));
  const headline = $derived.by(() => {
    switch (st.state) {
      case 'sending': return t('Sending…');
      case 'retry': return st.retryAt ? t('Waiting for the connection. Next try {when}', { when: when(st.retryAt) }) : t('Waiting for the connection.');
      case 'reconnect': return t('Sign in to the drive again');
      case 'full': return t('The storage is full');
      case 'password': return t('The encryption password is missing');
      default: return t('Everything is sent');
    }
  });
  const bad = $derived(['reconnect', 'full', 'password'].includes(st.state));
  const was = $derived(info.config);
</script>

<BackupSwitch id="rb" icon={Film} title={t('Recording backup')}
  what={t('Video from your cameras: alerts, incidents, events and everyday recordings.')}
  note={t('VNVR sends the video from this computer straight to a storage of yours: Google Drive, OneDrive, Dropbox, a NAS or S3. If this computer is stolen or breaks, the clips are still there. Nothing goes through VNVR servers.')}
  {on} {setup} disabled={busy} onswitch={switched}>
  {#if on}
    <div class="vn-card vn-col rb-gap">
      <div class="rb-state">
        <div class="vn-col" style:gap="2px">
          <b><span class="rb-dot" class:rb-dot--ok={st.state === 'idle'} class:rb-dot--run={st.state === 'sending'} class:rb-dot--warn={st.state === 'retry'} class:rb-dot--bad={bad}></span>{headline}</b>
          {#if was.drive}<span class="app-settings__note">{DRIVE_NAMES[was.drive]}{st.account ? ` · ${st.account}` : ''}</span>{/if}
        </div>
        <div class="rb-actions">
          {#if st.failed || st.state === 'retry' || st.state === 'full'}<button class="vn-btn vn-btn--secondary" disabled={busy} onclick={retry}>{t('Try again now')}</button>{/if}
          <button class="vn-btn vn-btn--secondary" onclick={onview}>{t('View recordings')}</button>
        </div>
      </div>
      <dl class="rb-facts">
        <div><dt>{t('Waiting')}</dt><dd>{st.waiting}</dd></div>
        <div><dt>{t('Sent')}</dt><dd>{st.sent}{st.sent ? ` · ${formatBytes(st.sentBytes)}` : ''}</dd></div>
        <div><dt>{t('Errors')}</dt><dd class:rb-bad={st.failed > 0}>{st.failed}</dd></div>
        {#if st.space}<div><dt>{t('Space on the storage')}</dt><dd>{st.space.total ? t('{used} of {total}', { used: formatBytes(st.space.used), total: formatBytes(st.space.total) }) : formatBytes(st.space.used)}</dd></div>{/if}
      </dl>
      {#each st.sending as p (p.id)}
        <div class="rb-progress">
          <span>{p.camera} · {when(p.start)}</span>
          <progress max={p.size || 1} value={p.done} aria-label={t('Sending {name}', { name: p.camera })}></progress>
          <span class="rb-num">{formatBytes(p.done)} / {formatBytes(p.size)}</span>
        </div>
      {/each}
      {#if st.slowed}<p class="app-settings__note">{t('Somebody is viewing from outside, so sending is slowed down for now.')}</p>{/if}
      {#if st.state === 'full'}<p class="rb-problem">{t('Free some space there or keep fewer days. Recording on this computer is not affected.')}</p>{/if}
      {#if st.state === 'retry' && st.error}<p class="rb-problem">{t(st.error)}</p>{/if}
      {#if st.failed && st.failedError}<p class="rb-problem">{t('Last error: {error}', { error: t(st.failedError) })}</p>{/if}
      {#if st.missing}<p class="app-settings__note">{t('{count, plural, one {# event} other {# events}} had no recording on this computer, so there was no clip to send.', { count: st.missing })}</p>{/if}
    </div>
  {/if}

  <div class="vn-card vn-col rb-gap">
    <h3 class="rb-step"><span aria-hidden="true">1</span>{t('Where the video goes')}</h3>
    <p class="app-settings__note">{t('Connect a storage of yours and choose it. One storage at a time.')}</p>
    <BackupDrives info={backup} onchange={onbackup} videoDrive={on ? was.drive : ''} pick={{ value: draft.drive, onpick: (k) => (draft.drive = k) }} />
  </div>

  <div class="vn-card vn-col rb-gap">
    <h3 class="rb-step"><span aria-hidden="true">2</span>{t('What to send')}</h3>
    <div class="rb-choices">
      {#each GROUPS as g (g)}
        <label class="rb-choice" class:rb-choice--on={draft.groups.includes(g)}>
          <input type="checkbox" checked={draft.groups.includes(g)} onchange={(e) => toggle(g, e.currentTarget.checked)} />
          <span><b>{groupLabel(g)}</b><small>{groupHelp(g)}</small></span>
        </label>
      {/each}
      <label class="rb-choice" class:rb-choice--on={draft.everyday}>
        <input type="checkbox" bind:checked={draft.everyday} />
        <span><b>{groupLabel('everyday')}</b><small>{groupHelp('everyday')}</small></span>
      </label>
    </div>
    {#if draft.groups.includes('events')}
      <label class="app-inline rb-sub">
        <input type="checkbox" checked={draft.groups.includes('motion')} onchange={(e) => toggle('motion', e.currentTarget.checked)} />
        <span>{t('Plain motion too')}<small>{groupHelp('motion')}</small></span>
      </label>
    {/if}
    <div class="rb-part">
      <b class="rb-label">{t('Cameras')}</b>
      <ChannelPicker value={draft.cameras} bind:some={someCameras} onchange={(v) => (draft.cameras = v)} allNote={t('Cameras you add later are sent too.')} />
    </div>
    <div class="rb-part">
      <b class="rb-label">{t('Hours')}</b>
      <div class="vn-seg rb-seg" role="group" aria-label={t('Hours')}>
        <button type="button" aria-pressed={!draft.schedule} onclick={() => (draft.schedule = '')}>{t('All day, every day')}</button>
        <button type="button" aria-pressed={!!draft.schedule} onclick={() => (draft.schedule ||= fill('c'))}>{t('Chosen hours')}</button>
      </div>
      {#if draft.schedule}
        <WeekGrid value={draft.schedule} label={t('Hours to send')} onLabel={t('Send')} offLabel={t('Do not send')} onchange={(v) => (draft.schedule = v)} />
      {/if}
    </div>
  </div>

  <div class="vn-card">
    <h3 class="rb-step rb-step--row"><span aria-hidden="true">3</span>{t('Storage time, upload speed')}</h3>
    <div class="app-setting app-setting--first">
      <label class="app-setting__label" for="rb-keep"><b>{t('Keep on the storage')}</b><span>{t('After that VNVR deletes its own old files there, never anything else.')}</span></label>
      <select id="rb-keep" class="vn-input" bind:value={draft.keepDays}>
        {#each KEEP_DAYS.includes(draft.keepDays) ? KEEP_DAYS : [draft.keepDays, ...KEEP_DAYS] as d (d)}<option value={d}>{keepText(d)}</option>{/each}
      </select>
    </div>
    <div class="app-setting">
      <label class="app-setting__label" for="rb-max"><b>{t('Use at most')}</b><span>{t('In GB. When it is reached, the oldest files are deleted first.')}</span></label>
      <input id="rb-max" class="vn-input rb-input" type="number" min="0" max="1000000" step="1" placeholder={t('No limit (optional)')}
        value={draft.maxGB || ''} oninput={(e) => (draft.maxGB = Math.max(0, Math.floor(Number(e.currentTarget.value) || 0)))} />
    </div>
    <div class="app-setting">
      <label class="app-setting__label" for="rb-limit"><b>{t('Upload speed')}</b><span>{t('Leaves room for watching from your phone. VNVR slows down further while somebody is watching.')}</span></label>
      <select id="rb-limit" class="vn-input" bind:value={draft.limitMbps}>
        {#each LIMITS.includes(draft.limitMbps) ? LIMITS : [draft.limitMbps, ...LIMITS] as m (m)}<option value={m}>{limitText(m)}</option>{/each}
      </select>
    </div>
    {#if est}
      <div class="rb-est" aria-live="polite">
        <b>{t('Estimate')}</b>
        <dl class="rb-facts">
          <div><dt>{t('Each day')}</dt><dd>{formatBytes(perDay)}</dd></div>
          <div><dt>{t('Space needed')}</dt><dd>{est.total ? formatBytes(est.total) : t('Keeps growing')}</dd></div>
          <div><dt>{t('Average upload')}</dt><dd>{est.mbps < 0.1 ? t('under {n} Mbps', { n: 0.1 }) : `${est.mbps.toFixed(1)} Mbps`}</dd></div>
          {#if est.space?.total}<div><dt>{t('Free on the storage')}</dt><dd>{formatBytes(Math.max(0, est.space.total - est.space.used))}</dd></div>{/if}
        </dl>
        <p class="app-settings__note">{est.guessed ? t('A rough guess: this computer has not recorded enough yet to know better.') : t('Worked out from the last days recorded on this computer.')}</p>
        {#if tooBig}<p class="rb-problem">{t('This does not fit on the storage. Keep fewer days, send less, or set a limit in GB.')}</p>{/if}
        {#if tooSlow}<p class="rb-problem">{t('The upload speed is below what these cameras produce: video will wait longer and longer. Raise the speed or send less.')}</p>{/if}
      </div>
    {/if}
  </div>

  <div class="vn-card vn-col rb-gap">
    <h3 class="rb-step"><span aria-hidden="true">4</span>{t('Encryption of the recordings')}</h3>
    <div class="rb-choices rb-choices--two" role="radiogroup" aria-label={t('Encryption of the recordings')}>
      <label class="rb-choice" class:rb-choice--on={!draft.encrypt}>
        <input type="radio" name="rb-enc" checked={!draft.encrypt} onchange={() => (draft.encrypt = false)} />
        <span>
          <b>{t('Not encrypted (default)')}</b>
          <small class="rb-pro"><Check />{t('Watch the video right in the storage’s own app or website, also on your phone.')}</small>
          <small class="rb-pro"><Check />{t('No password to remember.')}</small>
          <small class="rb-con"><Minus />{t('Anyone who can open your storage account, and the company that runs it, can watch the video.')}</small>
        </span>
      </label>
      <label class="rb-choice" class:rb-choice--on={draft.encrypt}>
        <input type="radio" name="rb-enc" checked={draft.encrypt} onchange={() => (draft.encrypt = true)} />
        <span>
          <b>{t('Encrypted with a password')}</b>
          <small class="rb-pro"><Check />{t('Even if the storage account is broken into, nobody can watch without the password.')}</small>
          <small class="rb-con"><Minus />{t('The video opens only in VNVR, not in the storage’s app or website.')}</small>
          <small class="rb-con"><Minus />{t('If you lose both the password and this computer, the video cannot be opened by anyone.')}</small>
        </span>
      </label>
    </div>
    {#if draft.encrypt}
      {#if info.hasPassword && !changingPass}
        <div class="app-inline"><span class="app-settings__note">{t('A password is set.')}</span><button class="vn-btn vn-btn--ghost" onclick={() => (changingPass = true)}>{t('Change password')}</button></div>
      {:else}
        <div class="rb-pass">
          <input class="vn-input" type="password" autocomplete="new-password" aria-label={t('Encryption password')} placeholder={t('Encryption password')} bind:value={pass1} />
          <input class="vn-input" type="password" autocomplete="new-password" aria-label={t('Encryption password again')} placeholder={t('Encryption password again')} bind:value={pass2} />
        </div>
        {#if pass1 && passProblem}<p class="rb-problem">{passProblem}</p>{/if}
        <p class="app-settings__note">{t('Write the password down and keep it away from this computer.')}</p>
      {/if}
    {/if}
  </div>

  <div class="vn-col" style:gap="var(--space-2)">
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
    {#if saved && !dirty}<p class="app-settings__note" role="status">{saved}</p>{/if}
    {#if missing.length}<p class="app-settings__note">{on ? t('To save, set {missing}.', { missing: missing.join(', ') }) : t('To turn it on, set {missing}.', { missing: missing.join(', ') })}</p>{/if}
    {#if !on || dirty}
      <div class="rb-actions">
        <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy || missing.length > 0} onclick={ask}>{on ? t('Save changes') : t('Turn on recording backup')}</button>
        {#if on}<button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={reset}>{t('Discard changes')}</button>{/if}
      </div>
    {/if}
  </div>
</BackupSwitch>

<Dialog open={confirming} size="md" title={on ? t('Change recording backup?') : t('Turn on recording backup?')} onclose={() => { if (!busy) confirming = false; }}>
  <dl class="rb-sum">
    <dt>{t('Storage')}</dt><dd>{place}</dd>
    <dt>{t('Send')}</dt><dd>{sentText(draft)}</dd>
    <dt>{t('Cameras')}</dt><dd>{draft.cameras.length ? chosen.map((c) => c.name).join(', ') : t('All cameras ({count}), also ones added later', { count: chosen.length })}</dd>
    <dt>{t('Hours')}</dt><dd>{draft.schedule ? t('Chosen hours') : t('All day, every day')}</dd>
    <dt>{t('Keep')}</dt><dd>{keepText(draft.keepDays)}{draft.maxGB ? ` · ${t('at most {size}', { size: `${draft.maxGB} GB` })}` : ''}</dd>
    <dt>{t('Speed')}</dt><dd>{limitText(draft.limitMbps)}</dd>
    <dt>{t('Encryption')}</dt><dd>{draft.encrypt ? t('On') : t('Off')}</dd>
    {#if est}<dt>{t('Estimate')}</dt><dd>{t('{day} each day', { day: formatBytes(perDay) })}{est.total ? ` · ${t('{total} in all', { total: formatBytes(est.total) })}` : ''}</dd>{/if}
  </dl>
  <ul class="app-confirm-list">
    {#if !on}<li>{t('Video recorded from now on leaves this computer. Older recordings are not sent.')}</li>{/if}
    {#if draft.encrypt}
      <li><b>{t('Without the password and this computer, nobody can open the video, VNVR included.')}</b></li>
    {:else}
      <li><b>{t('The video is not encrypted: whoever gets into this storage account can watch your cameras’ recordings.')}</b></li>
    {/if}
    {#if on && was.encrypt !== draft.encrypt}<li>{t('This applies to new files. Files already sent stay as they are.')}</li>{/if}
    {#if on && changingPass && pass1}<li>{t('Files already sent open with the new password too.')}</li>{/if}
    {#if on && was.drive && was.drive !== draft.drive}<li>{t('Files already on {name} stay there and VNVR no longer deletes old ones on it. Files still waiting go to the new storage.', { name: DRIVE_NAMES[was.drive] })}</li>{/if}
    {#if est?.removes}<li><b>{t('{count, plural, one {# file} other {# files}} ({size}) on the storage are older than this allows and are deleted for good now.', { count: est.removes, size: formatBytes(est.removeBytes) })}</b></li>{/if}
    {#if draft.keepDays || draft.maxGB}<li>{t('VNVR deletes its own files there for good once they are too old, without going to the trash.')}</li>{/if}
    <li>{t('Uploading uses your internet line. A line with a data limit may cost you money.')}</li>
    {#if draft.drive === 's3'}<li>{t('The storage company may charge for space and traffic. Check its prices.')}</li>{/if}
  </ul>
  {#if unrecorded.length}
    <div class="vn-banner vn-banner--warn rb-unrec">
      <TriangleAlert />
      <div>
        <b>{t('This computer does not record {count} of these {total} cameras.', { count: unrecorded.length, total: chosen.length })}</b>
        <ul class="rb-names">{#each unrecorded as c (chanKey(c))}<li>{c.name}</li>{/each}</ul>
        {t('Clips are cut from recordings on this computer, so there is nothing to send for these cameras.')}
        <label class="app-inline rb-also">
          <input type="checkbox" bind:checked={alsoRecord} />
          <span>{t('Turn on recording on this computer for the cameras above')}</span>
        </label>
        {#if alsoRecord}
          {#if draft.everyday}
            <p class="rb-how">{t('Records all day, because everyday recordings are backed up too.')}</p>
          {:else}
            <div class="rb-how" role="radiogroup" aria-label={t('How to record')}>
              <label><input type="radio" name="rb-how" value="continuous" bind:group={recordMode} />
                <span><b>{t('Record all day (recommended)')}</b><small>{t('You can play back any moment on this computer. Only what you chose in step 2 is uploaded.')}</small></span></label>
              <label><input type="radio" name="rb-how" value="events" bind:group={recordMode} />
                <span><b>{t('Record only when something happens')}</b><small>{t('Saves disk space, but there is no video at other times, here or on the storage.')}</small></span></label>
            </div>
          {/if}
          <small>{t('Recordings take up disk space. When the disk is nearly full, the oldest ones on this computer are deleted.')}</small>
        {/if}
      </div>
    </div>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" disabled={busy} onclick={() => (confirming = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary vn-btn--lg" disabled={busy} onclick={save}>{on ? t('Save') : t('Turn on')}</button>
  {/snippet}
</Dialog>

<Dialog open={confirmOff} size="sm" title={t('Turn off recording backup?')} onclose={() => (confirmOff = false)}>
  <ul class="app-confirm-list">
    <li><b>{t('New video stays only on this computer.')}</b></li>
    {#if st.waiting}<li>{t('{count, plural, one {# file} other {# files}} still waiting are not sent.', { count: st.waiting })}</li>{/if}
    <li>{t('Files already on {name} stay. VNVR stops deleting old ones there.', { name: was.drive ? DRIVE_NAMES[was.drive] : t('the storage') })}</li>
    <li>{t('Recording on this computer goes on as before.')}</li>
  </ul>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => (confirmOff = false)}>{t('Keep it on')}</button>
    <button class="vn-btn vn-btn--danger vn-btn--lg" disabled={busy} onclick={turnOff}>{t('Turn off')}</button>
  {/snippet}
</Dialog>

<style>
  .rb-gap { gap: var(--space-3); }
  .rb-step { margin: 0; display: flex; align-items: center; gap: var(--space-3); font-size: 15px; font-weight: 600; }
  .rb-step > span { display: inline-grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 50%; background: var(--brand); color: #fff; font-size: 13px; }
  .rb-step--row { margin-bottom: var(--space-4); }
  .rb-state { display: flex; align-items: center; justify-content: space-between; gap: var(--space-4); flex-wrap: wrap; }
  .rb-actions { display: flex; align-items: center; gap: var(--space-2); flex-wrap: wrap; }
  .rb-dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--ink-subtle); margin-right: 8px; vertical-align: 1px; }
  .rb-dot--ok { background: var(--ok); }
  .rb-dot--run { background: var(--brand); }
  .rb-dot--warn { background: var(--warn); }
  .rb-dot--bad { background: var(--danger); }
  .rb-facts { margin: 0; display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: var(--space-3); }
  .rb-facts dt { font-size: 12px; color: var(--ink-muted); }
  .rb-facts dd { margin: 2px 0 0; font-size: 14px; font-weight: 500; font-variant-numeric: tabular-nums; }
  .rb-facts dd.rb-bad { color: var(--danger); }
  .rb-progress { display: grid; grid-template-columns: auto minmax(120px, 1fr) auto; align-items: center; gap: var(--space-3); font-size: 13px; }
  .rb-progress progress { width: 100%; height: 6px; accent-color: var(--brand); }
  .rb-num { color: var(--ink-muted); font-variant-numeric: tabular-nums; }
  .rb-problem { margin: 0; font-size: 13px; line-height: 18px; color: var(--danger); }
  .rb-choices { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: var(--space-2); }
  .rb-choice { display: flex; align-items: flex-start; gap: var(--space-3); padding: var(--space-3); border: 1px solid var(--line-100); border-radius: var(--radius-md); background: var(--bg-100); cursor: pointer; }
  .rb-choice:hover { border-color: var(--line-200); }
  .rb-choice--on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand) inset; }
  .rb-choice input { margin-top: 3px; accent-color: var(--brand); }
  .rb-choice > span { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
  .rb-choice b { font-size: 14px; font-weight: 500; }
  .rb-choice small { font-size: 13px; line-height: 18px; color: var(--ink-muted); }
  .rb-pro, .rb-con { display: flex; gap: 6px; }
  .rb-pro :global(svg), .rb-con :global(svg) { flex: none; width: 14px; height: 14px; margin-top: 2px; }
  .rb-pro :global(svg) { stroke: var(--ok); }
  .rb-con :global(svg) { stroke: var(--warn); }
  .rb-sub { cursor: pointer; font-size: 14px; }
  .rb-sub span { display: flex; flex-direction: column; }
  .rb-sub small { font-size: 13px; color: var(--ink-muted); }
  .rb-part { display: flex; flex-direction: column; gap: var(--space-2); padding-top: var(--space-3); border-top: 1px solid var(--line-100); }
  .rb-label { font-size: 14px; font-weight: 500; }
  .rb-seg { align-self: flex-start; }
  .rb-input { width: 220px; }
  .rb-est { margin-top: var(--space-3); padding: var(--space-4); border-radius: var(--radius-md); background: var(--bg-200); display: grid; gap: var(--space-2); }
  .rb-est > b { font-size: 14px; font-weight: 500; }
  .rb-pass { display: grid; grid-template-columns: 1fr 1fr; gap: var(--space-2); }
  .rb-sum { margin: 0; display: grid; grid-template-columns: auto 1fr; gap: 6px var(--space-4); font-size: 14px; }
  .rb-sum dt { color: var(--ink-muted); }
  .rb-sum dd { margin: 0; overflow-wrap: anywhere; }
  .rb-unrec { margin-top: var(--space-3); }
  .rb-unrec > div { flex: 1; min-width: 0; }
  .rb-names { margin: var(--space-2) 0; padding-left: 18px; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 2px var(--space-5); max-height: 190px; overflow-y: auto; overflow-wrap: anywhere; }
  .rb-also { margin-top: var(--space-2); cursor: pointer; font-weight: 500; }
  .rb-how { display: grid; gap: var(--space-2); margin: var(--space-2) 0; padding-left: 28px; }
  .rb-how label { display: flex; align-items: flex-start; gap: var(--space-2); cursor: pointer; }
  .rb-how input { margin-top: 3px; flex: none; accent-color: var(--brand); }
  .rb-how span { display: flex; flex-direction: column; }
  .rb-how b { font-weight: 500; }
  .rb-unrec small { font-size: 13px; line-height: 18px; }
  @media (max-width: 640px) { .rb-pass, .rb-progress, .rb-names { grid-template-columns: 1fr; } }
</style>
