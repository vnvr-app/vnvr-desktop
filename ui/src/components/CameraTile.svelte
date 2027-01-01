<script lang="ts">
  import LiveGuard from './LiveGuard.svelte';
  import LoadRing from './LoadRing.svelte';
  import CopyReport from './CopyReport.svelte';
  import { untrack } from 'svelte';
  // One slot of the Live Wall: a camera (live, selected, offline, reconnecting)
  // or an empty slot that accepts a dropped channel.
  import VideoSurface, { type SurfaceStatus } from './VideoSurface.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { elapsed, savePicture, saveSnapshot, startClip, stopClip, type ClipHandle } from '../lib/snapshot.ts';
  import Circle from '@lucide/svelte/icons/circle';
  import Square from '@lucide/svelte/icons/square';
  import { loadThumb } from '../lib/thumbs.ts';
  import type { Channel, ClipBoxes, Codec, Device, StreamKind } from '../core/index.ts';
  import { dragChannel } from '../lib/drag.ts';
  import Camera from '@lucide/svelte/icons/camera';
  import Maximize2 from '@lucide/svelte/icons/maximize-2';
  import Expand from '@lucide/svelte/icons/expand';
  import Shrink from '@lucide/svelte/icons/shrink';
  import Minimize2 from '@lucide/svelte/icons/minimize-2';
  import VideoOff from '@lucide/svelte/icons/video-off';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import Plus from '@lucide/svelte/icons/plus';
  import Pin from '@lucide/svelte/icons/pin';
  import PinOff from '@lucide/svelte/icons/pin-off';
  import X from '@lucide/svelte/icons/x';
  import History from '@lucide/svelte/icons/history';
  import Mic from '@lucide/svelte/icons/mic';
  import MicOff from '@lucide/svelte/icons/mic-off';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import { tiles, type TileActions } from '../lib/tile-actions.svelte.ts';
  import { startTalk, talkErrorText, MicDenied, type Talk } from '../lib/talk.ts';
  import { decoding } from '../lib/video/decoding.svelte.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { inlinePlayback } from '../lib/inline-playback.svelte.ts';
  import ZoomControl from './ZoomControl.svelte';
  import { PictureZoom, zoomable } from '../lib/zoom.svelte.ts';
  import { clock } from '../lib/timeline.ts';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Monitor from '@lucide/svelte/icons/monitor';
  import User from '@lucide/svelte/icons/user';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import { aiCams, aiOn } from '../lib/ai-cams.svelte.ts';
  import { clipCopy, guard } from '../lib/guard.svelte.ts';

  interface Props {
    device?: Device;
    channel?: Channel;
    /** Position on the page, 1-based; shown so number keys are discoverable. */
    number: number;
    stream: StreamKind;
    selected: boolean;
    maximized: boolean;
    pinned?: boolean;
    onpin?: () => void;
    /** Takes the camera off the wall (its tile stays empty). */
    onremove?: () => void;
    channelKey: string | null;
    onselect: () => void;
    onmaximize: () => void;
    /** The second-screen window: the picture and its state, nothing to press. */
    bare?: boolean;
  }
  let { device, channel, number, stream, selected, maximized, pinned = false, onpin, onremove, channelKey, onselect, onmaximize, bare = false }: Props = $props();

  const ai = $derived(device && channel && !device.remote && !bare ? aiOn(aiCams.status, device.id, channel.index) : undefined);
  const aiText = $derived(ai?.running ? t('AI is on for this camera.') : aiCams.status?.paused ? t('Monitoring is paused.') : ai?.error || t('This camera is not being analysed right now.'));

  // One zoom for live and playback: switching between them keeps the spot.
  const zoom = new PictureZoom();
  $effect(() => {
    void channelKey;
    return () => zoom.reset();
  });
  // Back in the grid the whole picture shows again.
  $effect(() => {
    if (maximized) return () => zoom.reset();
  });

  let status = $state<SurfaceStatus>('connecting');
  let codec = $state<Codec>('');
  let kbps = $state(0);
  let quality = $state<'' | 'standard'>('');
  let shown = $state(false);
  let track = $state<string | null>(null);
  let report = $state<(() => string) | null>(null);
  let pbReport = $state<(() => string) | null>(null);
  let liveFallback = $state<'' | 'converted' | 'repaired' | 'sub' | 'compat' | 'none' | 'busy' | 'full'>('');
  /** The camera turns video away on this port. */
  let refused = $state(0);
  /** It takes the connection, or should, and sends no video. */
  let silent = $state(false);
  let pbFallback = $state<'' | 'converted' | 'repaired' | 'sub' | 'compat' | 'none' | 'busy' | 'full'>('');
  let surface = $state<{ frame(): Promise<string | null>; lag(): number; shownAt(): number | null; hold(ms: number): void } | undefined>();
  let overlay = $state<{ clipBoxes(): Promise<ClipBoxes | null> } | undefined>();
  let liveSound = $state(false);
  let pbSound = $state(false);
  let clip = $state<ClipHandle | null>(null);
  let tick = $state(Date.now());
  $effect(() => {
    if (!clip) return;
    const id = setInterval(() => (tick = Date.now()), 500);
    return () => clearInterval(id);
  });
  // A clip ends with the tile: unmount, channel change or stream change.
  $effect(() => {
    void channelKey;
    void stream;
    return () => {
      const c = untrack(() => clip);
      if (c) {
        clip = null;
        void stopClip(c);
      }
    };
  });

  // Talk to the device's speaker while the button is on.
  let talking = $state<'off' | 'opening' | 'on'>('off');
  let talk: Talk | null = null;
  let talkGen = 0;
  const canTalk = $derived(!device?.remote && !!device?.capabilities?.includes('talk'));
  function endTalk() {
    talkGen++;
    talk?.stop();
    talk = null;
    talking = 'off';
  }
  async function toggleTalk(e?: MouseEvent) {
    e?.stopPropagation();
    if (talking !== 'off') return endTalk();
    if (!device || !channel || !app.core) return;
    const gen = ++talkGen;
    talking = 'opening';
    try {
      const t2 = await startTalk(app.core, device.id, channel.index, (err) => {
        if (gen !== talkGen) return;
        talking = 'off';
        talk = null;
        toast(talkErrorText(err), { kind: 'danger' });
      });
      if (gen !== talkGen) return t2.stop();
      talk = t2;
      talking = 'on';
    } catch (err) {
      if (gen !== talkGen) return;
      talking = 'off';
      toast(err instanceof MicDenied ? t('VNVR cannot use the microphone. Allow it in the system privacy settings.') : talkErrorText(err), { kind: 'danger' });
    }
  }
  // Talk ends with the tile: unmount or another camera.
  $effect(() => {
    void channelKey;
    return () => untrack(endTalk);
  });

  let starting = false;
  async function toggleClip(e?: MouseEvent) {
    e?.stopPropagation();
    if (clip) {
      const c = clip;
      clip = null;
      await stopClip(c);
    } else if (track && !starting) {
      starting = true;
      const from = track;
      const boxes = clipCopy.on ? await overlay?.clipBoxes().catch(() => null) : null;
      if (clipCopy.on && !boxes) toast(t('This clip gets no copy with AI boxes: Monitoring is off, or the AI is not on for this camera.'));
      clip = await startClip(from, boxes ?? undefined);
      starting = false;
    }
  }
  /** Right-click shows the picture at its own aspect ratio instead of stretched. */
  const original = $derived(!!channelKey && !!app.originalAspect[channelKey]);
  /** The camera's real shape, from the main stream. */
  const aspect = $derived(channel?.main?.width && channel.main.height ? channel.main.width / channel.main.height : undefined);

  /** The camera detail's Playback tab replays this camera here. */
  const replay = $derived(!!channelKey && inlinePlayback.key === channelKey);
  let pbStatus = $state<SurfaceStatus>('connecting');
  let pbShown = $state(false);
  let pbFailed = $state(false);
  let pbSurface = $state<{ frameJpeg(): string | null } | undefined>();
  $effect(() => {
    if (replay) inlinePlayback.markShown(pbShown);
  });
  $effect(() => {
    if (replay) inlinePlayback.surface = pbSurface;
  });
  const live = $derived(!!channel?.online && !replay);
  /** The live surface keeps its last picture while it reconnects. */
  let held = $state(false);
  $effect.pre(() => {
    void channelKey;
    void live;
    untrack(() => (held = false));
  });
  /** Last picture of the channel, shown until live video plays. */
  const poster = $derived(channelKey ? loadThumb(channelKey)?.url : undefined);
  const offline = $derived(!!channel && (!channel.online || status === 'offline'));
  /** The SD stream is on screen because this computer cannot play the H.265 one. */
  const noHevc = $derived((replay ? pbFallback : liveFallback) === 'sub');
  const noHevcText = $derived(t('This computer cannot play H.265, so this camera shows in SD.'));
  const converted = $derived((replay ? pbFallback : liveFallback) === 'converted');
  const repaired = $derived((replay ? pbFallback : liveFallback) === 'repaired');
  const compat = $derived((replay ? pbFallback : liveFallback) === 'compat');
  const dataChip = $derived.by(() => {
    if (!channel) return '';
    const parts = [quality === 'standard' ? t('Standard quality') : stream === 'main' && !noHevc ? t('HD') : t('SD')];
    if (kbps > 0) parts.push(kbps >= 1000 ? `${(kbps / 1000).toFixed(1)} Mb/s` : `${kbps} kb/s`);
    return parts.join(' · ');
  });

  async function snapshot(e?: MouseEvent) {
    e?.stopPropagation();
    if (!device || !channel) return;
    // The frame on screen, full size; the device's own snapshot if none yet.
    const frame = replay ? pbSurface?.frameJpeg() : shown ? await surface?.frame() : null;
    if (frame) await savePicture(device.id, channel.index, frame);
    else await saveSnapshot(device.id, channel.index);
  }

  const listening = $derived(!!channelKey && tiles.listening === channelKey);
  const hasSound = $derived(replay ? pbSound : liveSound);
  function toggleListen(e?: MouseEvent) {
    e?.stopPropagation();
    tiles.listening = listening ? null : channelKey;
  }
  // Sound stops with its tile, and when another camera takes the whole view.
  $effect(() => {
    const key = channelKey;
    return () => untrack(() => {
      if (tiles.listening === key) tiles.listening = null;
    });
  });
  $effect(() => {
    if (app.maximized && app.maximized !== channelKey && untrack(() => listening)) tiles.listening = null;
  });

  // Maximized: the detail's tab row drives these, so they are always in sight.
  // With the panel closed the picture keeps its own buttons.
  const barred = $derived(maximized && !app.fullscreen && app.inspectorOpen);
  $effect(() => {
    if (!maximized) return;
    const actions: TileActions = {
      get online() { return !offline; },
      get listening() { return listening; },
      get hasSound() { return hasSound; },
      toggleListen: () => toggleListen(),
      get canTalk() { return canTalk; },
      get talking() { return talking; },
      toggleTalk: () => void toggleTalk(),
      snapshot: () => void snapshot(),
      get recording() { return !!clip; },
      get canRecord() { return !!clip || (!!track && shown); },
      toggleClip: () => void toggleClip(),
      get recorded() { return clip ? elapsed(tick - clip.at) : ''; },
    };
    tiles.current = actions;
    return () => untrack(() => {
      if (tiles.current === actions) tiles.current = null;
    });
  });

  // Report the playback state so the right panel can show it.
  const owner = {};
  $effect(() => {
    const key = channelKey;
    if (!key || !channel) return;
    app.setLiveStatus(key, !channel.online ? 'offline' : status, owner);
    return () => app.setLiveStatus(key, null, owner);
  });

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Enter' && e.target === e.currentTarget) {
      e.preventDefault();
      onmaximize();
    }
  }
  // Hub: someone on a paired device is watching this camera. Client: the camera is another Hub's.
  const viewers = $derived(channel && device ? app.remoteViewers(device.id, channel.index) : []);
  const viewersText = $derived(viewers.map((v) => v.name).join(', '));
