// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// Floor plan of a project (stored in Project.plan). Coordinates live on a 300 × 360
// canvas, UNITS_PER_METRE units to the metre; dir is in degrees, 0 = right, clockwise.

export type Lens = '2.8' | '4' | '6' | '12';
export type Wall = [x1: number, y1: number, x2: number, y2: number];
export type Road = [x: number, y: number, w: number, h: number];
export type Label = [x: number, y: number, text: string];
export type PlanCamera = { x: number; y: number; dir: number; lens: Lens; range: number; note: string; deviceId?: string };
export type PlanNote = { x: number; y: number; text: string };
export type Floor = { name: string; walls: Wall[]; roads: Road[]; labels: Label[]; cams: PlanCamera[]; notes: PlanNote[] };
export type Plan = { floors: Floor[]; note: string };
