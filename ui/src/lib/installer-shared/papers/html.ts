// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// The PDFs as HTML for expo-print: acceptance record and quote. Pure; `t` is the app's
// translator. Every value is escaped. A4, portrait.

import { HEIGHT, LENS_ANGLE, MARGIN, UNITS_PER_METRE, WIDTH, conePath, noteLetter } from '../plan/geometry.ts';
import type { Floor, Plan } from '../plan/types.ts';
import { SIGN_H, SIGN_W, money, total, type Acceptance, type PaperDevice, type Quote, type Signature, type Who } from './model.ts';

type T = (key: string, vars?: Record<string, string | number>) => string;
export type PaperText = { t: T; locale: string; date: (ms: number) => string };

export const esc = (s: unknown) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]!));

const STYLE = `
@page { size: A4; margin: 14mm; }
* { box-sizing: border-box; -webkit-print-color-adjust: exact; print-color-adjust: exact; }
body { font: 11pt/1.45 -apple-system, Roboto, "Segoe UI", sans-serif; color: #111; margin: 0; padding: 24px; }
@media print { body { padding: 0; } }
h1 { font-size: 15pt; text-align: center; margin: 14px 0 4px; text-transform: uppercase; }
h2 { font-size: 12pt; margin: 16px 0 6px; }
.head { display: flex; justify-content: space-between; gap: 16px; border-bottom: 2px solid #111; padding-bottom: 8px; }
.head b { font-size: 13pt; }
.sub { text-align: center; color: #555; margin-bottom: 10px; }
table { width: 100%; border-collapse: collapse; margin: 6px 0; }
th, td { border: 1px solid #999; padding: 4px 7px; text-align: left; vertical-align: top; overflow-wrap: anywhere; }
th { background: #eee; }
td.n, th.n { text-align: right; white-space: nowrap; }
tr { break-inside: avoid; }
.signs { display: flex; justify-content: space-around; gap: 16px; margin-top: 18px; break-inside: avoid; }
.signs div { width: 45%; text-align: center; }
.signs svg { width: 100%; height: auto; border-bottom: 1px solid #999; }
.plan { break-inside: avoid; }
.plan svg { display: block; width: 62%; height: auto; margin: 0 auto; }
`;

const page = (title: string, body: string) =>
  `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${esc(title)}</title><style>${STYLE}</style></head><body>${body}</body></html>`;

const head = (installer: Who, at: number, x: PaperText) =>
  `<div class="head"><span><b>${esc(installer.name)}</b>${installer.phone ? `<br>${esc(x.t('Phone'))}: ${esc(installer.phone)}` : ''}${installer.address ? `<br>${esc(installer.address)}` : ''}</span><span>${esc(x.date(at))}</span></div>`;

const parties = (customer: Who, project: { name: string; address?: string }, x: PaperText) =>
  [`${x.t('Customer')}: ${customer.name}`, customer.phone ? `${x.t('Phone')}: ${customer.phone}` : '',
    `${x.t('Project')}: ${project.name}`, project.address ? `${x.t('Address')}: ${project.address}` : '']
    .filter(Boolean).map((l) => `<div>${esc(l)}</div>`).join('');

export function quoteHtml(q: Quote, at: number, x: PaperText): string {
  const rows = q.lines.map((l, i) =>
    `<tr><td class="n">${i + 1}</td><td>${esc(l.name)}</td><td>${esc(l.unit)}</td><td class="n">${l.qty}</td><td class="n">${esc(money(l.price, x.locale))}</td><td class="n">${esc(money(l.price * l.qty, x.locale))}</td></tr>`).join('');
  return page(x.t('Quote'), `${head(q.installer, at, x)}<h1>${esc(x.t('Quote'))}</h1>${parties(q.customer, q.project, x)}
<table><tr><th class="n">#</th><th>${esc(x.t('Item'))}</th><th>${esc(x.t('Unit'))}</th><th class="n">${esc(x.t('Quantity'))}</th><th class="n">${esc(x.t('Unit price'))}</th><th class="n">${esc(x.t('Amount'))}</th></tr>${rows}
<tr><th colspan="5">${esc(x.t('Total'))}</th><th class="n">${esc(money(total(q.lines), x.locale))}</th></tr></table>
${q.note ? `<p>${esc(q.note).replace(/\n/g, '<br>')}</p>` : ''}`);
}

const grid = () => {
  let d = '';
  for (let x = UNITS_PER_METRE; x < WIDTH; x += UNITS_PER_METRE) d += `M${x} 0V${HEIGHT}`;
  for (let y = UNITS_PER_METRE; y < HEIGHT; y += UNITS_PER_METRE) d += `M0 ${y}H${WIDTH}`;
  return d;
};

