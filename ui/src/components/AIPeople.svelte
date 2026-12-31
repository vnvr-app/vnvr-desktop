<script lang="ts">
  // Known people (N1): who VNVR may name, the
  // pictures it remembers, which cameras look for them, the ones to confirm
  // and when each was seen. Off until a camera is turned on.
  import { untrack } from 'svelte';
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { keyOf } from '../lib/wall.ts';
  import { faceReason, faceSrc, faceWarning, passerWhy, readPicture, usable } from '../lib/people.ts';
  import type { AIChannelState, AIStatus, KnownPerson, Passer, PersonActions, PeopleList, PersonSeen } from '../core/index.ts';
  import Dialog from './Dialog.svelte';
  import NotifyMissing from './NotifyMissing.svelte';
  import BellRing from '@lucide/svelte/icons/bell-ring';
  import Send from '@lucide/svelte/icons/send';
  import Users from '@lucide/svelte/icons/users';
  import UserPlus from '@lucide/svelte/icons/user-plus';
  import UserCheck from '@lucide/svelte/icons/user-check';
  import ImagePlus from '@lucide/svelte/icons/image-plus';
  import Camera from '@lucide/svelte/icons/camera';
  import Check from '@lucide/svelte/icons/check';
  import X from '@lucide/svelte/icons/x';
  import Footprints from '@lucide/svelte/icons/footprints';
  import UserX from '@lucide/svelte/icons/user-x';
  import Trash from '@lucide/svelte/icons/trash';
  import Play from '@lucide/svelte/icons/play';
  import Server from '@lucide/svelte/icons/server';
  import History from '@lucide/svelte/icons/history';
  import ShieldCheck from '@lucide/svelte/icons/shield-check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';

  let { status }: { status: AIStatus | null } = $props();

  let data = $state<PeopleList | null>(null);
  let review = $state<PersonSeen[]>([]);
  let recent = $state<Passer[]>([]);
  let minutes = $state(30);
  let history = $state<PersonSeen[]>([]);
  let more = $state(false);
  let error = $state('');
  let unsupported = $state(false);
  let busy = $state(false);

  const PAGE = 40;
  async function load() {
    const core = app.core;
    if (!core) return;
    try {
      const [l, r, h, p] = await Promise.all([core.people(), core.peopleSeen({ review: true, limit: 60 }), core.peopleSeen({ personId: app.aiPersonId || undefined, limit: PAGE }), core.peopleRecent()]);
      recent = p.recent;
      minutes = p.minutes;
      data = l;
      review = r.seen;
      history = h.seen;
      more = h.seen.length === PAGE;
      error = '';
    } catch (e) {
      if (/too old|not found|not available/i.test(String((e as Error)?.message))) unsupported = true;
      else error = errorText(e);
    }
  }
  $effect(() => {
    const core = app.core;
    if (!core) return;
    void app.aiPersonId;
    untrack(() => void load());
    return core.onPeople(() => void load());
  });
  async function older() {
    const last = history.at(-1);
    if (!app.core || !last) return;
    try {
      const r = await app.core.peopleSeen({ personId: app.aiPersonId || undefined, before: last.id, limit: PAGE });
      history = [...history, ...r.seen];
      more = r.seen.length === PAGE;
    } catch (e) {
      error = errorText(e);
    }
  }
  /** Runs a call; true when it worked. */
  async function run(f: () => Promise<unknown>): Promise<boolean> {
    busy = true;
    error = '';
    try {
      await f();
      return true;
    } catch (e) {
      error = errorText(e);
      return false;
    } finally {
      busy = false;
    }
  }

  // ---- home auto-learn ----
  let autoLearnOpen = $state(false);
  let autoLearnHours = $state(24);
  let autoLearnAgreed = $state(false);
  async function setAutoLearn(hours: number, agreed = false) {
    if (!app.core) return;
    if (await run(async () => {
      data = await app.core!.setPeopleAutoLearn(hours, agreed);
    })) {
      autoLearnOpen = false;
      autoLearnAgreed = false;
    }
  }

  // ---- add somebody ----
  let adding = $state(false);
  let name = $state('');
  let agreed = $state(false);
  let addError = $state('');
  function startAdd() {
    name = addError = '';
    agreed = false;
    adding = true;
  }
  async function add() {
    if (!app.core) return;
    busy = true;
    addError = '';
    try {
      const p = await app.core.addPerson(name, agreed);
      adding = false;
      await load();
      openId = p.id;
    } catch (e) {
      addError = errorText(e);
    } finally {
      busy = false;
    }
  }
  const taken = $derived(!!data?.people.some((p) => p.name === name.trim()));

  // ---- one person ----
  let openId = $state('');
  const person = $derived(data?.people.find((p) => p.id === openId) ?? null);
  let newName = $state('');
  let notes = $state<{ ok: boolean; text: string }[]>([]);
  // What to do when this person is seen: a draft, saved with the button.
  let act = $state<PersonActions>({ notice: false, message: false, picture: true, gapMin: 30 });
  let actNote = $state<{ ok: boolean; text: string } | null>(null);
  const actChanged = $derived(!!person && JSON.stringify(act) !== JSON.stringify(person.actions));
  const GAPS = [10, 30, 60, 240, 720];
  const gapLabel = (m: number) => (m < 60 ? t('{n} minutes', { n: m }) : t('{n} hours', { n: m / 60 }));
  async function saveActions() {
    if (!person) return;
    const id = person.id;
    actNote = null;
    if (await run(() => app.core!.setPersonActions(id, $state.snapshot(act)))) {
      actNote = { ok: true, text: t('Saved.') };
      await load();
    }
  }
  async function testActions() {
    if (!person) return;
    const id = person.id;
    actNote = null;
    await run(async () => {
      const r = await app.core!.testPersonActions(id, $state.snapshot(act));
      actNote = r.sent.length
        ? { ok: true, text: t('Test message sent to {where}. Check that it arrived.', { where: r.sent.join(', ') }) }
        : { ok: false, text: t('Nothing was sent: no notification channel is set up.') };
    });
  }
  let removing = $state<KnownPerson | null>(null);
  $effect(() => {
    void openId;
    untrack(() => {
      newName = person?.name ?? '';
      if (person) act = { ...person.actions };
      actNote = null;
      notes = [];
      shot = null;
      shotOpen = false;
    });
  });
  let picker = $state<HTMLInputElement | null>(null);

  async function send(b64: string, label: string) {
    if (!app.core || !person) return;
    const who = person.name;
    try {
      const r = await app.core.addFace(person.id, b64);
      if (r.reason) notes = [...notes, { ok: false, text: `${label}: ${faceReason(r.reason)}` }];
      else {
        const w = faceWarning(r, who);
        if (w) notes = [...notes, { ok: false, text: `${label}: ${w}` }];
      }
    } catch (e) {
      notes = [...notes, { ok: false, text: `${label}: ${errorText(e)}` }];
    }
  }
  async function pick(files: FileList | null) {
    if (!files?.length) return;
    busy = true;
    notes = [];
    for (const f of files) {
      let b64: string;
      try {
        b64 = await readPicture(f);
      } catch {
        notes = [...notes, { ok: false, text: `${f.name}: ${t('This file could not be read as a picture. Use a JPEG or PNG.')}` }];
        continue;
      }
      await send(b64, f.name);
    }
    if (picker) picker.value = '';
    busy = false;
    await load();
  }

  // From a camera: the picture as it is now, or a guided 5-angle burst.
  const cams = $derived(app.devices.filter((d) => !d.remote).flatMap((d) => d.channels.filter((c) => c.online).map((c) => ({ key: keyOf(d.id, c.index), deviceId: d.id, channel: c.index, name: `${d.name} · ${c.name}` }))));
  let shotOpen = $state(false);
  let shotCam = $state('');
  let shot = $state<string | null>(null);
  let burstStep = $state('');
  let bursting = $state(false);
  async function takeShot() {
    const c = cams.find((x) => x.key === shotCam);
    if (!app.core || !c) return;
    shot = null;
    await run(async () => {
      const s = await app.core!.snapshot(c.deviceId, c.channel);
      shot = `data:${s.mime};base64,${s.data}`;
    });
  }
  async function useShot() {
    if (!shot) return;
    busy = true;
    notes = [];
    const label = cams.find((x) => x.key === shotCam)?.name ?? '';
    await send(await readPicture(await (await fetch(shot)).blob()), label);
    busy = false;
    shot = null;
    await load();
  }
  async function burstShots() {
    const c = cams.find((x) => x.key === shotCam);
    if (!app.core || !c || !person || !data) return;
    const prompts = [
      t('Angle 1/5: Look straight at the camera'),
      t('Angle 2/5: Turn slightly left'),
      t('Angle 3/5: Turn slightly right'),
      t('Angle 4/5: Tilt chin slightly up or down'),
      t('Angle 5/5: Step back to normal door distance'),
    ];
    const targetId = person.id;
    const targetName = person.name;
    const maxSlots = data.maxFaces - person.faces.length;
    const total = Math.min(prompts.length, Math.max(0, maxSlots));
    if (!total) return;
    bursting = true;
    busy = true;
    notes = [];
    let added = 0;
    try {
      for (let i = 0; i < total; i++) {
        if (openId !== targetId || !shotOpen) break;
        burstStep = prompts[i]!;
        await new Promise((resolve) => setTimeout(resolve, 1300));
        if (openId !== targetId || !shotOpen) break;
        try {
          const s = await app.core.snapshot(c.deviceId, c.channel);
          shot = `data:${s.mime};base64,${s.data}`;
          const b64 = await readPicture(await (await fetch(shot)).blob());
          if (openId !== targetId || !shotOpen) break;
          const r = await app.core.addFace(targetId, b64);
          if (r.reason) {
            notes = [...notes, { ok: false, text: `${c.name} (#${i + 1}): ${faceReason(r.reason)}` }];
          } else {
            added++;
            const w = faceWarning(r, targetName);
            if (w) notes = [...notes, { ok: false, text: `${c.name} (#${i + 1}): ${w}` }];
          }
        } catch (e) {
          notes = [...notes, { ok: false, text: `${c.name} (#${i + 1}): ${errorText(e)}` }];
        }
      }
      notes = [...notes, { ok: added > 0, text: t('Added {added} of {total} camera pictures.', { added, total }) }];
    } finally {
      burstStep = '';
      bursting = false;
      busy = false;
      await load();
    }
  }

  // ---- cameras ----
  interface Row { deviceId: string; channel: number; name: string; state?: AIChannelState }
  const rows = $derived.by(() => {
    const by = new Map(status?.channels.map((c) => [`${c.deviceId}:${c.channel}`, c]));
    return app.devices.filter((d) => !d.remote).map((d) => ({
      id: d.id, name: d.name,
      cams: d.channels.map((c): Row => ({ deviceId: d.id, channel: c.index, name: c.name, state: by.get(`${d.id}:${c.index}`) })),
    }));
  });
  const onCams = $derived(rows.reduce((n, d) => n + d.cams.filter((c) => c.state?.enabled && c.state.knownPeople).length, 0));
  let asking = $state<Row | null>(null);
  async function setCam(r: Row, on: boolean) {
    if (await run(() => app.core!.setKnownPeople(r.deviceId, r.channel, on))) asking = null;
  }
  function viewLabel(v: AIChannelState['faceView']): string {
    return v === 'good' ? t('Sees faces well') : v === 'fair' ? t('Sees faces fairly') : t('Sees faces poorly');
  }
  function viewHint(v: AIChannelState['faceView']): string {
    return v === 'poor'
      ? t('Faces are too small or turned away here. Move the camera closer, or lower it to about head height.')
      : t('Some faces are small or turned. Pictures of the person from the side help.');
  }

  // ---- answers ----
  async function answer(s: PersonSeen, right: boolean, learn = false) {
    let warn = '';
    if (await run(async () => {
      const r = await app.core!.reviewPerson(s.id, right, learn);
      if (r.reason) warn = t('Confirmed. The picture was not remembered: {why}', { why: faceReason(r.reason) });
    })) {
      reviewNote = warn;
      await load();
    }
  }
  let reviewNote = $state('');
  /** At a busy place most passers are nobody we know: those a little alike come first, the rest on request. */
  let showAll = $state(false);
  const alike = $derived(recent.filter((p) => p.why === 'near').sort((a, b) => (b.score ?? 0) - (a.score ?? 0)));
  const others = $derived(recent.filter((p) => p.why !== 'near'));
  const passers = $derived(showAll ? [...alike, ...others] : alike);
  /** Who a passer was, as picked: passer id -> person id. */
  let who = $state<Record<number, string>>({});
  async function learn(p: Passer) {
    const id = who[p.id];
    const x = data?.people.find((y) => y.id === id);
    if (!id || !x) return;
    let note = '';
    if (await run(async () => {
      const r = await app.core!.learnPerson(p.id, id);
      note = r.reason ? t('The picture was not remembered: {why}', { why: faceReason(r.reason) }) : faceWarning(r, x.name);
    })) {
      reviewNote = note;
      await load();
    }
  }

  const timeFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { hour: '2-digit', minute: '2-digit' }));
  const dayFmt = $derived(new Intl.DateTimeFormat(currentLanguage(), { weekday: 'long', day: 'numeric', month: 'numeric' }));
  function when(iso: string): string {
    const d = new Date(iso);
    return d.toDateString() === new Date().toDateString() ? timeFmt.format(d) : `${timeFmt.format(d)}, ${dayFmt.format(d)}`;
  }
  function camera(s: { deviceId: string; channel: number }): string {
    return app.device(s.deviceId)?.channels.find((c) => c.index === s.channel)?.name ?? t('Removed camera');
  }
  const canPlay = (s: PersonSeen) => !!app.device(s.deviceId)?.channels.some((c) => c.index === s.channel);
  const play = (s: PersonSeen) => app.openPlayback(keyOf(s.deviceId, s.channel), Date.parse(s.at) - 5000);
  const avatar = (id: string) => faceSrc(data?.people.find((p) => p.id === id)?.faces[0]?.picture);
  const days = $derived.by(() => {
    const out: { day: string; items: PersonSeen[] }[] = [];
    for (const s of history) {
      const d = new Date(s.at);
      const day = d.toDateString() === new Date().toDateString() ? t('Today') : dayFmt.format(d);
      if (out.at(-1)?.day !== day) out.push({ day, items: [] });
      out.at(-1)!.items.push(s);
    }
    return out;
  });
