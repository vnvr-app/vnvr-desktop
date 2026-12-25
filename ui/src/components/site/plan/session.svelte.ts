// The plan being edited, with undo. The editor owns it while open: the stored plan is
// read once and every change is sent back through `send`. Typing and arrow-key moves
// are sent after a short pause, and at once when the editor closes.
// Mouse and keyboard share the same gestures (begin, update, finish).

import {
  endGesture, moveGesture, normalizePlan, pushHistory, startGesture,
  type Drag, type Mode, type Selection,
} from '../../../lib/installer-shared/plan/geometry.ts';
import type { Floor, Plan } from '../../../lib/installer-shared/plan/types.ts';

const TYPING_PAUSE_MS = 500;

type Gesture = { before: Plan; floor: Floor; drag: Drag | null; moved: boolean; placed: boolean };

export class PlanSession {
  plan = $state.raw<Plan | undefined>(undefined);
  history = $state.raw<Plan[]>([]);
  floorAt = $state(0);
  mode = $state<Mode>('pick');
  sel = $state.raw<Selection | null>(null);
  /** A wall, road, move or turn is in progress. */
  busy = $state(false);

  private gesture: Gesture | null = null;
  private pending: ReturnType<typeof setTimeout> | null = null;
  private typing: string | null = null;
  private send: (plan: Plan) => void;

  constructor(value: Plan | undefined, send: (plan: Plan) => void) {
    this.plan = normalizePlan(value);
    this.send = send;
  }

  get floorIndex(): number {
    return this.plan ? Math.min(this.floorAt, this.plan.floors.length - 1) : 0;
  }
  get floor(): Floor | undefined {
    return this.plan?.floors[this.floorIndex];
  }

  /** The plan with the open floor replaced. */
  withFloor(floor: Floor, plan: Plan = this.plan!): Plan {
    const at = this.floorIndex;
    return { ...plan, floors: plan.floors.map((f, i) => (i === at ? floor : f)) };
  }

  goFloor(i: number): void {
    this.cancel();
    this.floorAt = i;
    this.sel = null;
  }

  setMode(mode: Mode): void {
    this.cancel();
    this.mode = mode;
    this.sel = null;
  }

  private emit(): void {
    if (this.pending) clearTimeout(this.pending);
    this.pending = null;
    if (this.plan) this.send(this.plan);
  }

  flush(): void {
    this.cancel();
    if (this.pending) this.emit();
  }

  /** Save `next` as one step that Undo takes back to `before`. */
  commit(next: Plan, before: Plan | undefined = this.plan): void {
    this.typing = null;
    if (before) this.history = pushHistory(this.history, before);
    this.plan = next;
    this.emit();
  }

  /** Save a keystroke; one field edited in one go is one Undo step. */
  type(next: Plan, field: string): void {
    if (this.typing !== field && this.plan) this.history = pushHistory(this.history, this.plan);
    this.typing = field;
    this.plan = next;
    if (this.pending) clearTimeout(this.pending);
    this.pending = setTimeout(() => this.emit(), TYPING_PAUSE_MS);
  }

  undo(): void {
    if (this.busy) return this.cancel();
    const last = this.history.at(-1);
    if (!last) return;
    this.typing = null;
    this.history = this.history.slice(0, -1);
    this.plan = last;
    this.sel = null;
    this.emit();
  }

  /** Pointer down (or Enter) at (x, y). False when there is nothing to drag or place. */
  begin(x: number, y: number, areaName: string): boolean {
    this.cancel();
    const floor = this.floor;
    if (!floor) return false;
    const start = startGesture(floor, this.mode, this.sel, x, y, areaName);
    const placed = start.floor !== floor;
    this.sel = start.sel;
    if (!placed && !start.drag) return false;
    this.gesture = { before: this.plan!, floor: start.floor, drag: start.drag, moved: false, placed };
    this.busy = true;
    if (placed) this.plan = this.withFloor(start.floor);
    return true;
  }

  update(x: number, y: number): void {
    const g = this.gesture;
    if (!g?.drag) return;
    g.moved = true;
    g.floor = moveGesture(g.floor, g.drag, x, y);
    this.plan = this.withFloor(g.floor, g.before);
  }

  finish(): void {
    const g = this.gesture;
    if (!g) return;
    this.gesture = null;
    this.busy = false;
    const floor = endGesture(g.floor, g.drag);
    const before = g.before.floors[this.floorIndex];
    // A click that only selected, or a wall with no length, changes nothing.
    const changed = g.drag?.t === 'move' || g.drag?.t === 'turn' ? g.moved : JSON.stringify(floor) !== JSON.stringify(before);
    if (changed) this.commit(this.withFloor(floor, g.before), g.before);
    else this.plan = g.before;
    // A wall or road tool stays on for the next stroke; the others go back to Select.
    if (g.placed && !g.drag) this.mode = 'pick';
  }

  cancel(): void {
    const g = this.gesture;
    if (!g) return;
    this.gesture = null;
    this.busy = false;
    this.plan = g.before;
    if (g.placed) this.sel = null;
  }
}