/** One floor in ink: walls, roads, names, what each camera sees, lettered notes. */
export function floorSvg(floor: Floor): string {
  const font = 'font-family="sans-serif" text-anchor="middle"';
  const parts = [
    `<rect x="0" y="0" width="${WIDTH}" height="${HEIGHT}" fill="#fff" stroke="#999"/>`,
    `<path d="${grid()}" stroke="#eee" fill="none"/>`,
    ...floor.roads.map(([x, y, w, h]) => `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="#ddd"/>`),
    ...floor.cams.map((c) => `<path d="${conePath(c)}" fill="#2563eb" opacity="0.16"/>`),
    ...floor.walls.map(([x1, y1, x2, y2]) => `<line x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" stroke="#333" stroke-width="4" stroke-linecap="round"/>`),
    ...floor.labels.map(([x, y, text]) => `<text x="${x}" y="${y}" ${font} font-size="11" fill="#555">${esc(text)}</text>`),
    ...floor.notes.map((n, i) => `<rect x="${n.x - 11}" y="${n.y - 11}" width="22" height="22" rx="5" fill="#f5b83d"/><text x="${n.x}" y="${n.y + 4}" ${font} font-size="12" fill="#111">${noteLetter(i)}</text>`),
    ...floor.cams.map((c, i) => `<circle cx="${c.x}" cy="${c.y}" r="11" fill="#fff" stroke="#2563eb" stroke-width="2"/><text x="${c.x}" y="${c.y + 4}" ${font} font-size="12" fill="#111">${i + 1}</text>`),
  ];
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${-MARGIN} ${-MARGIN} ${WIDTH + MARGIN * 2} ${HEIGHT + MARGIN * 2}">${parts.join('')}</svg>`;
}

/** The drawn floors with their legend; an empty floor is left out. */
export function planHtml(plan: Plan, devices: PaperDevice[], x: PaperText): string {
  const drawn = plan.floors.filter((f) => f.cams.length || f.walls.length || f.roads.length || f.notes.length);
  const floors = drawn.map((f) => {
    const cams = f.cams.map((c, i) => {
      const name = devices.find((d) => d.id === c.deviceId)?.name || '—';
      return `<tr><td class="n">${i + 1}</td><td>${esc(name)}</td><td>${esc(c.lens)} mm, ${LENS_ANGLE[c.lens]}°, ${c.range} m</td><td>${esc(c.note)}</td></tr>`;
    }).join('');
    const notes = f.notes.map((n, i) => `<tr><td class="n">${noteLetter(i)}</td><td>${esc(n.text)}</td></tr>`).join('');
    return `<div class="plan"><h2>${esc(x.t('Floor plan'))}: ${esc(f.name)}</h2>${floorSvg(f)}</div>
${cams ? `<table><tr><th class="n">#</th><th>${esc(x.t('Camera'))}</th><th>${esc(x.t('Lens and reach'))}</th><th>${esc(x.t('Note'))}</th></tr>${cams}</table>` : ''}
${notes ? `<table>${notes}</table>` : ''}`;
  }).join('');
  if (!floors) return '';
  const legend = x.t('One square of the grid is 1 m. Fields of view are estimates.');
  return `${floors}${plan.note ? `<p>${esc(plan.note)}</p>` : ''}<p>${esc(legend)}</p>`;
}

const signature = (title: string, name: string, sign: Signature) =>
  `<div><b>${esc(title)}</b><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${SIGN_W} ${SIGN_H}">${sign.map((d) => `<path d="${esc(d)}" fill="none" stroke="#000" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>`).join('')}</svg>${esc(name)}</div>`;

export function acceptanceHtml(a: Acceptance, x: PaperText): string {
  const devices = a.devices.map((d) => `<tr><td>${esc(d.name)}</td><td>${esc(d.model)}</td><td class="n">${d.channels}</td></tr>`).join('');
  const items = a.items.map((i) => `<tr><td>${esc(i.label)}</td><td>${esc(i.ok ? x.t('Passed') : x.t('Not passed'))}</td></tr>`).join('');
  return page(x.t('Handover and acceptance record'), `${head(a.installer, a.at, x)}<h1>${esc(x.t('Handover and acceptance record'))}</h1>${parties(a.customer, a.project, x)}
<table><tr><th>${esc(x.t('Device'))}</th><th>${esc(x.t('Model'))}</th><th class="n">${esc(x.t('Channels'))}</th></tr>${devices}</table>
<table><tr><th>${esc(x.t('Checked'))}</th><th>${esc(x.t('Result'))}</th></tr>${items}</table>
${a.warrantyMonths > 0 ? `<div>${esc(x.t('Warranty: {months} months from this date.', { months: a.warrantyMonths }))}</div>` : ''}
${a.note ? `<p>${esc(a.note).replace(/\n/g, '<br>')}</p>` : ''}
<div>${esc(x.t('Passwords are not written on this record.'))}</div>
<div class="signs">${signature(x.t('Received by'), a.customer.name, a.customerSign)}${signature(x.t('Handed over by'), a.installer.name, a.installerSign)}</div>
${a.plan ? planHtml(a.plan, a.devices, x) : ''}`);
}
