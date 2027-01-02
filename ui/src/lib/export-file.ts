// Saving an exported file (vehicle log, vehicle list, template): in the app
// it goes to the media folder's "Vehicle log" folder and the path is
// returned; in a browser it downloads and its name is returned.
import { isTauri } from '../core/tauri.ts';
import type { CoreClient } from '../core/client.ts';
import type { ExportFile } from '../core/index.ts';

export async function saveExportFile(core: CoreClient, f: ExportFile): Promise<string> {
  if (isTauri()) return core.saveExport(f);
  let blob: Blob;
  if (f.xlsx) {
    const bin = atob(f.xlsx);
    blob = new Blob([Uint8Array.from(bin, (c) => c.charCodeAt(0))], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' });
  } else blob = new Blob([f.csv ?? ''], { type: 'text/csv' });
  download(blob, f.filename);
  return f.filename;
}

/** Saves a scenario to share, in the media folder's "Scenarios" folder or as a download. */
export async function saveShared(core: CoreClient, name: string, text: string): Promise<string> {
  if (isTauri()) return core.saveScenario(name, text);
  download(new Blob([text], { type: 'application/json' }), name);
  return name;
}

/** Saves a sample device list (XML or CSV), in the media folder's "Device lists" folder or as a download. */
export async function saveDeviceList(core: CoreClient, name: string, text: string): Promise<string> {
  if (isTauri()) return core.saveDeviceList(name, text);
  download(new Blob([text], { type: name.endsWith('.csv') ? 'text/csv' : 'application/xml' }), name);
  return name;
}

function download(blob: Blob, name: string): void {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

/** Reads a picked file as base64 (for ai.vehicles.parse). */
export function fileBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ''));
    r.onerror = () => reject(r.error);
    r.readAsDataURL(file);
  });
}
