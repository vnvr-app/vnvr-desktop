<script lang="ts">
  import { paintVideo } from '../lib/paintVideo.ts';
  // Plays files recorded on this computer (recording.open gives a URL the
  // video element can seek in). Starts in the file that holds `startAt`,
  // moves on to the next file at the end of each one, and reports where it
  // is, so the timeline follows the real position across gaps.
  import { onDestroy } from 'svelte';
  import { app } from '../lib/app.svelte.ts';
  import type { LocalRecording } from '../core/index.ts';
  import type { SurfaceStatus } from './VideoSurface.svelte';

  import type { PictureZoom } from '../lib/zoom.svelte.ts';

  interface Props {
    files: LocalRecording[];
    /** RFC 3339 instant to start from. */
    startAt: string;
    speed?: number;
    status?: SurfaceStatus;
    shown?: boolean;
    /** Wall-clock position on screen (ms), null before the first frame. */
    position?: number | null;
    zoom?: PictureZoom;
  }
  let { files, startAt, speed = 1, status = $bindable('connecting'), shown = $bindable(false), position = $bindable(null), zoom }: Props = $props();

  let video = $state<HTMLVideoElement>() as HTMLVideoElement;
  let index = -1;
  let gone = false;

  /** The frame on screen as a full-size JPEG (base64, no data: prefix). */
  export function frameJpeg(): string | null {
    if (!video?.videoWidth) return null;
    const c = document.createElement('canvas');
    c.width = video.videoWidth;
    c.height = video.videoHeight;
    c.getContext('2d')!.drawImage(video, 0, 0);
    try {
      return c.toDataURL('image/jpeg', 0.92).split(',')[1] ?? null;
    } catch {
      return null; // tainted canvas
    }
  }

  async function load(i: number, offsetMs: number) {
    const f = files[i];
    if (!f || gone) {
      status = 'offline';
      return;
    }
    index = i;
    try {
      const { url } = await app.core!.openLocalRecording(f.id);
      if (gone) return;
      video.src = url;
      const seek = () => {
        video.removeEventListener('loadedmetadata', seek);
        if (offsetMs > 0) video.currentTime = offsetMs / 1000;
        video.playbackRate = speed;
        void video.play().catch(() => undefined);
      };
      video.addEventListener('loadedmetadata', seek);
    } catch {
      status = 'offline';
    }
  }

  function onTime() {
    const f = files[index];
    if (f) position = Date.parse(f.start) + video.currentTime * 1000;
  }
  function onPlaying() {
    shown = true;
    status = 'playing';
  }
  function onEnded() {
    // The next file, from its start (a gap between files is skipped).
    if (index + 1 < files.length) void load(index + 1, 0);
    else status = 'offline';
  }

  $effect(() => {
    const at = Date.parse(startAt);
    let i = files.findIndex((f) => at >= Date.parse(f.start) && at < Date.parse(f.end));
    let off = i >= 0 ? at - Date.parse(files[i].start) : 0;
    if (i < 0) {
      i = files.findIndex((f) => Date.parse(f.start) > at);
      off = 0;
    }
    void load(i, off);
  });

  $effect(() => {
    if (video) video.playbackRate = speed;
  });

  onDestroy(() => {
    gone = true;
    if (video) {
      video.removeAttribute('src');
      video.load();
    }
  });
</script>

<!-- The <video> only decodes; the picture is drawn into the canvas, which
     always fills its box (see lib/paintVideo.ts). -->
<canvas class="app-picture" use:paintVideo={{ video, view: zoom?.view }}></canvas>
<video
  bind:this={video}
  class="app-decoder"
  crossorigin="anonymous"
  muted
  playsinline
  disablepictureinpicture
  ontimeupdate={onTime}
  onplaying={onPlaying}
  onended={onEnded}
  onerror={() => (status = 'offline')}
></video>
