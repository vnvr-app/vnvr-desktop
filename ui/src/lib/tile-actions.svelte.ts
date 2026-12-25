// What the maximized camera can do, offered in the detail's tab row. The tile
// keeps the logic (and ends talk and clips with itself); the row only drives it.

export interface TileActions {
  readonly online: boolean;
  readonly listening: boolean;
  /** False while the stream on screen carries no sound. */
  readonly hasSound: boolean;
  toggleListen(): void;
  readonly canTalk: boolean;
  readonly talking: 'off' | 'opening' | 'on';
  toggleTalk(): void;
  snapshot(): void;
  readonly recording: boolean;
  readonly canRecord: boolean;
  /** mm:ss of the clip being recorded, or ''. */
  readonly recorded: string;
  toggleClip(): void;
}

class Tiles {
  /** The maximized tile's actions, or null. */
  current = $state.raw<TileActions | null>(null);
  /** The one camera heard, by channel key: several at once is only noise. */
  listening = $state<string | null>(null);
}

export const tiles = new Tiles();