</script>

{#if channel && device}
  <div
    class="vn-tile app-tile"
    class:vn-tile--selected={selected}
    class:vn-tile--offline={offline}
    class:vn-tile--remote={viewers.length > 0}
    class:app-zoom={zoom.on && maximized}
    use:zoomable={{ zoom, free: maximized }}
    use:dragChannel={{ key: maximized || bare ? null : channelKey, label: channel.name }}
    role="button"
    tabindex="0"
    aria-pressed={selected}
    aria-label={t('{name}, channel {channel}', { name: channel.name, channel: channel.index })}
    onclick={onselect}
    ondblclick={onmaximize}
    oncontextmenu={(e) => {
      e.preventDefault();
      if (channelKey && !bare) app.toggleOriginalAspect(channelKey);
    }}
    title={bare ? undefined : original ? t('Right-click to stretch to the tile') : t('Right-click to show the original aspect ratio')}
    onkeydown={onKey}
  >
    {#if live && poster && !shown && !held}
      <img decoding="sync" class="app-tile__poster" class:vn-video--aspect={original && !!aspect} style:--a={aspect} src={poster} alt="" style:object-fit={original && !aspect ? 'contain' : 'fill'} />
    {/if}
    {#if live}
      {#key `${device.id}:${channel.index}`}
        <VideoSurface deviceId={device.id} channel={channel.index} {stream} fit={original ? 'contain' : 'fill'} {aspect} thumbKey={channelKey ?? undefined} {zoom} bind:this={surface} bind:status bind:codec bind:quality bind:kbps bind:shown bind:held bind:track sound={listening} bind:hasSound={liveSound} bind:report bind:fallback={liveFallback} bind:refused bind:silent under />
      {/key}
    {/if}

    {#if replay}
      {#if inlinePlayback.playStart}
        {#key `${inlinePlayback.playStart}|${inlinePlayback.speed}|${stream}`}
          <VideoSurface deviceId={device.id} channel={channel.index} {stream} speed={inlinePlayback.speed} playbackStart={inlinePlayback.playStart} fit={original ? 'contain' : 'fill'} {aspect} {zoom} bind:this={pbSurface} bind:status={pbStatus} bind:shown={pbShown} bind:failed={pbFailed} sound={listening} bind:hasSound={pbSound} bind:report={pbReport} bind:fallback={pbFallback} />
        {/key}
        {#if !pbShown && !pbFailed}<div data-theme="dark" class="vn-tile__state app-tile__state--busy"><LoadRing label={t('Connecting…')} /></div>{/if}
      {:else if inlinePlayback.still}
        <img class="app-pb__still" style:transform={zoom.css} src="data:image/jpeg;base64,{inlinePlayback.still}" alt="" />
      {:else}
        <div data-theme="dark" class="vn-tile__state"><History /><span>{inlinePlayback.searching ? t('Searching recordings…') : inlinePlayback.recs.length ? t('Click the timeline to play.') : t('No recordings on this day.')}</span></div>
      {/if}
    {:else if liveFallback === 'full' && status !== 'playing'}
      <div data-theme="dark" class="vn-tile__state app-tile__state--off"><VideoOff /><span>{t('Too many cameras are in compatibility mode.')}</span><small>{t('Show fewer of them at once. This one is tried again.')}</small></div>
    {:else if liveFallback === 'busy'}
      <div data-theme="dark" class="vn-tile__state app-tile__state--off"><VideoOff /><span>{t('Too many H.265 cameras are being converted at once.')}</span><small>{t('Show fewer cameras at once.')}</small></div>
    {:else if liveFallback === 'none'}
      <div data-theme="dark" class="vn-tile__state app-tile__state--off"><VideoOff /><span>{t('This computer cannot play H.265.')}</span><small>{t('Set the video to H.264 in the camera settings.')}</small></div>
    {:else if refused && status !== 'playing'}
      <div data-theme="dark" class="vn-tile__state app-tile__state--off"><VideoOff /><span>{t('The camera refuses the video connection (port {port}).', { port: refused })}</span><small>{t('Turn on RTSP in the camera or recorder, on this port.')}</small></div>
    {:else if silent && status !== 'playing' && !offline}
      <div data-theme="dark" class="vn-tile__state app-tile__state--off"><VideoOff /><span>{t('The device sends no video.')}</span><small>{maximized ? t('It may be busy or out of connections. Close other apps that watch it, or restart it. VNVR keeps trying.') : t('It may be busy or out of connections.')}</small></div>
    {:else if offline}
      <div data-theme="dark" class="vn-tile__state app-tile__state--off"><VideoOff /><span>{t('Signal lost')}</span></div>
    {:else if status === 'login' || status === 'locked'}
      <div data-theme="dark" class="vn-tile__state app-tile__state--login"><KeyRound /><span>{status === 'login' ? t('Wrong user name or password.') : t('The device has locked this account.')}</span><small>{t('Edit the camera to enter its login.')}</small></div>
    {:else if status === 'sealed'}
      {@const lock = device.info.videoLock}
      <div data-theme="dark" class="vn-tile__state app-tile__state--login app-tile__state--sealed"><KeyRound />
        {#if lock === 'foreign'}
          <span>{t('This device encrypts its video in a way VNVR cannot open.')}</span><small>{t("Turn that encryption off in the device's settings.")}</small>
        {:else}
          <span>{lock === 'wrong' ? t('The stream encryption password is wrong.') : t('This device encrypts its video.')}</span>
          {#if app.canEditDevice(device)}
            <button class="vn-btn vn-btn--sm" onclick={(e) => { e.stopPropagation(); app.openEditDevice(device.id); }} ondblclick={(e) => e.stopPropagation()}>{t('Enter password')}</button>
          {:else}
            <small>{t('Enter its stream encryption password on the Hub.')}</small>
          {/if}
        {/if}
      </div>
    {:else if status === 'reconnecting' || status === 'connecting' || (status === 'playing' && !shown)}
      <!-- One ring for both, so the count does not start over between them. -->
      {@const again = status === 'reconnecting'}
      <div data-theme="dark" class="vn-tile__state {again ? 'app-tile__state--retry' : 'app-tile__state--busy'}"><LoadRing label={again ? t('Reconnecting…') : t('Connecting…')} /></div>
    {/if}

    {#if (maximized || (guard.on && ai && !app.maximized)) && !bare && !replay && !offline && channelKey && !device.remote}
      <LiveGuard bind:this={overlay} grid={!maximized} deviceId={device.id} channel={channel.index} fit={original ? aspect : undefined} transform={zoom.css} lag={() => surface?.lag() ?? 0} shownAt={() => surface?.shownAt() ?? null} hold={(ms) => surface?.hold(ms)} />
    {/if}

    <div class="vn-tile__top">
      {#if app.tileInfo}<span class="vn-chip app-tile__name"><span class="app-tile__num" aria-hidden="true">{number}</span><span>{channel.name}</span></span>{/if}
      <span class="app-spacer"></span>
      {#if ai}<span class="vn-chip app-tile__ai" class:app-tile__ai--idle={!ai.running} role="img" aria-label={aiText} title={aiText}><ScanSearch size={12} /><span class="app-tile__ai-text">AI</span></span>{/if}
      {#if pinned}<span class="vn-chip app-tile__pin" title={t('Pinned')}><Pin size={12} /></span>{/if}
      {#if original}<span class="vn-chip vn-chip--data">{t('Original')}</span>{/if}
      {#if noHevc}<span class="vn-chip vn-chip--data" title={noHevcText}>{t('No H.265')}</span>{/if}
      {#if compat}<span class="vn-chip vn-chip--data" title={t('Compatibility mode: the camera is shown as pictures, without sound.')}>{t('Compatibility')}</span>{/if}
      {#if app.tileInfo && repaired}<span class="vn-chip vn-chip--data" title={t('The camera sends H.264 that this computer cannot play as it is, so VNVR repairs it.')}>H264c</span>{/if}
      {#if app.tileInfo && converted}<span class="vn-chip vn-chip--data" title={channelKey && decoding.of(channelKey) === 'converted' ? t('Converted from H.265, as chosen for this camera.') : t('This computer cannot play H.265, so VNVR converts it. This uses more processor power.')}>H265c</span>{/if}
      <!-- One state top-right: who is watching through this Hub, else LIVE. -->
      {#if replay}
        {@const at = inlinePlayback.position}
        <span class="vn-badge app-tile__replay">{t('PLAYBACK')}{maximized && at !== null ? ` · ${clock(at)}` : ''}</span>
      {:else if viewers.length}
        <span data-theme="dark" class="vn-chip app-tile__viewers" role="img" aria-label={t('Viewed remotely by {names}', { names: viewersText })} title={t('Viewed remotely by {names}', { names: viewersText })}><User size={13} />{#if viewers.length > 1}{viewers.length}{/if}</span>
      {:else if app.tileInfo && status === 'playing' && !offline}
        <span class="vn-badge vn-badge--live app-tile__live" title={device.remote ? t('Through the Hub {name}', { name: device.remote.hubName }) : t('LIVE')}><span class="app-tile__live-text">{t('LIVE')}</span></span>
      {/if}
      {#if replay ? pbReport : report}<CopyReport report={(replay ? pbReport : report)!} />{/if}
    </div>
    <div class="vn-tile__bottom">
      {#if app.tileInfo}<span class="vn-chip vn-chip--data" title={quality === 'standard' ? t('The Hub has used this month\'s HD remote viewing. The Hub owner can upgrade to VNVR Cloud for HD.') : undefined}>{dataChip}</span>{/if}
      {#if !bare}<span class="app-tile__actions">
        {#if talking === 'on'}<span class="vn-chip app-tile__rec"><span class="app-pb__rec-dot"></span>{t('Talking')}</span>{/if}
        {#if maximized || zoom.on}<ZoomControl {zoom} free={maximized} />{/if}
        {#if clip}<span class="vn-chip app-tile__rec"><span class="app-pb__rec-dot"></span>REC {elapsed(tick - clip.at)}</span>{/if}
        {#if channelKey}
          <button
            class="app-tile__btn app-tile__btn--text"
            title={stream === 'main' ? t('Switch to SD (sub stream, lower resolution)') : t('Switch to HD (main stream, full resolution)')}
            aria-label={stream === 'main' ? t('Switch to SD (sub stream, lower resolution)') : t('Switch to HD (main stream, full resolution)')}
            onclick={(e) => { e.stopPropagation(); if (noHevc) toast(noHevcText); else app.setStream(channelKey, stream === 'main' ? 'sub' : 'main'); }}
          >{stream === 'main' && !noHevc ? t('HD') : t('SD')}</button>
          <!-- Maximized, the detail below has a Playback tab. -->
          {#if !barred}
            <button class="app-tile__btn" title={t('Open this camera in Playback')} aria-label={t('Playback')} onclick={(e) => { e.stopPropagation(); app.openPlayback(channelKey); }}><History size={14} /></button>
          {/if}
        {/if}
        {#if !device.remote}
          <button class="app-tile__btn" title={t('Edit the name, address and login of {name}', { name: device.name })} aria-label={t('Edit {name}', { name: device.name })} onclick={(e) => { e.stopPropagation(); app.openEditDevice(device.id); }}><Pencil size={14} /></button>
        {/if}
        {#if !offline && !barred}
          <button class="app-tile__btn" class:app-tile__btn--on={listening} disabled={!hasSound && !listening} title={listening ? t('Turn sound off') : hasSound ? t('Listen to the camera') : t('This stream has no sound. Try HD, or turn audio on for the camera.')} aria-label={listening ? t('Turn sound off') : t('Listen to the camera')} aria-pressed={listening} onclick={toggleListen}>
            {#if listening}<Volume2 size={14} />{:else}<VolumeX size={14} />{/if}
          </button>
          {#if canTalk}
            <button class="app-tile__btn" class:app-tile__btn--rec={talking !== 'off'} title={talking === 'off' ? t('Talk to the camera') : t('Stop talking')} aria-label={talking === 'off' ? t('Talk to the camera') : t('Stop talking')} aria-pressed={talking !== 'off'} onclick={toggleTalk}>
              {#if talking === 'opening'}<LoaderCircle size={14} class="app-spin" />{:else if talking === 'on'}<Mic size={14} />{:else}<MicOff size={14} />{/if}
            </button>
          {/if}
          <button class="app-tile__btn" title={t('Snapshot')} aria-label={t('Snapshot')} onclick={snapshot}><Camera size={14} /></button>
          {#if clip}
            <button class="app-tile__btn app-tile__btn--rec" title={t('Stop recording')} aria-label={t('Stop recording')} onclick={toggleClip}><Square size={13} /></button>
          {:else}
            <button class="app-tile__btn app-tile__btn--record" title={t('Record')} aria-label={t('Record')} onclick={toggleClip} disabled={!track || !shown}><Circle size={14} /></button>
          {/if}
        {/if}
        {#if onpin && !maximized}
          <button class="app-tile__btn" title={pinned ? t('Unpin') : t('Pin to the top')} aria-label={pinned ? t('Unpin') : t('Pin to the top')} aria-pressed={pinned} onclick={(e) => { e.stopPropagation(); onpin(); }}>
            {#if pinned}<PinOff size={14} />{:else}<Pin size={14} />{/if}
          </button>
        {/if}
        {#if channelKey}
          <button class="app-tile__btn" title={t('Open in a separate window for a second screen')} aria-label={t('Second screen')} onclick={(e) => { e.stopPropagation(); void app.openMonitor({ kind: 'camera', key: channelKey }); }}><Monitor size={14} /></button>
        {/if}
        <button
          class="app-tile__btn"
          title={maximized ? t('Back to the grid (Esc)') : t('Maximize (Enter)')}
          aria-label={maximized ? t('Back to the grid') : t('Maximize')}
          onclick={(e) => {
            e.stopPropagation();
            onmaximize();
          }}
        >
          {#if maximized}<Minimize2 size={14} />{:else}<Maximize2 size={14} />{/if}
        </button>
        {#if onremove && !maximized}
          <button class="app-tile__btn" title={t('Take off the wall')} aria-label={t('Take off the wall')} onclick={(e) => { e.stopPropagation(); onremove(); }}><X size={14} /></button>
        {/if}
        {#if maximized && channelKey}
          <button
            class="app-tile__btn"
            title={app.fullscreen ? t('Exit full screen (Esc)') : t('Full screen (F)')}
            aria-label={app.fullscreen ? t('Exit full screen') : t('Full screen')}
            aria-pressed={app.fullscreen}
            onclick={(e) => {
              e.stopPropagation();
              app.toggleFullscreen(channelKey);
            }}
          >
            {#if app.fullscreen}<Shrink size={14} />{:else}<Expand size={14} />{/if}
          </button>
        {/if}
      </span>{/if}
    </div>
  </div>
{:else}
  <div
    class="vn-tile app-tile app-tile--empty"
    role="region"
    aria-label={t('Empty tile {number}', { number })}
  >
    {#if !bare}<div class="vn-tile__state"><Plus /><span>{t('Drag a camera here')}</span><small>{t('or click one in the device list')}</small></div>{/if}
  </div>
{/if}
