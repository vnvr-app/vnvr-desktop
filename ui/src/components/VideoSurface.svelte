<script lang="ts" module>
  /** login: the device refused the stored user name or password; locked: it
   *  locked the account after failed logins; sealed: the video is encrypted and
   *  its password is missing or wrong. All retry slowly. */
  export type SurfaceStatus = 'connecting' | 'playing' | 'reconnecting' | 'offline' | 'login' | 'locked' | 'sealed';
</script>

<script lang="ts">
  import { paintVideo } from '../lib/paintVideo.ts';
  // One live stream in a <video>. Opens a track with live.open, plays it over
  // WebRTC (H.264) or MSE (H.265), reopens with a fresh ticket when the core
  // reports `reconnecting` or the player fails, and closes the track on unmount.
  import { onDestroy, untrack } from 'svelte';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import VideoOff from '@lucide/svelte/icons/video-off';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import { canPlayHevc, plan } from '../lib/video/codec.ts';
  import { addReport } from '../lib/video/reports.ts';
  import { decoding } from '../lib/video/decoding.svelte.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { keyOf } from '../lib/wall.ts';
  import { t } from '../lib/i18n.svelte.ts';
  import { errorText, isSealed } from '../lib/errors.ts';
  import { OPEN_TIMEOUT_MS, quickReopen, retryDelay, STEADY_MS, type RetryKind } from '../lib/video/retry.ts';
  import { app } from '../lib/app.svelte.ts';
  import { createPlayer, type Player } from '../lib/video/player.ts';
  import { CLOSED, NO_VIDEO, supportedCodecs, UNSUPPORTED } from '../lib/video/mse.ts';
  import { native, NativePlayer } from '../lib/video/native.svelte.ts';
  import { NATIVE_STEADY_MS, NativeChoice, pictureLost } from '../lib/video/native-choice.ts';
  import { refusedPort, graphics, HISTORY, route, sentNothing, SILENT_TRIES, STUCK_MS, videoReport, type VideoStep } from '../lib/video/diag.ts';
  import { updates } from '../lib/updates.svelte.ts';
  import type { PictureZoom } from '../lib/zoom.svelte.ts';
  import { saveThumbFrom, saveThumbFromVideo } from '../lib/thumbs.ts';
  import { ErrorCode, RpcError, type Codec, type LiveTicket, type StreamKind } from '../core/index.ts';

  interface Props {
    /** Plays the stream's audio. */
    sound?: boolean;
    /** Set while the open stream carries audio. */
    hasSound?: boolean;
    deviceId: string;
    channel: number;
    stream: StreamKind;
    status?: SurfaceStatus;
    codec?: Codec;
    /** 'standard' when a remote Hub sends standard quality (its plan's HD remote viewing is used up). */
    quality?: '' | 'standard';
    /** Received bitrate in kbit/s, updated every second (0 until known). */
    kbps?: number;
    /** fill stretches the picture to the tile; contain keeps its aspect ratio. */
    fit?: 'fill' | 'contain';
    /** The camera's own aspect ratio (from the main stream). The sub stream is
     *  often 4:3 or D1 even on a 16:9 camera, so 'contain' uses this, not the
     *  decoded size. */
    aspect?: number;
    /** Set to replay recordings from this RFC 3339 instant instead of live. */
    playbackStart?: string;
    /** 'computer': replay what the Hub's computer recorded, not the recorder. */
    from?: 'computer';
    /** A replay from the Hub's computer stopped after it had played: its files
     *  end at every gap. The parent goes on; nothing is opened again here. */
    onended?: () => void;
    /** Replay speed (1, 2, 4, 8). */
    speed?: number;
    /** Live only: store the first frame as this channel's last picture. */
    thumbKey?: string;
    /** The core track this surface plays, for clip recording (null between tracks). */
    track?: string | null;
    /** True once a video frame is actually on screen (status can say playing a moment earlier). */
    shown?: boolean;
    /** True once the surface holds a picture: it stays up while the video is opened again. */
    held?: boolean;
    zoom?: PictureZoom;
    /** True once a recording was given up on; the person decides what next. */
    failed?: boolean;
    /** False: the parent draws its own message for `failed`. */
    notice?: boolean;
    /** Set once a video has had no picture for a while: the text to send to the VNVR team. */
    report?: (() => string) | null;
    /** The port on which the camera turns video away (diag.refusedPort), else 0. */
    refused?: number;
    /** The device sent no video at all, several times in a row. */
    silent?: boolean;
    /** This computer cannot play H.265: 'converted' it arrives as H.264, 'sub'
     *  the SD stream plays instead, 'none' nothing can, 'compat': shown as
     *  pictures (compatibility mode), whatever the codec,
     *  'busy' too many others are being converted. A live view goes on trying.
     *  'full': too many cameras are shown as pictures already. */
    fallback?: '' | 'converted' | 'repaired' | 'sub' | 'compat' | 'none' | 'busy' | 'full';
    /** The page can be opened behind this surface: H.265 may play in the app's own player, under it. */
    under?: boolean;
  }
  let { deviceId, channel, stream, status = $bindable('connecting'), codec = $bindable(''), quality = $bindable(''), kbps = $bindable(0), fit = 'fill', aspect, playbackStart, from, onended, speed = 1, thumbKey, track = $bindable(null), shown = $bindable(false), zoom, failed = $bindable(false), notice = true, held = $bindable(false), sound = false, hasSound = $bindable(false), report = $bindable(null), fallback = $bindable(''), refused = $bindable(0), silent = $bindable(false), under = false }: Props = $props();

  /** The frame on screen as a full-size JPEG (base64, no data: prefix), or null before the first frame. */
  export function frameJpeg(): string | null {
    if (!video?.videoWidth) return null;
    const c = document.createElement('canvas');
    c.width = video.videoWidth;
    c.height = video.videoHeight;
    c.getContext('2d')!.drawImage(video, 0, 0);
    return c.toDataURL('image/jpeg', 0.92).split(',')[1] ?? null;
  }

  /** The same picture whichever player shows it. */
  export async function frame(): Promise<string | null> {
    const own = mine ?? leaving;
    if (!own || !bare) return frameJpeg();
    const c = await own.picture();
    return c?.toDataURL('image/jpeg', 0.92).split(',')[1] ?? null;
  }

  /** Seconds the picture on screen runs behind what was received. */
  export function lag(): number {
    return player?.lag?.() ?? 0;
  }

  /** When the picture on screen reached this computer; null: not known. */
  export function shownAt(): number | null {
    return (bare ? mine ?? leaving : player)?.shownAt?.() ?? null;
  }

  /** Runs the picture this far behind (ms), for the AI's boxes to be in time. */
  export function hold(ms: number): void {
    mine?.hold(ms);
  }

  // Bitrate: bytes received over the last second.
  let lastBytes = 0;
  $effect(() => {
    const id = setInterval(() => {
      const b = player?.bytesReceived?.() ?? 0;
      kbps = b >= lastBytes ? Math.round(((b - lastBytes) * 8) / 1000) : 0;
      lastBytes = b;
    }, 1000);
    return () => clearInterval(id);
  });

  /** H.265 played this long: a decoder that cannot fails at once. */
  const WORKS_MS = 10_000;
  /** Give up on a track that has not started playing after this long. */
  const START_TIMEOUT_MS = 15000;
  /** Converting is tried with the graphics hardware, then without, and each
   *  time the camera may take long to send a first picture (transcode.go). */
  const CONVERT_TIMEOUT_MS = 90_000;
  /** This many short-lived videos in a row offer the report, picture or not. */
  const UNSTABLE = 3;

  let video = $state<HTMLVideoElement>() as HTMLVideoElement;
  let player: Player | null = null;
  let box = $state<HTMLDivElement>() as HTMLDivElement;
  /** `player`, when it is the app's own. */
  let mine: NativePlayer | null = null;
  /** The one before: its last picture stays up until the next player has one. */
  let leaving: NativePlayer | null = null;
  /** The picture shows through the page: the canvas is out of the way. */
  let bare = $state(false);
  const choice = new NativeChoice();
  let trackId: string | null = null;
  let attempt = 0;
  let playingSince = 0;
  let reason = $state('');
  /** Set once a start has failed: the next live.open checks the login. */
  let check = false;
  /** The same for the next start: the video could not be decoded, it may be encrypted. */
  let doubt = false;
  /** Why the video is opened again, for the core's log. */
  let again = '';
  let generation = 0;
  let retryTimer: ReturnType<typeof setTimeout> | undefined;

  const core = app.core!;

  const key = $derived(keyOf(deviceId, channel));
  /** The user's choice for this camera; it is done as said, and a failure is told. */
  const how = $derived(decoding.of(key));
  /** Shown as pictures: chosen, or nothing else showed it here. */
  const compatMode = $derived(decoding.compat(key, stream));

  // For the report on a video that does not show (lib/video/diag.ts).
  let history: string[] = [];
  let tries = 0;
  let since = Date.now();
  let stuck = $state(false);
  /** Times in a row the video broke off soon after it started. */
  let restarts = $state(0);
  $effect(() => {
    void deviceId;
    void channel;
    void stream;
    void playbackStart;
    void speed;
    void how;
    stuck = false;
    history = [];
    tries = 0;
    restarts = 0;
  });
  // Counts across retries: only a picture, or another video, starts it again.
  $effect(() => {
    void deviceId;
    void channel;
    void stream;
    void playbackStart;
    void speed;
    void how;
    if (shown) {
      stuck = false;
      return;
    }
    since = Date.now();
    const id = setTimeout(() => (stuck = true), STUCK_MS);
    return () => clearTimeout(id);
  });

  $effect(() => {
    if (!shown) return;
    const id = setTimeout(() => decoding.steadied(key, used), STEADY_MS);
    return () => clearTimeout(id);
  });

  // H.265 chosen by the user that plays well after all: auto may use it again.
  $effect(() => {
    if (!shown || how !== 'direct') return;
    const k = key;
    const id = setTimeout(() => {
      if (player?.isHevc?.()) decoding.forget(k);
    }, WORKS_MS);
    return () => clearTimeout(id);
  });

  $effect(() => {
    if (!shown || restarts === 0) return;
    const id = setTimeout(() => (restarts = 0), STEADY_MS);
    return () => clearTimeout(id);
  });

  const stepNow = (): VideoStep => (player ? (player.step?.() ?? 'format') : 'service');

  /** What the video did so far, to copy and send; works at any time. */
  function reportText(): string {
    // Between two tries there is no player: the last failure says where.
    const last = history.at(-1)?.split(' ')[1]?.replace(':', '') as VideoStep | undefined;
    const step = player || !last ? stepNow() : last;
    const MS = window.MediaSource;
    const q = video.getVideoPlaybackQuality?.();
    return videoReport({
      version: updates.appVersion,
      userAgent: navigator.userAgent,
      gpu: graphics(),
      codecs: MS ? supportedCodecs((m) => MS.isTypeSupported(m)) : 'no MediaSource',
      connection: route(app.lookup(key).device),
      stream: used,
      codec,
      converted: converting,
      compat: compatMode,
      chosen: how,
      playback: !!playbackStart,
      step,
      status,
      attempts: tries,
      seconds: shown ? 0 : Math.round((Date.now() - since) / 1000),
      player: player?.detail?.() ?? '',
      video: `state ${video.readyState}, ${video.videoWidth}x${video.videoHeight}, at ${video.currentTime.toFixed(1)}, frames ${q?.totalVideoFrames ?? '?'}, paused ${video.paused}, error ${video.error ? `${video.error.code} ${video.error.message}` : 0}`,
      history,
    });
  }

  // A video that says it is offline has given up for now: no need to wait.
  $effect(() => {
    const due = !shown && !failed && (fallback !== 'none' || !playbackStart) && status !== 'login' && status !== 'locked' && status !== 'sealed' && (stuck || status === 'offline');
    report = due || restarts >= UNSTABLE ? reportText : null;
  });

  $effect(() => addReport(key, !!playbackStart, reportText));

  const unsubscribe = core.onStreamState((s) => {
    if (s.trackId !== trackId) return;
    if (s.state === 'playing') {
      playing();
    } else if (s.state === 'reconnecting') {
      reopen('reconnecting', '', 'the core replaced the source');
    } else if (s.state === 'offline') {
      reopen('offline');
    }
  });

  /** Streams found to be H.265 although the device did not say so. */
  const h265 = new Set<StreamKind>();
  /** Streams the core could not convert. */
  const unconverted = new Set<StreamKind>();
  /** The stream really opened. */
  let used: StreamKind = 'main';
  let converting = false;
  /** The open stream is H.264 that the core repairs. */
  let repairing = 0;

  /** Whether H.265 of this stream is to be played as it comes. */
  const playsHevc = (s: StreamKind) => how === 'direct' || (how === 'auto' && decoding.plays(key, s));
  /** The user was told that the choice does not work. */
  let told = false;

  /** Offers the way back when the user's own choice does not work here. */
  function tellChoiceFailed(): void {
    if (told || how === 'auto') return;
    told = true;
    const k = key;
    const name = app.lookup(k).channel?.name ?? '';
    if (how === 'compat') toast(t('{name}: compatibility mode does not work on this computer.', { name }), { kind: 'danger', ms: 20_000, action: { label: t('Use Auto (recommended)'), run: () => decoding.set(k, 'auto') } });
    else toast(how === 'direct' ? t('{name}: this computer cannot play its H.265 directly.', { name }) : t('{name}: its H.265 could not be converted.', { name }), {
      kind: 'danger',
      ms: 20_000,
      action: { label: t('Use Auto (recommended)'), run: () => decoding.set(k, 'auto') },
    });
  }

  const streamKey = (s: StreamKind): string => `${key}/${s}`;

  /** Whether the app's own player should take the stream wanted now. */
  function wantsOwn(): boolean {
    const found = app.lookup(key);
    // Converted was chosen for this camera: the webview has it.
    if (how === 'converted' || compatMode) return false;
    const hevc = found.channel?.[stream]?.codec === 'h265' || h265.has(stream) || native.isHevc(streamKey(stream));
    return choice.wants({ available: native.available, under, playback: !!playbackStart, remote: !!found.device?.remote, sound, hevc, avoid: native.avoids(streamKey(stream)) });
  }

  /** Opens again by another plan: what was tried cannot be shown here. */
  function replan(): void {
    teardown();
    status = 'connecting';
    void open(generation);
  }

  /** The player or the core says the H.265 of the open stream does not get through. */
  function failedH265(why = ''): void {
    check = true;
    if (why) note(why);
    if (converting || h265.has(used)) tellChoiceFailed();
    if (converting || h265.has(used)) unconverted.add(used);
    h265.add(used);
    native.sawHevc(streamKey(used));
    replan();
  }

  /**
   * The player failed: whether that was this computer's H.265 decoder, which
   * will not take the stream next time either.
   */
  function undecodable(p: Player, msg: string): boolean {
    if (converting || !p.isHevc?.()) return damaged();
    const code = msg === UNSUPPORTED ? 4 : (video.error?.code ?? 0);
    if (code !== 3 && code !== 4 && (msg === CLOSED || p.step?.() !== 'decode')) return false;
    return decoding.failed(key, used, {
      code,
      pictures: !!video.getVideoPlaybackQuality?.().totalVideoFrames,
      steady: !!playingSince && Date.now() - playingSince >= STEADY_MS,
    });
  }

  /** Whether the H.264 broke the decoder, and is to be opened repaired instead. */
  function damaged(): boolean {
    if (converting) return false;
    const steady = !!playingSince && Date.now() - playingSince >= STEADY_MS;
    if (repairing) {
      // Broken again by the decoder: the stronger repair. Anything else is
      // the camera or the network, and this one stays.
      if (steady || !video.error) return false;
      if (decoding.unrepaired(key, used)) return true;
      unrepairable = true;
      return false;
    }
    const code = video.error?.code ?? 0;
    if (code !== 3 && code !== 4) return false;
    return decoding.brokeOn(key, used, { code: 3, pictures: !!video.getVideoPlaybackQuality?.().totalVideoFrames, steady });
  }

  /** Opens the H.265 that does not decode here converted instead. */
  function convertInstead(why: string): void {
    check = true;
    if (decoding.repair(key, used)) {
      note(`${why}; repaired by the core next`);
      playingSince = 0;
      return replan();
    }
    if (how === 'direct') {
      tellChoiceFailed();
      return reopen('reconnecting', '', `${why}; H.265 as it is was chosen`);
    }
    note(`${why}; not played as it is again`);
    playingSince = 0;
    h265.add(used);
    replan();
  }

  /** Keeps a failure for the report and for the core's log. */
  function note(why: string): void {
    const step = stepNow();
    const played = playingSince ? Date.now() - playingSince : 0;
    history = [...history, `${new Date().toLocaleTimeString('en-GB')} ${step}: ${why}`].slice(-HISTORY);
    // The core logs this with the next try.
    again = `${step}: ${why}, after ${Math.round(played / 1000)} s`;
  }

  /** No repair of the H.264 helped: pictures are what is left. */
  let unrepairable = false;

  /** Shows the camera as pictures from now on; false: not to be had, or not asked of us. */
  function goCompat(why: string): boolean {
    if (compatMode || !decoding.useCompat(key, stream)) return false;
    note(`${why}; compatibility mode next`);
    doubt = true;
    playingSince = 0;
    // The effect below opens again, as pictures.
    if (decoding.tellCompat(key)) toast(t('{name}: shown in compatibility mode, without sound.', { name: app.lookup(key).channel?.name ?? '' }), { ms: 12_000 });
    return true;
  }

  /** The player broke off: whether this computer keeps failing to show the video. */
  function blind(p: Player, msg: string, why: string): boolean {
    if (compatMode || how === 'direct') return false;
    const now = decoding.broke(key, used, {
      converting,
      step: p.step?.() ?? 'format',
      closed: msg === CLOSED,
      detail: p.detail?.() ?? '',
      steady: !!playingSince && Date.now() - playingSince >= STEADY_MS,
    });
    // The webview refused the format itself: no second look needed.
    return (now || unrepairable || msg === UNSUPPORTED) && goCompat(why);
  }

  /** Times in a row that the device sent nothing (diag.sentNothing). */
  let silences = 0;
  // Only a picture ends it: the core says playing before there is one.
  $effect(() => {
    if (!shown) return;
    silences = 0;
    silent = false;
  });
  /** Times in a row that pictures (compatibility mode) could not be made. */
  let compatFailed = 0;
  /** Times in a row that no way of playing the stream worked. */
  let deadEnds = 0;
  /** The last conversion was turned down only for want of room. */
  let crowded = false;
  /** What `fallback` says once this plan shows a picture. */
  let planned: typeof fallback = '';

  function unplayable(): void {
    // Pictures, when a second round found no way either: not for want of
    // room, and not for a camera that was away for a moment.
    if (!crowded && (playbackStart || deadEnds >= 1) && goCompat('neither the video nor the converted one can be shown')) return;
    // A live tile never gives up: what stood in the way (the player starting
    // again, four other conversions, a camera away) may be gone in a moment.
    if (!playbackStart) {
      decoding.forget(key);
      h265.clear();
      unconverted.clear();
      native.retry(streamKey(stream));
      choice.reset();
      if (++deadEnds >= 2) fallback = crowded ? 'busy' : 'none';
      const why = crowded ? 'no room to convert the H.265' : 'H.265 neither decoded nor converted';
      crowded = false;
      attempt = Math.min(attempt, 4); // at most 30 s apart: it may work any moment
      return reopen('reconnecting', '', why);
    }
    // The webview does say it plays H.265: no last word, start over later.
    if (canPlayHevc()) {
      decoding.forget(key);
      h265.clear();
      unconverted.clear();
      native.retry(streamKey(stream));
      return reopen('offline', '', 'H.265 neither decoded nor converted');
    }
    teardown();
    dropLeaving();
    bare = false;
    fallback = 'none';
    status = 'offline';
    failed = true;
  }

  /** Our player failed: the webview takes the tile, unless the picture had been fine until now. */
  function ownFailed(msg: string): void {
    const played = playingSince ? Date.now() - playingSince : 0;
    if (choice.failed(played, msg)) {
      note(`${msg}, webview next`);
      playingSince = 0;
      replan();
    } else reopen('reconnecting', '', msg);
    if (!pictureLost(msg)) return;
    // Back to the still picture, not a hole in the page.
    dropLeaving();
    bare = held = false;
  }

  /** The last picture of the player before is no longer needed. */
  function dropLeaving(): void {
    leaving?.stop();
    leaving = null;
  }

  /** Plays the ticket in the app's own player. */
  async function openOwn(gen: number, ticket: LiveTicket): Promise<void> {
    codec = 'h265';
    quality = ticket.quality ?? '';
    const p = new NativePlayer(
      ticket,
      // -1: the picture's own shape, where the camera did not say.
      { box, view: () => ({ zoom: zoom?.view ?? { s: 1, x: 0, y: 0 }, aspect: fit === 'contain' ? aspect || -1 : 0 }) },
      (msg) => {
        if (gen === generation) ownFailed(msg);
      },
    );
    player = mine = p;
    try {
      await p.start();
    } catch (e) {
      if (gen === generation) ownFailed(e instanceof Error ? e.message : String(e));
      return;
    }
    if (gen !== generation) return;
    await p.show();
    if (gen !== generation) return;
    hasSound = p.hasAudio();
    bare = true;
    shown = held = true;
    dropLeaving();
    playing();
    void keepThumb(p);
  }

  /** The picture of our player as the channel's last one. */
  async function keepThumb(p: NativePlayer): Promise<void> {
    if (!thumbKey) return;
    const key = thumbKey;
    const c = await p.picture(320);
    if (c) saveThumbFrom(key, c, c.width, c.height);
  }

  async function open(gen: number): Promise<void> {
    await native.ready;
    if (gen !== generation) return;
    const own = wantsOwn();
    const found = app.lookup(key).channel;
    const next = compatMode ? { stream, transcode: false } : plan(stream, (k) => h265.has(k) || found?.[k]?.codec === 'h265', playsHevc, (k) => unconverted.has(k));
    if (!own && !next) return unplayable();
    used = own ? stream : next!.stream;
    converting = !own && next!.transcode;
    repairing = own || converting || compatMode ? 0 : decoding.repair(key, used);
    planned = compatMode ? 'compat' : used !== stream ? 'sub' : converting ? 'converted' : repairing ? 'repaired' : '';
    // Said that nothing works: that stands until there is a picture.
    if (deadEnds < 2 && !(compatMode && fallback === 'full')) fallback = planned;
    const transcode = compatMode ? { compat: true } : converting ? { transcode: true } : repairing ? { repair: repairing } : {};
    tries++;
    try {
      const opening = playbackStart
        ? core.openPlayback({ deviceId, channel, stream: used, start: playbackStart, ...(from ? { source: from } : {}), ...transcode, ...(check ? { check } : {}), ...(speed > 1 ? { speed } : {}) })
        : core.openLive({ deviceId, channel, stream: used, ...transcode, ...(check ? { check } : {}), ...(again ? { again } : {}) });
      const ticket = await within(opening, OPEN_TIMEOUT_MS);
      if (ticket === 'timeout') {
        // A track that opens after all is nobody's: close it.
        void opening.then((t) => core.closeLive(t.trackId)).catch(() => undefined);
        if (gen === generation) reopen('offline', t('The device did not answer in time.'), 'live.open did not answer');
        return;
      }
      if (gen !== generation) {
        void core.closeLive(ticket.trackId).catch(() => undefined);
        return;
      }
      trackId = ticket.trackId;
      track = trackId;
      if (own) {
        // Opened for our player, but only the webview can read it after all.
        if (ticket.webrtcUrl === '') return ownFailed('native: not a local stream');
        return void openOwn(gen, ticket);
      }
      // Asked for pictures and given video: this service cannot make them.
      if (compatMode && !ticket.compat) {
        if (how !== 'compat') return decoding.noCompat(key, stream);
        // Video it is, and the tile does not claim otherwise.
        fallback = planned = '';
        tellChoiceFailed();
      }
      if (ticket.codec === 'h265') native.sawHevc(streamKey(used));
      // H.265 that would arrive as it is: ask again, converted or another stream.
      if (ticket.codec === 'h265' && !playsHevc(used) && !ticket.converted && !compatMode) return failedH265();
      watchFirstFrame(gen);
      codec = ticket.codec;
      quality = ticket.quality ?? '';
      const p = createPlayer(ticket, video, (msg) => {
        if (gen !== generation) return;
        // The core's own words (stream/transcode.go), or the gateway's when
        // it has no H.265 to send. Sound alone means the same: the camera's
        // video is not what it said (ONVIF cannot say H.265).
        if (converting && msg.includes('stream: convert:')) {
          crowded = msg.includes('too many videos');
          return failedH265(msg);
        }
        // The repair did not even start: asking for the same again is no use.
        if (repairing && msg.includes('stream: convert:') && !msg.includes('too many videos')) {
          if (goCompat(msg)) return;
          // Not to be had: as it is again, once no repair is left.
          decoding.unrepaired(key, used);
        }
        if (!converting && !compatMode && (msg.includes('H265') || msg === NO_VIDEO) && !playsHevc(used)) return failedH265();
        if (ticket.compat && msg.includes('stream: compat:')) {
          if (msg.includes('too many videos')) fallback = 'full';
          if (how === 'compat') tellChoiceFailed();
          // Not a way out either: video again, until the user chooses.
          else if (!msg.includes('too many videos') && ++compatFailed >= 2) {
            note(msg);
            return decoding.noCompat(key, stream);
          }
        }
        const why = p.detail ? `${msg} (${p.detail()})` : msg;
        // Without a decoder the gateway has nothing to send: the choice cannot work.
        if (how === 'direct' && (msg.includes('H265') || msg === NO_VIDEO)) tellChoiceFailed();
        if (undecodable(p, msg)) return convertInstead(why);
        if (blind(p, msg, why)) return;
        reopen('reconnecting', '', why);
      }, !playbackStart);
      if (!converting && !repairing && !ticket.compat && !playbackStart) {
        p.onglued = () => {
          if (gen !== generation || !decoding.glued(key, used)) return;
          note('glued H.264; repaired by the core next');
          replan();
        };
      }
      player = p;
      const res = await within(p.start().then(() => 'ok' as const), converting || repairing || ticket.compat ? CONVERT_TIMEOUT_MS : START_TIMEOUT_MS);
      if (gen !== generation) return;
      if (res === 'timeout') {
        if (repairing && !decoding.unrepaired(key, used) && p.step?.() === 'decode' && goCompat('no repair gave a picture')) return;
        if (blind(p, '', `no video in time (${p.detail?.() ?? ''})`)) return;
        reopen('offline', t('The device did not answer in time.'), `no video in time (${p.detail?.() ?? ''})`);
        return;
      }
      if (p.isHevc?.()) {
        decoding.saw(key);
        // On record as something else, so it was not asked for converted.
        if (how === 'converted' && !converting) {
          h265.add(used);
          return replan();
        }
      }
      hasSound = p.hasAudio?.() ?? false;
      captureOnce(gen);
      if (gen !== generation) return;
      // The next opening may then use our player.
      if (!converting && p.isHevc?.()) native.sawHevc(streamKey(used));
      playing();
    } catch (e) {
      if (gen !== generation) return;
      if (player && e instanceof Error && e.message === UNSUPPORTED) {
        if (undecodable(player, e.message)) return convertInstead(e.message);
        if (blind(player, e.message, e.message)) return;
      }
      const err = RpcError.from(e);
      if (err.code === ErrorCode.DeviceAuth || err.code === ErrorCode.DeviceLocked) {
        reopen(err.code === ErrorCode.DeviceAuth ? 'login' : 'locked', errorText(e));
        return;
      }
      if (isSealed(e)) return reopen('sealed', errorText(e), err.message);
      const offline = err.code === ErrorCode.Unreachable || err.code === ErrorCode.NotFound;
      // The player's own errors reach errorText as "cannot reach the service":
      // the log keeps what really failed.
      const own = e instanceof Error && !(e instanceof RpcError) ? e.message : undefined;
      reopen(offline ? 'offline' : 'reconnecting', errorText(e), own);
    }
  }

  // One picture per opened stream, taken when the first frame is on screen.
  function captureOnce(gen: number): void {
    if (!thumbKey || playbackStart) return;
    const key = thumbKey;
    const grab = () => {
      if (gen === generation) saveThumbFromVideo(key, video);
    };
    if (video.readyState >= 2) setTimeout(grab, 300);
    else video.addEventListener('loadeddata', () => setTimeout(grab, 300), { once: true });
  }

  /** `work`, or 'timeout' after `ms`. */
  function within<T>(work: Promise<T>, ms: number): Promise<T | 'timeout'> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const late = new Promise<'timeout'>((r) => (timer = setTimeout(() => r('timeout'), ms)));
    return Promise.race([work, late]).finally(() => clearTimeout(timer));
  }

  function playing(): void {
    refused = deadEnds = compatFailed = 0;
    fallback = planned;
    status = 'playing';
    check = false;
    playingSince ||= Date.now();
  }

  // Marks the surface shown when the first decoded frame reaches the screen,
  // so the last picture can stay up until then instead of a black gap.
  function watchFirstFrame(gen: number): void {
    const up = () => {
      shown = held = true;
      if (choice.webviewPlays()) native.avoid(streamKey(stream));
      setTimeout(() => {
        if (gen === generation && status === 'playing' && !sound && native.available && choice.takeBack()) replan();
      }, NATIVE_STEADY_MS);
      // The canvas covers our player's last picture, which can go now.
      bare = false;
      requestAnimationFrame(() => requestAnimationFrame(() => gen === generation && dropLeaving()));
    };
    // Wait one more frame after the first: WebKit can report a different size
    // (sample aspect ratio applied) right after the first frame, and the video
    // stays hidden until its final size is in place, so no squeeze is seen.
    const done = () => {
      if (gen === generation && video.videoWidth) up();
    };
    const v = video as HTMLVideoElement & { requestVideoFrameCallback?: (cb: () => void) => number };
    if (v.requestVideoFrameCallback) {
      v.requestVideoFrameCallback(() => {
        v.requestVideoFrameCallback!(() => requestAnimationFrame(done));
        setTimeout(done, 400); // a paused or slow stream may not send a second frame soon
      });
    } else video.addEventListener('playing', () => setTimeout(done, 250), { once: true });
  }

  /** Tears down the current track and, unless it is time to stop, opens a new one. */
  function reopen(next: RetryKind, why = '', log = why): void {
    if (!mine && !shown) choice.webviewFailed();
    const played = playingSince ? Date.now() - playingSince : 0;
    if (played >= STEADY_MS) attempt = 0;
    restarts = played >= STEADY_MS ? 0 : restarts + 1;
    refused = refusedPort(log);
    silences = sentNothing(log) ? silences + 1 : 0;
    silent = silences >= SILENT_TRIES;
    note(played ? `${log || next} (played ${Math.round(played / 1000)} s)` : log || next);
    playingSince = 0;
    if (from && onended && played && shown) {
      teardown();
      status = 'offline';
      return onended();
    }
    const quick = quickReopen(!!playbackStart, next, played);
    const wait = retryDelay(!!playbackStart, next, attempt++);
    const delay = quick ? 0 : wait;
    teardown();
    if (delay === null) {
      reason = why;
      failed = true;
      status = next === 'reconnecting' ? 'offline' : next;
      return;
    }
    status = next;
    check = !quick;
    const gen = generation;
    retryTimer = setTimeout(() => void open(gen), delay);
  }

  function teardown(): void {
    // The last picture of the channel is the one on screen now, not the first.
    // untrack: the effect that (re)opens calls this, and must not rerun when a
    // picture appears.
    untrack(() => {
      if (shown && thumbKey && !playbackStart && !mine) saveThumbFromVideo(thumbKey, video);
    });
    shown = false;
    hasSound = false;
    generation++;
    lastBytes = 0;
    kbps = 0;
    clearTimeout(retryTimer);
    if (mine && untrack(() => bare) && !leaving) leaving = mine;
    else player?.stop();
    player = mine = null;
    if (trackId) {
      const id = trackId;
      trackId = null;
      track = null;
      shown = false;
      void core.closeLive(id).catch(() => undefined);
    }
  }

  $effect(() => {
    if (video) video.muted = !sound;
  });

  // Our player has no sound: listening moves the tile to the webview, and
  // back again. The picture stays up meanwhile.
  $effect(() => {
    void sound;
    void native.available;
    untrack(() => {
      if (player && status === 'playing' && !!mine !== wantsOwn()) replan();
    });
  });

  /** The channel last opened: another one must not keep this one's picture. */
  let openedKey = '';

  // (Re)open whenever the channel or stream changes.
  $effect(() => {
    void deviceId;
    void channel;
    void stream;
    void playbackStart;
    void speed;
    void how;
    void compatMode;
    teardown();
    if (openedKey && openedKey !== key) {
      dropLeaving();
      bare = false;
    }
    openedKey = key;
    status = 'connecting';
    untrack(start);
  });

  /** Opens from the beginning, forgetting earlier failures. */
  function start(): void {
    attempt = 0;
    playingSince = 0;
    failed = false;
    h265.clear();
    unconverted.clear();
    told = false;
    choice.reset();
    deadEnds = silences = compatFailed = 0;
    silent = false;
    unrepairable = false;
    fallback = '';
    reason = '';
    check = doubt;
    doubt = false;
    again = '';
    void open(generation);
  }

  // The password was entered, or the encryption turned off: no need to wait.
  const device = $derived(app.device(deviceId));
  const lock = $derived(device?.info.videoLock ?? '');
  $effect(() => {
    if (lock === '' || lock === 'open') untrack(() => {
      if (status !== 'sealed' || playbackStart) return;
      teardown();
      status = 'connecting';
      start();
    });
  });

  function retry(e: Event): void {
    e.stopPropagation(); // the tile under the button has its own click
    teardown();
    status = 'connecting';
    start();
  }

  // Closing the window does not unmount components: release the track anyway.
  function onPageHide() {
    teardown();
    dropLeaving();
  }

  onDestroy(() => {
    report = null;
    unsubscribe();
    teardown();
    dropLeaving();
  });
