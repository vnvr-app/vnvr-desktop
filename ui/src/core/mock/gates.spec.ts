import { describe, expect, it } from 'vitest';
import { MockGates } from './gates.ts';

const now = Date.parse('2026-12-21T12:00:00+07:00');

function make(plates = true) {
  const emitted: string[] = [];
  const turned: string[] = [];
  const m = new MockGates({
    channelOk: (id, ch) => id === 'dwh01' && ch >= 1 && ch <= 16,
    channel: () => ({ ai: true, plates, line: false }),
    turnOnPlates: (id, ch) => turned.push(`${id}:${ch}`),
    emit: (n) => emitted.push(n.method),
  });
  m.now = () => now;
  m.seedDemo();
  return { m, emitted, turned, h: m.handlers };
}

describe('mock vehicle log', () => {
  it('links entries and exits and reports the gate', () => {
    const { h } = make();
    const { gates } = h['ai.gates.list']({}) as { gates: { status: { inside: number; unknownInside: number }; problems: unknown[] }[] };
    expect(gates).toHaveLength(1);
    expect(gates[0].problems).toEqual([]);
    expect(gates[0].status.inside).toBe(4);
    expect(gates[0].status.unknownInside).toBe(1);
    const { visits } = h['ai.visits.list']({ gateId: 'depot', from: new Date(now - 24 * 3600e3).toISOString(), to: new Date(now).toISOString() }) as { visits: { plate: string; state: string; match?: number; vehicleName?: string }[] };
    const lookalike = visits.find((v) => v.plate === '51F12345' && v.match);
    expect(lookalike).toMatchObject({ state: 'out', match: 0.3, vehicleName: 'Xe 05' });
  });

  it('closes, fixes and exports', () => {
    const { h, emitted } = make();
    const inside = (h['ai.visits.list']({ gateId: 'depot', inside: true }) as { visits: { id: number; plate: string }[] }).visits;
    const unread = inside.find((v) => !v.plate)!;
    expect(() => h['ai.visits.update']({ id: unread.id, plate: '51F', close: true })).toThrow();
    expect(h['ai.visits.update']({ id: unread.id, plate: '51G-112.23' })).toMatchObject({ plate: '51G11223', vehicleName: 'Xe 09' });
    expect(h['ai.visits.update']({ id: unread.id, close: true, note: 'cổng sau' })).toMatchObject({ state: 'closed' });
    expect(emitted).toContain('ai.gates.changed');
    const csv = h['ai.visits.export']({ gateId: 'depot', from: new Date(now - 24 * 3600e3).toISOString(), to: new Date(now).toISOString() }) as { csv: string; rows: number };
    expect(csv.csv.startsWith('\ufeffid,plate,vehicle')).toBe(true);
    expect(csv.rows).toBeGreaterThan(5);
  });

  it('checks gates and turns plates on only when asked', () => {
    const { h, turned } = make(false);
    const g = { id: 'b', name: 'B', kind: 'parking', enabled: true, lanes: [{ deviceId: 'dwh01', channel: 3, role: 'in' }, { deviceId: 'dwh01', channel: 4, role: 'out' }] };
    expect((h['ai.gates.set']({ gate: g }) as { problems: { code: string }[] }).problems.map((p) => p.code)).toEqual(['plates_off', 'plates_off']);
    expect(turned).toEqual([]);
    h['ai.gates.set']({ gate: g, turnOnPlates: true });
    expect(turned).toEqual(['dwh01:3', 'dwh01:4']);
    expect(() => h['ai.gates.set']({ gate: { ...g, id: 'c', lanes: [{ deviceId: 'dwh01', channel: 1, role: 'in' }] } })).toThrow();
    expect(() => h['ai.gates.set']({ gate: { ...g, id: 'Bad id' } })).toThrow();
  });

  it('calls the roll', () => {
    const { h } = make();
    const { vehicles } = h['ai.gates.rollcall']({ gateId: 'depot', from: new Date(now - 24 * 3600e3).toISOString(), to: new Date(now).toISOString() }) as { vehicles: { vehicle: { name: string }; inside: boolean; visits: number }[] };
    expect(vehicles.find((r) => r.vehicle.name === 'Xe 07')).toMatchObject({ inside: true });
    expect(vehicles.find((r) => r.vehicle.name === 'Xe 09')).toMatchObject({ inside: false, visits: 0 });
  });
});

describe('mock vehicle files', () => {
  it('exports the list as Excel and reads it back', async () => {
    const { h } = make();
    const ex = (await h['ai.vehicles.export']({ format: 'xlsx', labels: ['Biển số', 'Tên xe', 'Nhóm', 'Ghi chú'] })) as { filename: string; xlsx: string; rows: number };
    expect(ex.filename).toMatch(/\.xlsx$/);
    const r = (await h['ai.vehicles.parse']({ name: ex.filename, data: ex.xlsx })) as { rows: { plate: string }[]; header: boolean };
    expect(r.header).toBe(true);
    expect(r.rows.length).toBe(ex.rows);
  });

  it('refuses an old .xls file with a way out', async () => {
    const { h } = make();
    await expect(async () => h['ai.vehicles.parse']({ name: 'x.xls', data: 'eA==' })).rejects.toThrow(/xlsx or .csv/);
  });
});
