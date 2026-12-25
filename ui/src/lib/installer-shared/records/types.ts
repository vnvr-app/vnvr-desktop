// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// What the core's installer store holds (core docs/reference/handover.md).

import type { DirectDevice } from '../vault-types.ts';
import type { Plan } from '../plan/types.ts';

export type Customer = { id: string; name: string; phone?: string; address?: string; note?: string; createdAt: number };
export type ProjectStatus = 'quote' | 'booked' | 'doing' | 'done';
/** `plan` belongs to the floor plan editor (src/installer/plan). */
export type Project = {
  id: string; customerId: string; name: string; address?: string; status: ProjectStatus; scheduledAt?: number;
  warrantyMonths: number; hubId?: string; revision: number; dirty: boolean; createdAt: number; plan?: Plan;
  /** A package built and not yet marked delivered. */
  pending?: { at: number; receiverName: string; devices: number };
};
export type Device = DirectDevice & { projectId?: string; mine?: boolean; mac?: string; model?: string; removedAt?: number };

/** A device model the installer wrote down; 0 or missing means not written. */
export type ModelNote = { id: string; name: string; brand?: string; resolutionMp?: number; hfovDeg?: number; watts?: number; note?: string };
export type Price = { id: string; name: string; unit?: string; price: number };
/** A quote, an acceptance record or a check run of a project. `data` is the app's own, without passwords. */
export type Doc<T = unknown> = { id: string; projectId: string; kind: 'quote' | 'acceptance' | 'check' | 'survey'; at: number; data: T };

/** A named set of acceptance items the installer keeps for new records. */
export type Checklist = { id: string; name: string; items: string[] };
export type Snapshot = { customers: Customer[]; projects: Project[]; devices: Device[]; activeProjectId: string | null; prices: Price[]; models: ModelNote[]; checklists: Checklist[] };
export type Duplicate = { id: string; projectId: string | null };
export type DeviceSaved = { device: Device; duplicate?: Duplicate };