</script>

<svelte:window onpagehide={onPageHide} />

<!-- The <video> only decodes; the picture is drawn into the canvas, which
     always fills its box (see lib/paintVideo.ts). -->
<!-- svelte-ignore a11y_media_has_caption -->
<video bind:this={video} class="app-decoder" muted playsinline autoplay disablepictureinpicture></video>
<div class="app-under" bind:this={box}></div>
<canvas class="app-picture" style:opacity={(shown || held) && !bare ? null : 0} use:paintVideo={{ video, fit, aspect, view: zoom?.view }}></canvas>
{#if failed && notice}
  <div data-theme="dark" class="vn-tile__state app-tile__state--off app-tile__state--failed">
    <VideoOff />
    {#if fallback === 'none'}
      <span>{t('This computer cannot play H.265.')}</span>
      <small>{t('Set the video to H.264 in the camera settings.')}</small>
    {:else}
      <span>{t('Could not play this recording.')}</span>
      {#if reason}<small>{reason}</small>{/if}
      {#if status === 'sealed' && lock !== 'foreign' && device && app.canEditDevice(device)}
        <button class="vn-btn vn-btn--sm" onclick={(e) => { e.stopPropagation(); app.openEditDevice(deviceId); }} ondblclick={(e) => e.stopPropagation()}><KeyRound size={14} />{t('Enter password')}</button>
      {/if}
      <button class="vn-btn vn-btn--sm" onclick={retry} ondblclick={(e) => e.stopPropagation()}><RotateCcw size={14} />{t('Try again')}</button>
    {/if}
  </div>
{/if}
