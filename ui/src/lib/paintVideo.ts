// Draws a <video> into a <canvas> that always covers its box.
//
// The live and playback tiles used to show the <video> element itself. WebKit
// (the macOS webview) draws MSE and WebRTC video through its own video layer
// and sizes that layer late: when a stream starts, when a tile is maximized,
// when another camera is picked in the device list, or when a playback cell is
// enlarged, the picture showed narrower than the tile ("squeezed") for a moment
// and then stretched to fill it. Earlier fixes (object-fit, a scaleY transform
// written from a ResizeObserver, hiding until the second frame) narrowed the
// window but could not close it, because the late step is inside the engine.
//
// So the <video> stays in the DOM only as a decoder, invisible, and every frame
// is copied into a <canvas> with drawImage. A canvas is an ordinary element: CSS
// stretches it to its box like an image, with nothing to letterbox, so the
// picture fills the tile from the very first frame in every case. When the box
// changes size, the bitmap is resized and the current frame redrawn in the same
// ResizeObserver callback (after layout, before paint).


import type { View } from './zoom.svelte.ts';

export type Fit = 'fill' | 'contain';

export interface PaintOptions {
  video: HTMLVideoElement | undefined;
  /** fill stretches the picture to the box; contain keeps `aspect` (or the stream's own). */
  fit?: Fit;
  /** The camera's real aspect ratio for contain (the sub stream can be 4:3 on a 16:9 camera). */
  aspect?: number;
  /** The part to show (digital zoom); the whole picture by default. */
  view?: View;
}

type FrameVideo = HTMLVideoElement & {
  requestVideoFrameCallback?: (cb: () => void) => number;
  cancelVideoFrameCallback?: (id: number) => void;
};

const REARM_ON = ['loadstart', 'playing'] as const;

/** Largest bitmap side: past this the canvas costs memory and draws nothing sharper. */
const MAX_SIDE = 3840;

export function paintVideo(canvas: HTMLCanvasElement, initial: PaintOptions) {
  let opts = initial;
  const ctx = canvas.getContext('2d', { alpha: false, desynchronized: true }) as CanvasRenderingContext2D | null;
  let frameId = 0;
  let rafId = 0;
  let watched: FrameVideo | undefined;
  let gone = false;

  function hasFrame(v: HTMLVideoElement | undefined): v is HTMLVideoElement {
    return !!v && v.readyState >= 2 && v.videoWidth > 0 && v.videoHeight > 0;
  }

  function draw(): void {
    const v = opts.video;
    if (!ctx || !hasFrame(v)) return;
    const w = canvas.width;
    const h = canvas.height;
    const { s, x, y } = opts.view ?? { s: 1, x: 0, y: 0 };
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    if (opts.fit === 'contain') {
      const a = opts.aspect || v.videoWidth / v.videoHeight;
      let dw = w;
      let dh = w / a;
      if (dh > h) {
        dh = h;
        dw = h * a;
      }
      ctx.fillStyle = '#000';
      ctx.fillRect(0, 0, w, h);
      ctx.setTransform(s, 0, 0, s, -x * s * w, -y * s * h);
      ctx.drawImage(v, (w - dw) / 2, (h - dh) / 2, dw, dh);
    } else {
      ctx.setTransform(s, 0, 0, s, -x * s * w, -y * s * h);
      ctx.drawImage(v, 0, 0, w, h);
    }
  }

  function copy(): HTMLCanvasElement | null {
    if (!canvas.width || !canvas.height) return null;
    const c = document.createElement('canvas');
    c.width = canvas.width;
    c.height = canvas.height;
    c.getContext('2d')?.drawImage(canvas, 0, 0);
    return c;
  }

  /** Bitmap at the box's device-pixel size. Resizing clears it, so the frame is redrawn at once. */
  function resize(): void {
    const bw = canvas.clientWidth;
    const bh = canvas.clientHeight;
    if (!bw || !bh) return; // hidden (display: none): keep the last bitmap
    const dpr = window.devicePixelRatio || 1;
    let w = Math.round(bw * dpr);
    let h = Math.round(bh * dpr);
    const over = Math.max(w, h) / MAX_SIDE;
    if (over > 1) {
      w = Math.round(w / over);
      h = Math.round(h / over);
    }
    if (canvas.width !== w || canvas.height !== h) {
      // Resizing clears the bitmap. With no frame to draw (the video is being
      // opened again) the last picture is carried over, not left black.
      const last = hasFrame(opts.video) ? null : copy();
      canvas.width = w;
      canvas.height = h;
      if (last) ctx?.drawImage(last, 0, 0, w, h);
    }
    draw();
  }

  function onFrame(): void {
    if (gone) return;
    draw();
    schedule();
  }

  function schedule(): void {
    const v = watched;
    if (!v) return;
    if (v.requestVideoFrameCallback) frameId = v.requestVideoFrameCallback(onFrame);
    else rafId = requestAnimationFrame(onFrame);
  }

  function unwatch(): void {
    if (watched && frameId) watched.cancelVideoFrameCallback?.(frameId);
    if (rafId) cancelAnimationFrame(rafId);
    frameId = 0;
    rafId = 0;
    watched?.removeEventListener('loadeddata', draw);
    watched?.removeEventListener('seeked', draw);
    for (const e of REARM_ON) watched?.removeEventListener(e, rearm);
    watched = undefined;
  }

  function watch(): void {
    if (watched === opts.video) return;
    unwatch();
    watched = opts.video as FrameVideo | undefined;
    if (!watched) return;
    // A paused or seeked video sends no new frames: draw on these too.
    watched.addEventListener('loadeddata', draw);
    watched.addEventListener('seeked', draw);
    for (const e of REARM_ON) watched.addEventListener(e, rearm);
    schedule();
  }

  /**
   * Starts the frame loop afresh. A pending callback can be lost when the video
   * gets a new source or the window was hidden; the canvas would then stand
   * still while the video plays behind it.
   */
  function rearm(): void {
    if (gone || !watched) return;
    if (frameId) watched.cancelVideoFrameCallback?.(frameId);
    if (rafId) cancelAnimationFrame(rafId);
    frameId = 0;
    rafId = 0;
    draw();
    schedule();
  }

  const onvisible = () => {
    if (!document.hidden) rearm();
  };
  document.addEventListener('visibilitychange', onvisible);

  const ro = new ResizeObserver(resize);
  ro.observe(canvas);
  resize();
  watch();

  return {
    update(next: PaintOptions) {
      opts = next;
      watch();
      draw();
    },
    destroy() {
      gone = true;
      document.removeEventListener('visibilitychange', onvisible);
      ro.disconnect();
      unwatch();
    },
  };
}
