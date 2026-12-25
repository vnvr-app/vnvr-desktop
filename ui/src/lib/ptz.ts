// PTZ control helpers: direction vectors, keyboard mapping and press-and-hold.

export interface PtzVector {
  pan: number;
  tilt: number;
  zoom: number;
}

/** Speed used by the pad and the keyboard (contract range is -1..1). */
export const PTZ_SPEED = 0.5;
/** The contract asks for a new move at least every 300 ms while held. */
export const PTZ_RESEND_MS = 250;
export const PTZ_PRESETS = [1, 2, 3, 4, 5, 6, 7, 8] as const;

export type PtzDirection = 'up-left' | 'up' | 'up-right' | 'left' | 'right' | 'down-left' | 'down' | 'down-right';

/** Pad order, row by row, with the centre (home) between left and right. */
export const PAD: readonly (PtzDirection | 'home')[] = ['up-left', 'up', 'up-right', 'left', 'home', 'right', 'down-left', 'down', 'down-right'];

export function vectorFor(dir: PtzDirection, speed = PTZ_SPEED): PtzVector {
  const pan = dir.includes('left') ? -speed : dir.includes('right') ? speed : 0;
  const tilt = dir.startsWith('up') ? speed : dir.startsWith('down') ? -speed : 0;
  return { pan, tilt, zoom: 0 };
}

export const zoomVector = (sign: 1 | -1, speed = PTZ_SPEED): PtzVector => ({ pan: 0, tilt: 0, zoom: sign * speed });

/** Keyboard: arrows pan/tilt, + and - zoom. Null for any other key. */
export function vectorForKey(key: string): PtzVector | null {
  switch (key) {
    case 'ArrowUp':
      return vectorFor('up');
    case 'ArrowDown':
      return vectorFor('down');
    case 'ArrowLeft':
      return vectorFor('left');
    case 'ArrowRight':
      return vectorFor('right');
    case '+':
    case '=':
      return zoomVector(1);
    case '-':
    case '_':
      return zoomVector(-1);
    default:
      return null;
  }
}

/**
 * Press and hold: sends the move at once, repeats it every PTZ_RESEND_MS while
 * held, and sends one stop on release. Errors go to `onerror` and end the hold.
 */
export class PtzHold {
  private timer: ReturnType<typeof setInterval> | undefined;
  private active = false;
  private readonly move: (v: PtzVector) => Promise<void>;
  private readonly stop: () => Promise<void>;
  private readonly onerror: (e: unknown) => void;

  constructor(move: (v: PtzVector) => Promise<void>, stop: () => Promise<void>, onerror: (e: unknown) => void) {
    this.move = move;
    this.stop = stop;
    this.onerror = onerror;
  }

  get holding(): boolean {
    return this.active;
  }

  start(v: PtzVector): void {
    this.clear();
    this.active = true;
    const send = () => {
      this.move(v).catch((e) => {
        this.clear();
        this.onerror(e);
      });
    };
    send();
    this.timer = setInterval(send, PTZ_RESEND_MS);
  }

  release(): void {
    if (!this.active) return;
    this.clear();
    this.stop().catch((e) => this.onerror(e));
  }

  private clear(): void {
    clearInterval(this.timer);
    this.timer = undefined;
    this.active = false;
  }
}
