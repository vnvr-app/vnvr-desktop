// Digital zoom of a picture (live, playback, event). The picture is cropped
// when it is painted (paintVideo.ts), so detail comes from the full frame and
// not from the tile's already scaled bitmap. A still <img> uses `css`.
//
// Gestures (use:zoomable on the tile): the wheel zooms at the pointer and
// dragging moves the picture where they mean nothing else (`free`: one camera
// alone, playback). On the wall, where the wheel scrolls and dragging moves
// tiles, both need Ctrl/Cmd. A trackpad pinch always zooms.

export const MAX_ZOOM = 10;
const STEP = 1.5;

/** s: scale; x, y: the visible part's top-left corner, as fractions of the whole. */
export interface View {
  s: number;
  x: number;
  y: number;
}
const WHOLE: View = { s: 1, x: 0, y: 0 };

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

/** Changes the scale to s while the point at (fx, fy) of the box stays put. */
export function zoomAt(v: View, s: number, fx: number, fy: number): View {
  s = clamp(s, 1, MAX_ZOOM);
  if (s < 1.01) return WHOLE;
  return place(s, v.x + fx / v.s - fx / s, v.y + fy / v.s - fy / s);
}

/** Moves the picture by a fraction of the box. */
export function panBy(v: View, dx: number, dy: number): View {
  return place(v.s, v.x - dx / v.s, v.y - dy / v.s);
}

function place(s: number, x: number, y: number): View {
  const max = 1 - 1 / s;
  return { s, x: clamp(x, 0, max), y: clamp(y, 0, max) };
}

export class PictureZoom {
  view = $state.raw<View>(WHOLE);
  readonly on = $derived(this.view.s > 1);
  /** transform for an <img> that fills the box (transform-origin 0 0). */
  readonly css = $derived(this.view.s > 1 ? `scale(${this.view.s}) translate(${-this.view.x * 100}%, ${-this.view.y * 100}%)` : 'none');

  in = () => (this.view = zoomAt(this.view, this.view.s * STEP, 0.5, 0.5));
  out = () => (this.view = zoomAt(this.view, this.view.s / STEP, 0.5, 0.5));
  reset = () => (this.view = WHOLE);
}

export const isMac = typeof navigator !== 'undefined' && /mac/i.test(navigator.platform);
export const zoomKey = isMac ? '⌘' : 'Ctrl';

interface Options {
  zoom: PictureZoom;
  free?: boolean;
}

/** WebKit's trackpad pinch. */
type GestureEvent = MouseEvent & { scale: number };

export function zoomable(node: HTMLElement, initial: Options) {
  let opts = initial;
  let pan: { id: number; x: number; y: number; moved: boolean } | null = null;
  /** The click that ends a pan is not a click on the tile. */
  let swallow = false;
  let pinch = 1;

  const held = (e: MouseEvent) => e.ctrlKey || e.metaKey;
  const at = (e: MouseEvent): [number, number] => {
    const r = node.getBoundingClientRect();
    return [clamp((e.clientX - r.left) / r.width, 0, 1), clamp((e.clientY - r.top) / r.height, 0, 1)];
  };
  const take = (e: Event) => {
    e.preventDefault();
    e.stopPropagation();
  };

  function onWheel(e: WheelEvent) {
    const z = opts.zoom;
    if (!held(e) && (!opts.free || !e.deltaY || (!z.on && e.deltaY > 0))) return;
    take(e);
    const px = e.deltaY * (e.deltaMode === 1 ? 16 : 1);
    z.view = zoomAt(z.view, z.view.s * Math.exp(-clamp(px, -100, 100) / 250), ...at(e));
  }
  function onDown(e: PointerEvent) {
    swallow = false;
    if (e.button !== 0 || !opts.zoom.on || !(held(e) || opts.free)) return;
    if ((e.target as Element).closest('button, input, a')) return;
    pan = { id: e.pointerId, x: e.clientX, y: e.clientY, moved: false };
  }
  function onMove(e: PointerEvent) {
    if (!pan || e.pointerId !== pan.id) return;
    const dx = e.clientX - pan.x;
    const dy = e.clientY - pan.y;
    if (!pan.moved) {
      if (Math.hypot(dx, dy) < 4) return;
      pan.moved = true;
      node.setPointerCapture(e.pointerId);
      node.classList.add('app-zoom--moving');
    }
    pan.x = e.clientX;
    pan.y = e.clientY;
    const r = node.getBoundingClientRect();
    opts.zoom.view = panBy(opts.zoom.view, dx / r.width, dy / r.height);
  }
  function onUp(e: PointerEvent) {
    if (!pan || e.pointerId !== pan.id) return;
    swallow = pan.moved;
    pan = null;
    node.classList.remove('app-zoom--moving');
  }
  function onClick(e: MouseEvent) {
    if (!swallow) return;
    swallow = false;
    take(e);
  }
  function onDragStart(e: DragEvent) {
    if (pan) take(e); // moving the picture, not the tile
  }
  function onMenu(e: MouseEvent) {
    if (isMac && e.ctrlKey) take(e); // Ctrl + click on a Mac: the start of a pan
  }
  function onGesture(e: Event) {
    const g = e as GestureEvent;
    take(e);
    if (e.type === 'gesturestart') pinch = opts.zoom.view.s;
    else opts.zoom.view = zoomAt(opts.zoom.view, pinch * g.scale, ...at(g));
  }

  const on: [string, EventListener][] = [
    ['wheel', onWheel as EventListener],
    ['pointerdown', onDown as EventListener],
    ['pointermove', onMove as EventListener],
    ['pointerup', onUp as EventListener],
    ['pointercancel', onUp as EventListener],
    ['click', onClick as EventListener],
    ['dragstart', onDragStart as EventListener],
    ['contextmenu', onMenu as EventListener],
    ['gesturestart', onGesture],
    ['gesturechange', onGesture],
  ];
  for (const [type, fn] of on) node.addEventListener(type, fn, { capture: true, passive: false });
  return {
    update(next: Options) {
      opts = next;
    },
    destroy() {
      for (const [type, fn] of on) node.removeEventListener(type, fn, { capture: true });
    },
  };
}
