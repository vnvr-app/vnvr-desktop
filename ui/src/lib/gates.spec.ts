import { describe, expect, it } from 'vitest';
import { gateIdFor, occupancy, occupancyTone, overstayed, parseFleet, parseVehicleCells, splitDelimited, stayLength } from './gates.ts';
import type { Visit } from '../core/index.ts';

describe('gates', () => {
  it('reads a pasted fleet list', () => {
    const r = parseFleet('Biển số\tTên\tNhóm\n51F-123.45\tXe 05\tTải nặng\n\n51c 67890;Xe 07;Tải\nabc,x\n51F12345,Xe 05 mới\n');
    expect(r.rows).toEqual([
      { plate: '51F12345', name: 'Xe 05 mới', group: '', note: '' },
      { plate: '51C67890', name: 'Xe 07', group: 'Tải', note: '' },
    ]);
    expect(r.bad).toEqual([5]);
    expect(parseFleet('51F12345').rows).toHaveLength(1);
  });

  it('makes gate ids', () => {
    expect(gateIdFor('Bãi xe Đông', [])).toBe('bai-xe-dong');
    expect(gateIdFor('Bãi xe Đông', ['bai-xe-dong'])).toBe('bai-xe-dong-2');
    expect(gateIdFor('***', [])).toBe('gate');
  });

  it('measures stays and occupancy', () => {
    const now = Date.parse('2026-12-21T10:00:00Z');
    expect(stayLength('2026-12-21T09:25:00Z', undefined, now)).toBe('35 min');
    expect(stayLength('2026-12-21T07:55:00Z', '2026-12-21T10:00:00Z')).toBe('2 h 05 min');
    expect(stayLength('2026-12-18T06:00:00Z', undefined, now)).toBe('3 d 4 h');
    expect(stayLength(undefined, undefined)).toBe('');
    const v: Visit = { id: 1, gateId: 'g', plate: '51F12345', state: 'inside', inAt: '2026-12-20T09:00:00Z' };
    expect(overstayed(v, { overstayHours: 24 }, now)).toBe(true);
    expect(overstayed(v, { overstayHours: 0 }, now)).toBe(false);
    const st = { inside: 38, inToday: 0, outToday: 0, unknownInside: 0, unread: 0, overstay: 0, exitOnlyToday: 0 };
    expect(occupancyTone(occupancy({ capacity: 40, status: st }))).toBe('warn');
    expect(occupancy({ status: st })).toBeNull();
    expect(occupancyTone(occupancy({ capacity: 38, status: st }))).toBe('danger');
  });

  it('reads an imported sheet by its header words', () => {
    const r = parseVehicleCells(splitDelimited('\ufeffGhi chú;Biển kiểm soát;Tên\nca sáng;51C-678.90;Xe 07\n;không có;Xe 08\n\n;51c67890;"Xe 07; mới"\n'));
    expect(r.header).toBe(true);
    expect(r.rows).toEqual([{ line: 5, plate: '51C67890', name: 'Xe 07; mới', group: '', note: '' }]);
    expect(r.bad).toEqual([3]);
  });

  it('reads a sheet without a header in the default column order', () => {
    const r = parseVehicleCells([['30A-999.99', 'Xe 09', 'Khách', 'ghi chú']]);
    expect(r.header).toBeUndefined();
    expect(r.rows[0]).toEqual({ line: 1, plate: '30A99999', name: 'Xe 09', group: 'Khách', note: 'ghi chú' });
  });

  it('splits quoted CSV and tab-separated text', () => {
    expect(splitDelimited('a,"b,c","d ""e"""\r\nf,g')).toEqual([['a', 'b,c', 'd "e"'], ['f', 'g']]);
    expect(splitDelimited('a\tb;c\n')).toEqual([['a', 'b;c']]);
  });
});
