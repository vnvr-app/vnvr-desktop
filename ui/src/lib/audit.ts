// Audit log helpers: words for entry kinds and actors, the filter groups of
// Settings > Audit log, and a short line for an entry's details.

import { t } from './i18n.svelte.ts';
import type { AuditActor, AuditEntry } from '../core/types.ts';

/** Filter groups: the part of the kind before the dot (core/internal/audit). */
export const AUDIT_GROUPS = ['device', 'recording', 'hub', 'session', 'security', 'settings', 'ptz', 'export', 'installer'] as const;
export type AuditGroup = (typeof AUDIT_GROUPS)[number];

export function groupLabel(g: AuditGroup): string {
  switch (g) {
    case 'device':
      return t('Devices');
    case 'recording':
      return t('Recording');
    case 'hub':
      return t('Remote access');
    case 'session':
      return t('Remote sessions');
    case 'security':
      return t('Security');
    case 'settings':
      return t('Settings');
    case 'ptz':
      return t('PTZ');
    case 'export':
      return t('Exports');
    default:
      return t('Customer setup');
  }
}

export function auditKindLabel(kind: string): string {
  switch (kind) {
    case 'device.add':
      return t('Device added');
    case 'device.remove':
      return t('Device removed');
    case 'device.edit':
      return t('Device edited');
    case 'device.group':
      return t('Camera group changed');
    case 'device.credentials':
      return t('Device login changed');
    case 'device.videokey':
      return t('Stream encryption password changed');
    case 'device.timeSync':
      return t('Device time synced');
    case 'recording.config':
      return t('Recording on this computer changed');
    case 'pictures.folder':
      return t('Picture folder changed');
    case 'pictures.clear':
      return t('Pictures deleted');
    case 'recording.settings':
      return t('Camera recording changed');
    case 'hub.config':
      return t('Remote access settings changed');
    case 'hub.pair':
      return t('Device paired');
    case 'hub.clientUpdate':
      return t('Paired device access changed');
    case 'hub.clientRevoke':
      return t('Paired device removed');
    case 'hub.handover':
      return t('Handed over to the owner');
    case 'hub.maintenanceEnd':
      return t('Maintenance access ended');
    case 'hub.connect':
      return t('Connected to a Hub');
    case 'session.start':
      return t('Remote session started');
    case 'session.end':
      return t('Remote session ended');
    case 'security.fix':
      return t('Security fix applied');
    case 'settings.change':
      return t('Setting changed');
    case 'ptz.remote':
      return t('PTZ moved remotely');
    case 'export.clip':
      return t('Clip saved');
    case 'export.image':
      return t('Picture saved');
    case 'export.audit':
      return t('Audit log exported');
    case 'installer.mode':
      return t('Customer setup changed');
    case 'audit.pruned':
      return t('Old entries deleted');
    case 'ai.search':
      return t('Recordings searched with AI');
    case 'flows.test':
      return t('Scenario run by hand');
    case 'flows.send':
      return t('API request sent by hand');
    case 'flows.port':
      return t('Port for incoming webhooks changed');
    case 'mcp.set':
      return t('Access of other programs changed');
    case 'mcp.add':
      return t('Key for a program created');
    case 'mcp.remove':
      return t('Key of a program taken back');
    case 'mcp.control':
      return t('Something done by a program with a key');
    case 'mcp.picture':
      return t('Pictures taken by a program with a key');
    case 'python.agree':
      return t('Python code confirmed');
    case 'python.install':
      return t('Python installed');
    case 'python.repo':
      return t('Project downloaded from GitHub');
    case 'python.try':
      return t('Python code run by hand');
    case 'flows.change':
      return t('Scenario changed');
    case 'ai.people':
      return t('Known people changed');
    case 'handover.receive':
      return t('Cameras received from an installer');
    case 'device.export':
      return t('Device login shown as a QR code');
    case 'ai.counts':
      return t('Vehicle count corrected by hand');
    case 'ai.violation.review':
      return t('AI violation reviewed');
    case 'backup.config':
      return t('Backup settings changed');
    case 'offsite.config':
      return t('Recording backup changed');
    case 'backup.run':
      return t('Backup made');
    case 'backup.restore':
      return t('Restore started');
    case 'backup.restored':
      return t('Backup restored');
    default:
      return kind;
  }
}

export function actorLabel(a: AuditActor): string {
  if (a.kind === 'remote') return a.name || a.id || t('Paired device');
  if (a.kind === 'agent') return a.name || 'MCP';
  if (a.kind === 'system') return t('VNVR service');
  return t('This computer');
}

/** "key: value · key: value" for the detail column; values are already free of secrets. */
export function detailText(e: AuditEntry): string {
  const d = e.detail ?? {};
  return Object.entries(d)
    .filter(([, v]) => v !== null && v !== undefined && v !== '')
    .map(([k, v]) => `${k}: ${typeof v === 'object' ? JSON.stringify(v) : String(v)}`)
    .join(' · ');
}

/** Start of a day range for the "from" filter, as an ISO time. */
export function sinceDays(days: number, now = Date.now()): string | undefined {
  return days > 0 ? new Date(now - days * 864e5).toISOString() : undefined;
}

export const AUDIT_RANGES = [1, 7, 30, 365, 0];
export const AUDIT_RETENTION = [30, 90, 180, 365, 730, 1825, 3650];