</script>

{#if unsupported}
  <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{t('This VNVR service cannot recognise people yet. Update VNVR on this computer.')}</div></div>
{:else}
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{error}</div></div>{/if}
  {#if !data}
    {#if !error}<div class="app-ai-loading" role="status"><LoaderCircle class="app-spin" />{t('Loading…')}</div>{/if}
  {:else if app.aiPeopleTab === 'people'}
    <section class="vn-section" aria-labelledby="ppl-title">
      <div class="vn-section__head"><Users class="vn-ico--lg" /><h2 id="ppl-title">{t('Enrolment')}</h2><span class="app-spacer"></span>
        {#if data.people.length}<button class="vn-btn vn-btn--primary" disabled={data.people.length >= data.maxPeople} onclick={startAdd}><UserPlus />{t('Add person')}</button>{/if}</div>
      {#if data.people.length && !onCams}
        <div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{t('No camera looks for these people yet.')}</div>
          <button class="vn-btn vn-btn--soft" onclick={() => (app.aiPeopleTab = 'cameras')}>{t('Choose cameras')}</button></div>
      {/if}
      <div class="vn-card pp-autolearn">
        <div class="pp-log__body">
          <b class="pp-name">{t('Home Auto-Learn (Face & Same-Day Body)')}</b>
          {#if data.autoLearnUntil}
            <span class="pp-small">{t('Auto-discovering recurring faces until {when}. Confirm names and lock afterward so strangers never enroll.', { when: when(data.autoLearnUntil) })}</span>
          {:else}
            <span class="pp-small">{t('Turn on for 24–48 hours while family is home: cameras auto-cluster recurring faces, capture extra angles, and link same-day body build for daytime back-turned recognition. Locks automatically when time is up.')}</span>
          {/if}
          {#if data.bodyProfiles}
            <span class="vn-badge vn-badge--ok">{t('Remembering daytime body profile of {count} family member(s)', { count: data.bodyProfiles })}</span>
          {/if}
        </div>
        <div class="pp-actions">
          {#if data.autoLearnUntil}
            <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => void setAutoLearn(0)}>{t('Lock now')}</button>
          {:else}
            <button class="vn-btn vn-btn--soft" disabled={busy} onclick={() => { autoLearnAgreed = false; autoLearnHours = 24; autoLearnOpen = true; }}>{t('Start Home Auto-Learn')}</button>
          {/if}
        </div>
      </div>
      {#if !data.people.length}
        <div class="vn-card pp-empty">
          <UserCheck />
          <b>{t('Know who came home')}</b>
          <p>{t('Add the people of your home with a few pictures, then choose the camera at the door. VNVR writes down when it sees each of them.')}</p>
          <button class="vn-btn vn-btn--primary" onclick={startAdd}><UserPlus />{t('Add person')}</button>
        </div>
      {:else}
        <ul class="pp-grid">
          {#each data.people as p (p.id)}
            {@const n = usable(p)}
            <li>
              <button class="vn-card pp-card" onclick={() => (openId = p.id)}>
                <span class="pp-face">{#if p.faces[0]?.picture}<img src={faceSrc(p.faces[0].picture)} alt="" />{:else}<Users />{/if}</span>
                <span class="pp-card__body">
                  <b class="pp-name">{p.name}</b>
                  {#if n === 0}<span class="vn-badge vn-badge--warn">{t('Needs pictures')}</span>
                  {:else if n < data.goodFaces}<span class="vn-badge vn-badge--warn">{t('{n} of {good} pictures', { n, good: data.goodFaces })}</span>
                  {:else}<span class="vn-badge vn-badge--ok">{t('{count, plural, one {# picture} other {# pictures}}', { count: n })}</span>{/if}
                  {#if p.actions.notice || p.actions.message}<span class="pp-tells"><BellRing />{p.actions.message ? t('Sends a message when seen') : t('Shows in VNVR when seen')}</span>{/if}
                  <span class="pp-small">{p.lastSeen ? t('Last seen {when}, {camera}', { when: when(p.lastSeen.last), camera: camera(p.lastSeen) }) : t('Not seen yet')}</span>
                </span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      <p class="pp-small pp-private"><ShieldCheck />{t('Faces are compared on this computer, and the pictures are kept encrypted. People you did not add are not named. The face of somebody who looks like one of these people is kept for up to 30 days so you can answer; other faces are only shown for a few minutes and not saved.')}</p>
    </section>
  {:else if app.aiPeopleTab === 'review'}
    <section class="vn-section" aria-labelledby="ppl-review">
      <div class="vn-section__head"><UserCheck class="vn-ico--lg" /><h2 id="ppl-review">{t('To confirm')}</h2></div>
      <p class="pp-small">{t('VNVR was not sure about these. “Yes” puts it in the history. “Yes, and remember” also adds the picture, so the person is recognised better next time. After “No”, VNVR does not ask about that face again. Only the {max} most alike per person are kept, for {days} days.', { max: 8, days: 7 })}</p>
      {#if reviewNote}<div class="vn-banner vn-banner--warn" role="status"><TriangleAlert /><div>{reviewNote}</div></div>{/if}
      {#if !review.length}
        <div class="vn-card"><p class="pp-small">{t('Nothing to confirm.')}</p></div>
      {:else}
        <ul class="pp-review">
          {#each review as s (s.id)}
            <li class="vn-card">
              <div class="pp-pair">
                <figure><span class="pp-face pp-face--lg">{#if s.picture}<img data-zoom src={faceSrc(s.picture)} alt={t('Seen on the camera')} />{/if}</span><figcaption>{t('Seen on the camera')}</figcaption></figure>
                <figure><span class="pp-face pp-face--lg">{#if avatar(s.personId)}<img src={avatar(s.personId)} alt={s.name} />{:else}<Users />{/if}</span><figcaption>{s.name}</figcaption></figure>
              </div>
              <b class="pp-name">{t('Is this {name}?', { name: s.name })}</b>
              <span class="pp-small">{when(s.at)} · {camera(s)}</span>
              <div class="pp-actions">
                <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void answer(s, true, true)}><Check />{t('Yes, and remember')}</button>
                <button class="vn-btn" disabled={busy} onclick={() => void answer(s, true)}>{t('Yes')}</button>
                <button class="vn-btn" disabled={busy} onclick={() => void answer(s, false)}><X />{t('No')}</button>
                {#if canPlay(s)}<button class="vn-btn vn-btn--ghost vn-btn--icon" title={t('Open this camera in Playback')} aria-label={t('Open this camera in Playback')} onclick={() => play(s)}><Play /></button>{/if}
              </div>
            </li>
          {/each}
        </ul>
      {/if}
    </section>
    <section class="vn-section" aria-labelledby="ppl-recent">
      <div class="vn-section__head"><Footprints class="vn-ico--lg" /><h2 id="ppl-recent">{t('Just walked past, not recognised')}</h2></div>
      <p class="pp-small">{t('If this is somebody in the list, say who: VNVR learns their face from this camera’s own angle, which helps most. These are not saved and disappear after {minutes} minutes.', { minutes })}</p>
      {#if !recent.length}
        <div class="vn-card"><p class="pp-small">{onCams ? t('Nobody in the last {minutes} minutes.', { minutes }) : t('Choose a camera first.')}</p></div>
      {:else}
        <ul class="pp-review">
          {#each passers as p (p.id)}
            <li class="vn-card pp-past">
              <span class="pp-face pp-face--lg">{#if p.picture}<img data-zoom src={faceSrc(p.picture)} alt={t('Seen on the camera')} />{:else}<UserX />{/if}</span>
              <div class="pp-past__body">
                <span class="pp-small">{when(p.at)} · {camera(p)}</span>
                <b class="pp-why">{passerWhy(p, data.people.find((x) => x.id === p.likeId)?.name ?? '')}</b>
                {#if p.picture}
                  <div class="pp-actions">
                    <select class="vn-input pp-select" aria-label={t('Who is this?')} bind:value={who[p.id]}>
                      <option value={undefined}>{t('Who is this?')}</option>
                      {#each data.people as x (x.id)}<option value={x.id}>{x.name}</option>{/each}
                    </select>
                    <button class="vn-btn vn-btn--primary" disabled={busy || !who[p.id]} onclick={() => void learn(p)}><Check />{t('Remember')}</button>
                  </div>
                {/if}
              </div>
            </li>
          {/each}
        </ul>
        {#if others.length}
          <button class="vn-btn pp-more" aria-expanded={showAll} onclick={() => (showAll = !showAll)}>{showAll ? t('Hide those not like anybody') : t('Show {count} more who are not like anybody', { count: others.length })}</button>
        {/if}
      {/if}
    </section>
  {:else if app.aiPeopleTab === 'history'}
    <section class="vn-section" aria-labelledby="ppl-history">
      <div class="vn-section__head"><History class="vn-ico--lg" /><h2 id="ppl-history">{t('When they were seen')}</h2><span class="app-spacer"></span>
        <select class="vn-input pp-select" aria-label={t('Person')} bind:value={app.aiPersonId}>
          <option value="">{t('Everybody')}</option>
          {#each data.people as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
        </select></div>
      {#if !history.length}
        <div class="vn-card"><p class="pp-small">{t('Nobody was recognised yet. The log is kept for 30 days.')}</p></div>
      {:else}
        {#each days as d (d.day)}
          <h3 class="pp-day">{d.day}</h3>
          <ul class="vn-card pp-log">
            {#each d.items as s (s.id)}
              <li>
                <span class="pp-time">{timeFmt.format(new Date(s.at))}</span>
                <span class="pp-face pp-face--sm">{#if s.picture}<img data-zoom src={faceSrc(s.picture)} alt="" />{/if}</span>
                <span class="pp-log__body"><b class="pp-name">{s.name}</b><span class="pp-small">{camera(s)}{s.status === 'right' ? ` · ${t('Confirmed by you')}` : ''}</span></span>
                {#if canPlay(s)}<button class="vn-btn vn-btn--ghost" onclick={() => play(s)}><Play />{t('Watch')}</button>{/if}
              </li>
            {/each}
          </ul>
        {/each}
        {#if more}<button class="vn-btn pp-more" onclick={() => void older()}>{t('Show older')}</button>{/if}
      {/if}
    </section>
  {:else}
    <section class="vn-section" aria-labelledby="ppl-cams">
      <div class="vn-section__head"><Server class="vn-ico--lg" /><h2 id="ppl-cams">{t('Cameras that recognise people')}</h2></div>
      <p class="pp-small">{t('Choose cameras at the door that look at faces from the front, not from high above.')}</p>
      {#each rows as d (d.id)}
        <h3 class="pp-day">{d.name}</h3>
        <ul class="vn-card pp-cams">
          {#each d.cams as c (c.channel)}
            {@const on = !!c.state?.enabled && !!c.state.knownPeople}
            <li>
              <span class="pp-log__body"><b class="pp-name">{c.name}</b>
                {#if on}
                  <span class="pp-badges">
                    {#if c.state?.peopleState === 'empty'}<span class="vn-badge vn-badge--warn">{t('Nobody has pictures yet')}</span>
                    {:else if c.state?.peopleState === 'unavailable'}<span class="vn-badge vn-badge--warn">{t('The AI model in use cannot recognise people')}</span>
                    {:else if c.state?.running}<span class="vn-badge vn-badge--ok">{t('Running')}</span>
                    {:else}<span class="vn-badge vn-badge--warn">{t('Not running')}</span>{/if}
                    {#if c.state?.faceView}<span class="vn-badge {c.state.faceView === 'good' ? 'vn-badge--ok' : 'vn-badge--warn'}">{viewLabel(c.state.faceView)}</span>{/if}
                  </span>
                  {#if c.state?.faceView && c.state.faceView !== 'good'}<span class="pp-small">{viewHint(c.state.faceView)}</span>{/if}
                {/if}
              </span>
              <label class="vn-switch">
                <input type="checkbox" aria-label={t('Recognise people on {name}', { name: c.name })} checked={on} disabled={busy} onchange={(e) => {
                  const want = e.currentTarget.checked;
                  e.currentTarget.checked = on;
                  if (want) asking = c;
                  else void setCam(c, false);
                }} />
                <span class="vn-switch__track"></span>
              </label>
            </li>
          {/each}
        </ul>
      {/each}
    </section>
  {/if}
{/if}

<Dialog open={autoLearnOpen} title={t('Start Home Auto-Learn')} size="sm" onclose={() => (autoLearnOpen = false)}>
  <div class="pp-form">
    <p>{t('Cameras with Recognise People enabled will automatically cluster recurring clear faces into "Người nhà #1, #2…" during this window, then lock automatically.')}</p>
    <div class="vn-field">
      <label for="pp-auto-hours">{t('Duration')}</label>
      <select id="pp-auto-hours" class="vn-input pp-select" bind:value={autoLearnHours}>
        <option value={24}>{t('24 hours')}</option>
        <option value={48}>{t('48 hours')}</option>
      </select>
    </div>
    <p class="pp-small">{t('Security rule: night/IR alerts still require a verified face (or short 3-minute door continuity). Review and rename discovered profiles afterward.')}</p>
    <label class="pp-agree"><input type="checkbox" bind:checked={autoLearnAgreed} /><span>{t('Everyone in this home agrees to temporary auto-discovery')}</span></label>
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (autoLearnOpen = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy || !autoLearnAgreed} onclick={() => void setAutoLearn(autoLearnHours, true)}>{t('Start Auto-Learn')}</button>
  {/snippet}
</Dialog>

<Dialog open={adding} title={t('Add person')} onclose={() => (adding = false)}>
  <div class="pp-form">
    <div class="vn-field"><label for="pp-name">{t('Name used in messages')}</label>
      <input id="pp-name" class="vn-input" maxlength="40" bind:value={name} placeholder={t('For example: Daughter, Grandpa')} />
      {#if taken}<span class="vn-field__help pp-bad">{t('Somebody already has this name.')}</span>{/if}</div>
    <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>
      <b>{t('This person’s face will be remembered on this computer.')}</b>
      <ul class="pp-list">
        <li>{t('Kept: the pictures you add, until you delete them, and when and where the person was seen, for 30 days. Pictures are encrypted, only on this computer and in your own backups.')}</li>
        <li>{t('It can be wrong: brothers and sisters, masks, hats and the dark confuse it. Do not use it to open doors or as a safety device.')}</li>
        <li>{t('A face is sensitive personal data. Add only people of your home who agreed; you can delete everything at any time.')}</li>
      </ul></div></div>
    <label class="pp-agree"><input type="checkbox" bind:checked={agreed} /><span>{t('This person, or the child’s parent, agreed')}</span></label>
    {#if addError}<div class="vn-banner vn-banner--danger" role="alert"><div>{addError}</div></div>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (adding = false)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy || !agreed || !name.trim() || taken} onclick={() => void add()}>{t('Add and choose pictures')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!person} title={person?.name ?? ''} size="lg" onclose={() => (openId = '')}>
  {#if person && data}
    {@const n = usable(person)}
    <div class="pp-form">
      <section class="pp-block">
        <div class="pp-block__head"><b>{t('Pictures')}</b><span class="vn-badge {n >= data.goodFaces ? 'vn-badge--ok' : 'vn-badge--warn'}">{n} / {data.goodFaces}</span></div>
        <p class="pp-small">{t('Add at least {good}: from the front, a little from each side, with and without glasses. Clear pictures work better than many pictures.', { good: data.goodFaces })}</p>
        <ul class="pp-faces">
          {#each person.faces as f (f.id)}
            <li><span class="pp-face pp-face--lg" class:pp-face--stale={f.stale}><img src={faceSrc(f.picture)} alt={t('Picture of {name}', { name: person.name })} /></span>
              {#if f.stale}<span class="pp-small pp-bad">{t('Add again: the AI model changed')}</span>{/if}
              <button class="vn-btn vn-btn--ghost vn-btn--icon pp-del" disabled={busy} title={t('Remove this picture')} aria-label={t('Remove this picture')} onclick={() => void run(() => app.core!.removeFace(f.id)).then(load)}><X /></button></li>
          {/each}
        </ul>
        <div class="pp-actions">
          <input bind:this={picker} type="file" accept="image/jpeg,image/png,image/webp" multiple hidden onchange={(e) => void pick(e.currentTarget.files)} />
          <button class="vn-btn vn-btn--primary" disabled={busy || person.faces.length >= data.maxFaces} onclick={() => picker?.click()}>{#if busy}<LoaderCircle class="app-spin" />{:else}<ImagePlus />{/if}{t('Choose pictures')}</button>
          <button class="vn-btn" disabled={busy || !cams.length || person.faces.length >= data.maxFaces} aria-pressed={shotOpen} onclick={() => ((shotOpen = !shotOpen), (shotCam ||= cams[0]?.key ?? ''))}><Camera />{t('Take from a camera')}</button>
        </div>
        {#if shotOpen}
          <div class="pp-shot">
            <p class="pp-small">{t('Stand in front of the camera, alone, and look at it.')}</p>
            <div class="pp-actions">
              <select class="vn-input pp-select" aria-label={t('Camera')} bind:value={shotCam} onchange={() => (shot = null)}>{#each cams as c (c.key)}<option value={c.key}>{c.name}</option>{/each}</select>
              <button class="vn-btn" disabled={busy} onclick={() => void takeShot()}><Camera />{shot ? t('Take again') : t('Take picture')}</button>
              <button class="vn-btn vn-btn--primary" disabled={busy || person.faces.length >= data.maxFaces} onclick={() => void burstShots()}>{#if bursting}<LoaderCircle class="app-spin" />{:else}<Camera />{/if}{t('Capture 5 angles')}</button>
              {#if shot && !bursting}<button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => void useShot()}><Check />{t('Use this picture')}</button>{/if}
            </div>
            {#if burstStep}<p class="pp-small" role="status"><b>{burstStep}</b></p>{/if}
            {#if shot}<img class="pp-shot__img" src={shot} alt={t('The camera now')} />{/if}
          </div>
        {/if}
        {#each notes as m, i (i)}<div class="vn-banner {m.ok ? '' : 'vn-banner--warn'}" role="status">{#if m.ok}<Check />{:else}<TriangleAlert />{/if}<div>{m.text}</div></div>{/each}
      </section>
      <section class="pp-block">
        <div class="pp-block__head"><BellRing class="vn-ico--lg" /><b>{t('When {name} is seen', { name: person.name })}</b></div>
        <label class="pp-agree"><input type="checkbox" bind:checked={act.notice} /><span>{t('Show it in VNVR, under the bell')}</span></label>
        <label class="pp-agree"><input type="checkbox" bind:checked={act.message} /><span>{t('Send a message (Telegram, Zalo or webhook)')}</span></label>
        {#if act.message}
          <div class="pp-sub">
            <NotifyMissing compact onopen={() => (openId = '')} />
            <label class="pp-agree"><input type="checkbox" bind:checked={act.picture} /><span>{t('With a picture of the face')}</span></label>
            <p class="pp-small">{t('Everybody in the chats set up in Settings → Notifications sees the name, time and camera{picture}. Quiet hours set there also apply here.', { picture: act.picture ? t(', and the picture') : '' })}</p>
          </div>
        {/if}
        {#if act.notice || act.message}
          <label class="pp-gap"><span>{t('Then stay quiet about this person for')}</span>
            <select class="vn-input pp-select" bind:value={act.gapMin}>{#each GAPS as g (g)}<option value={g}>{gapLabel(g)}</option>{/each}</select></label>
        {/if}
        {#if actNote}<div class="vn-banner {actNote.ok ? '' : 'vn-banner--warn'}" role="status"><div>{actNote.text}</div></div>{/if}
        <div class="pp-actions">
          <button class="vn-btn {actChanged ? 'vn-btn--primary' : ''}" disabled={busy || !actChanged} onclick={() => void saveActions()}><Check />{t('Save')}</button>
          {#if act.message}<button class="vn-btn" disabled={busy} onclick={() => void testActions()}><Send />{t('Send a test')}</button>{/if}
        </div>
      </section>
      <section class="pp-block">
        <div class="vn-field"><label for="pp-rename">{t('Name used in messages')}</label>
          <div class="pp-actions"><input id="pp-rename" class="vn-input pp-rename" maxlength="40" bind:value={newName} />
            <button class="vn-btn" disabled={busy || !newName.trim() || newName.trim() === person.name} onclick={() => void run(() => app.core!.renamePerson(person!.id, newName)).then(load)}>{t('Save name')}</button></div></div>
        <span class="pp-small">{t('Added and agreed on {date}', { date: new Intl.DateTimeFormat(currentLanguage()).format(new Date(person.created)) })}</span>
      </section>
      {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
    </div>
  {/if}
  {#snippet footer()}
    <button class="vn-btn vn-btn--danger" onclick={() => (removing = person)}><Trash />{t('Delete person')}</button>
    <span class="app-spacer"></span>
    <button class="vn-btn vn-btn--primary" onclick={() => (openId = '')}>{t('Done')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!removing} title={t('Delete {name}?', { name: removing?.name ?? '' })} size="sm" onclose={() => (removing = null)}>
  <p>{t('Their {count, plural, one {# picture} other {# pictures}} and everything in the history about them are deleted from this computer for good. Cameras stop recognising them. Backups you already made still contain them.', { count: removing?.faces.length ?? 0 })}</p>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (removing = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--danger" disabled={busy} onclick={() => { const p = removing; if (p) void run(() => app.core!.removePerson(p.id)).then((ok) => { if (ok) { removing = null; openId = ''; void load(); } }); }}><Trash />{t('Delete person')}</button>
  {/snippet}
</Dialog>

<Dialog open={!!asking} title={t('Recognise people on {name}?', { name: asking?.name ?? '' })} onclose={() => (asking = null)}>
  <div class="pp-form">
    <p>{t('VNVR compares the face of everybody who walks past this camera with the people you added, and writes down when it sees one of them. Others are not named: a face that looks like one of them is kept for up to 30 days so you can answer, other faces are only shown for a few minutes and not saved.')}</p>
    <div class="vn-banner vn-banner--warn" role="note"><TriangleAlert /><div>
      <ul class="pp-list">
        {#if !asking?.state?.enabled}<li>{t('AI is off on this camera and will be turned on.')}</li>{/if}
        <li>{t('The camera is analysed on its main stream, which is far more work for this computer. Use one or two cameras at the door.')}</li>
        <li>{t('Tell the people who come here that the camera recognises faces.')}</li>
        <li>{t('Night, masks and hats were not tested yet. Do not rely on it for safety.')}</li>
      </ul></div></div>
    {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  </div>
  {#snippet footer()}
    <button class="vn-btn vn-btn--ghost" onclick={() => (asking = null)}>{t('Cancel')}</button>
    <button class="vn-btn vn-btn--primary" disabled={busy} onclick={() => { if (asking) void setCam(asking, true); }}>{t('Turn on')}</button>
  {/snippet}
</Dialog>

<style>
  .pp-grid, .pp-review, .pp-log, .pp-cams, .pp-faces { list-style: none; margin: 0; padding: 0; }
  .pp-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: var(--space-3); }
  .pp-card { width: 100%; height: 100%; display: flex; flex-direction: row; align-items: center; gap: var(--space-3); text-align: left; font: inherit; color: inherit; cursor: pointer; }
  .pp-card:hover { border-color: var(--brand); }
  .pp-card__body, .pp-log__body { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; min-width: 0; }
  .pp-log__body { flex: 1; }
  .pp-name { font-size: 15px; font-weight: 600; overflow-wrap: anywhere; }
  .pp-small { margin: 0; font-size: 13px; line-height: 19px; color: var(--ink-muted); }
  .pp-bad { color: var(--danger); }
  .pp-private { display: flex; gap: var(--space-2); }
  .pp-private :global(svg) { width: 16px; height: 16px; flex: none; margin-top: 1px; }
  .pp-face { flex: none; width: 64px; height: 64px; border-radius: 50%; overflow: hidden; display: grid; place-items: center; background: var(--bg-200); color: var(--ink-subtle); }
  .pp-face img { width: 100%; height: 100%; object-fit: cover; object-position: 50% 30%; display: block; }
  .pp-face--sm { width: 44px; height: 44px; }
  .pp-face--lg { width: 112px; height: 132px; border-radius: var(--radius-md); }
  .pp-face--stale { opacity: .5; }
  .pp-empty { display: flex; flex-direction: column; align-items: center; gap: var(--space-2); padding: var(--space-6, 32px); text-align: center; }
  .pp-empty :global(> svg) { width: 32px; height: 32px; color: var(--brand); }
  .pp-empty p { margin: 0 0 var(--space-2); max-width: 52ch; font-size: 14px; color: var(--ink-muted); }
  .pp-review { display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); gap: var(--space-3); }
  .pp-review > li { display: flex; flex-direction: column; gap: var(--space-2); }
  .pp-pair { display: flex; gap: var(--space-3); }
  .pp-pair figure { margin: 0; display: flex; flex-direction: column; gap: 4px; max-width: 132px; }
  .pp-pair figcaption { font-size: 12px; color: var(--ink-muted); }
  .pp-actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  .pp-tells { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; color: var(--ink-muted); }
  .pp-tells :global(svg) { width: 13px; height: 13px; color: var(--brand); }
  .pp-sub { display: flex; flex-direction: column; gap: var(--space-2); padding-left: 28px; }
  .pp-gap { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); font-size: 14px; }
  .pp-review:empty { display: none; }
  .pp-past { flex-direction: row !important; align-items: flex-start; gap: var(--space-3) !important; }
  .pp-past__body { display: flex; flex-direction: column; gap: 6px; min-width: 0; flex: 1; }
  .pp-why { font-size: 14px; font-weight: 500; line-height: 20px; }
  .pp-day { margin: var(--space-2) 0 0; font-size: 13px; font-weight: 600; color: var(--ink-muted); }
  .pp-day::first-letter { text-transform: uppercase; }
  .pp-log, .pp-cams { display: flex; flex-direction: column; padding: 0 var(--space-4); gap: 0; }
  .pp-log > li, .pp-cams > li { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3) 0; }
  .pp-log > li + li, .pp-cams > li + li { border-top: 1px solid var(--line-100); }
  .pp-time { font-family: var(--font-mono); font-size: 14px; min-width: 48px; }
  .pp-badges { display: flex; flex-wrap: wrap; gap: 6px; }
  .pp-select { width: auto; max-width: 100%; }
  .pp-more { align-self: center; }
  .pp-form { display: flex; flex-direction: column; gap: var(--space-4); }
  .pp-form p { margin: 0; }
  .pp-list { margin: 4px 0 0; padding-left: 18px; display: flex; flex-direction: column; gap: 6px; }
  .pp-agree { display: flex; align-items: center; gap: var(--space-2); font-size: 14px; font-weight: 500; }
  .pp-block { display: flex; flex-direction: column; gap: var(--space-3); }
  .pp-block + .pp-block { border-top: 1px solid var(--line-100); padding-top: var(--space-4); }
  .pp-block__head { display: flex; align-items: center; gap: var(--space-2); }
  .pp-faces { display: flex; flex-wrap: wrap; gap: var(--space-3); }
  .pp-faces > li { position: relative; max-width: 112px; }
  .pp-del { position: absolute; top: 4px; right: 4px; background: rgb(0 0 0 / .55); color: #fff; width: 28px; height: 28px; min-width: 0; padding: 0; }
  .pp-shot { display: flex; flex-direction: column; gap: var(--space-2); padding: var(--space-3); border: 1px solid var(--line-100); border-radius: var(--radius-md); }
  .pp-shot__img { width: 100%; max-width: 480px; border-radius: var(--radius-sm); }
  .pp-rename { flex: 1; min-width: 180px; width: auto; }
  .pp-autolearn { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); }
</style>
