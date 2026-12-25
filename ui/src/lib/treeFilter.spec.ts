import { describe, expect, it } from 'vitest';
import type { Device } from '../core/types.ts';
import { filterTree, treeEntries } from './device-tree.ts';
import { fold } from './treeFilter.ts';

const devices = [
  { name: 'Cam Nhà Local', host: '192.168.1.200', channels: [{ index: 1, name: 'SAN' }, { index: 3, name: 'PHÒNG KHÁCH' }, { index: 4, name: 'BẾP' }] },
  { name: 'Kho Đông Anh', host: '10.0.0.5', channels: [{ index: 1, name: 'Cổng' }, { index: 12, name: 'Kệ hàng' }] },
];
const entries = treeEntries(devices as unknown as Device[], []);
const names = (q: string) => filterTree(entries, q).flatMap((e) => (e.kind === 'device' ? [`${e.device.name}: ${e.channels.map((c) => c.name).join(', ')}`] : []));

describe('filtering recorders', () => {
  it('keeps everything for an empty query', () => {
    expect(names('  ')).toHaveLength(2);
  });
  it('finds a camera without accents', () => {
    expect(fold('Đông PHÒNG')).toBe('dong phong');
    expect(names('phong khach')).toEqual(['Cam Nhà Local: PHÒNG KHÁCH']);
    expect(names('bep')).toEqual(['Cam Nhà Local: BẾP']);
  });
  it('keeps every camera of a device that matches', () => {
    expect(names('dong anh')).toEqual(['Kho Đông Anh: Cổng, Kệ hàng']);
    expect(names('192.168')).toEqual(['Cam Nhà Local: SAN, PHÒNG KHÁCH, BẾP']);
  });
  it('matches a device word and a camera word together', () => {
    expect(names('kho cong')).toEqual(['Kho Đông Anh: Cổng']);
  });
  it('matches channel numbers', () => {
    expect(names('ch12')).toEqual(['Kho Đông Anh: Kệ hàng']);
    expect(names('CH03')).toEqual(['Cam Nhà Local: PHÒNG KHÁCH']);
  });
  it('finds nothing', () => {
    expect(names('garage')).toEqual([]);
  });
});
