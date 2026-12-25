// Dragging a channel from the device list, the strip or another tile onto a tile.
// Pointer events rather than HTML5 drag and drop: the window keeps Tauri's own
// drag and drop on (for dropped folders), and that swallows HTML5 drops.

/**
 * 'push' (the default) takes the tile and moves the cameras after it along;
 * 'replace' (Alt held) takes the tile and swaps with what was there.
 */
export type DropZone = 'push' | 'replace';

/** Sent to the drop target (an element with data-drop). */
export const DRAG_OVER = 'vnvr-dragover';
export const DRAG_LEAVE = 'vnvr-dragleave';
export const DRAG_DROP = 'vnvr-drop';
export interface DropDetail {
  key: string;
  zone: DropZone;
}

/** An empty tile is simply filled; on a camera, Alt replaces instead of pushing. */
export function dropZone(alt: boolean, occupied: boolean): DropZone {
  return occupied && !alt ? 'push' : 'replace';
}

/** Pointer travel before a press becomes a drag, so clicks stay clicks. */
const SLOP = 6;

export interface DragSource {
  key: string | null;
  label?: string;
}

/** Svelte action: makes the element a drag source for one channel. */
export function dragChannel(node: HTMLElement, source: DragSource) {
  let current = source;
  let cancel: (() => void) | null = null;

  function down(e: PointerEvent) {
    const key = current.key;
    const inner = (e.target as Element).closest('button, input, select');
    if (!key || e.button !== 0 || (inner && inner !== node && node.contains(inner))) return;
    const x0 = e.clientX;
    const y0 = e.clientY;
    let ghost: HTMLElement | null = null;
    let over: HTMLElement | null = null;
    let zone: DropZone = 'push';

    const leave = () => {
      over?.dispatchEvent(new CustomEvent(DRAG_LEAVE));
      over = null;
    };
    const move = (ev: PointerEvent) => {
      if (!ghost) {
        if (Math.hypot(ev.clientX - x0, ev.clientY - y0) < SLOP) return;
        ghost = document.createElement('div');
        ghost.className = 'app-drag-ghost';
        ghost.textContent = current.label ?? '';
        document.body.append(ghost);
        document.body.classList.add('app-dragging');
        window.getSelection()?.removeAllRanges();
      }
      ghost.style.transform = `translate(${ev.clientX + 12}px, ${ev.clientY + 12}px)`;
      const target = document.elementFromPoint(ev.clientX, ev.clientY)?.closest<HTMLElement>('[data-drop]') ?? null;
      if (target !== over) leave();
      if (!target) return;
      over = target;
      zone = dropZone(ev.altKey, target.dataset.drop === 'occupied');
      over.dispatchEvent(new CustomEvent<DropDetail>(DRAG_OVER, { detail: { key, zone } }));
    };
    const end = () => {
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('pointercancel', end);
      window.removeEventListener('keydown', esc, true);
      leave();
      ghost?.remove();
      document.body.classList.remove('app-dragging');
      cancel = null;
    };
    const up = () => {
      const target = over;
      const dragged = !!ghost;
      end();
      if (!dragged) return;
      // The release would otherwise click what the press started on.
      const swallow = (c: Event) => {
        c.stopPropagation();
        c.preventDefault();
      };
      window.addEventListener('click', swallow, { capture: true, once: true });
      setTimeout(() => window.removeEventListener('click', swallow, true), 0);
      target?.dispatchEvent(new CustomEvent<DropDetail>(DRAG_DROP, { detail: { key, zone } }));
    };
    const esc = (k: KeyboardEvent) => {
      if (k.key !== 'Escape') return;
      k.stopPropagation();
      end();
    };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', end);
    window.addEventListener('keydown', esc, true);
    cancel = end;
  }

  // The browser's own image and text drags would take the pointer away.
  const noNative = (e: Event) => e.preventDefault();
  node.addEventListener('pointerdown', down);
  node.addEventListener('dragstart', noNative);
  return {
    update(next: DragSource) {
      current = next;
    },
    destroy() {
      cancel?.();
      node.removeEventListener('pointerdown', down);
      node.removeEventListener('dragstart', noNative);
    },
  };
}

/** Svelte action: reports channels dragged over and dropped on the element. */
export function dropTarget(node: HTMLElement, on: { over(zone: DropZone | null, key: string): void; drop(key: string, zone: DropZone): void }) {
  let handlers = on;
  const over = (e: Event) => {
    const d = (e as CustomEvent<DropDetail>).detail;
    handlers.over(d.zone, d.key);
  };
  const leave = () => handlers.over(null, '');
  const drop = (e: Event) => {
    const d = (e as CustomEvent<DropDetail>).detail;
    handlers.drop(d.key, d.zone);
  };
  node.addEventListener(DRAG_OVER, over);
  node.addEventListener(DRAG_LEAVE, leave);
  node.addEventListener(DRAG_DROP, drop);
  return {
    update(next: typeof on) {
      handlers = next;
    },
    destroy() {
      node.removeEventListener(DRAG_OVER, over);
      node.removeEventListener(DRAG_LEAVE, leave);
      node.removeEventListener(DRAG_DROP, drop);
    },
  };
}
