import { describe, expect, it } from 'vitest';
import type { AILabFrame, AILabObject, AILabResult, Zone } from '../core/index.ts';
import {
  contain, exportBase, fmtTime, fpsFor, frameAt, groundTruth, isStreamUrl, isVideoPath, labDefaults, lineCountsAt, markSummary,
  marksKey, objectsCsv, recentCrossing, resultJson, safeUrl, sameKind, totalsCsv, totalsRows,
} from './lab.ts';

const line: Zone = { id: 'l1', type: 'line', name: 'Gate, north', points: [{ x: 0, y: 0.5 }, { x: 1, y: 0.5 }] };
const area: Zone = { id: 'z1', points: [{ x: 0, y: 0 }, { x: 1, y: 0 }, { x: 1, y: 1 }] };

const obj = (id: number, cls: string, dir: AILabObject['dir'], at?: number, d: 'in' | 'out' = 'in'): AILabObject => ({
  id, kind: cls === 'person' ? 'person' : 'vehicle', class: cls, start: id, end: id + 2, score: 0.8, dir,
  crossings: at === undefined ? [] : [{ line: 'l1', dir: d, at }], pictures: 2,
});

const result = (objects: AILabObject[]): AILabResult => ({
  id: 'lab1', source: 'Phố cổ, buổi sáng.mp4', info: { duration: 15, width: 1920, height: 1080, codec: 'h264' }, startSec: 0,
  settings: { kinds: [], sensitivity: 'medium', zones: [line], fps: 10 },
  totals: { car: { in: 1, out: 0, pass: 1 }, motorbike: { in: 0, out: 2, pass: 0 } },
  lines: [{ id: 'l1', name: 'Gate, north', totals: { car: { in: 1, out: 0, pass: 0 } } }],
  objects, timing: { frames: 150, detectMs: 20, perFrameMs: 23, wallMs: 3500, startMs: 2700, prepareMs: 250, provider: 'coreml', model: 'yolox_tiny' },
  created: '2026-12-20T10:00:00Z', videoUrl: 'http://127.0.0.1/x.mp4',
});

describe('lab inputs', () => {
  it('defaults to 10 fps with a counting line, else 5, unless the user chose', () => {
    expect(labDefaults().fps).toBe(5);
    expect(labDefaults([line]).fps).toBe(10);
    expect(labDefaults([area]).fps).toBe(5);
    expect(fpsFor([line], 3, false)).toBe(10);
    expect(fpsFor([line], 3, true)).toBe(3);
    expect(fpsFor([], 10, false)).toBe(5);
  });

  it('accepts the video files and stream URLs the core accepts', () => {
    expect(isVideoPath('/Users/a/street.MP4')).toBe(true);
    expect(isVideoPath('C:\\v\\cam.mkv')).toBe(true);
    expect(isVideoPath('/a/clip.avi')).toBe(false);
    expect(isVideoPath('/a/readme')).toBe(false);
    expect(isStreamUrl('rtsp://10.0.0.5:554/live')).toBe(true);
    expect(isStreamUrl('https://cdn.example.com/a/index.m3u8')).toBe(true);
    expect(isStreamUrl('exec:ffmpeg -i x')).toBe(false);
    expect(isStreamUrl('file:///etc/passwd')).toBe(false);
    expect(isStreamUrl('echo:hi')).toBe(false);
    expect(safeUrl('rtsp://admin:pw@cam/live?token=9#x')).toBe('rtsp://cam/live');
  });
});

describe('lab player', () => {
  const frames: AILabFrame[] = [0, 0.1, 0.2, 1.5].map((t) => ({ t, k: [{ i: 1, c: 'car', s: 0.9, b: [0.1, 0.1, 0.2, 0.2] }] }));

  it('shows the last analysed frame, not after a gap', () => {
    expect(frameAt(frames, 0.15)?.t).toBe(0.1);
    expect(frameAt(frames, 0.2)?.t).toBe(0.2);
    expect(frameAt(frames, 1.0)).toBeNull();
    expect(frameAt(frames, -1)).toBeNull();
    expect(frameAt([], 1)).toBeNull();
  });

  it('counts crossings up to the time and flashes the latest', () => {
    const objs = [obj(1, 'car', 'in', 2), obj(2, 'motorbike', 'out', 3, 'out'), obj(3, 'car', 'pass')];
    expect(lineCountsAt(objs, 'l1', 1)).toEqual({ in: 0, out: 0 });
    expect(lineCountsAt(objs, 'l1', 2.5)).toEqual({ in: 1, out: 0 });
    expect(lineCountsAt(objs, 'l1', 9)).toEqual({ in: 1, out: 1 });
    expect(recentCrossing(objs, 'l1', 3.2)).toBe('out');
    expect(recentCrossing(objs, 'l1', 5)).toBeNull();
  });

  it('fits the video like object-fit: contain', () => {
    expect(contain(1920, 1080, 800, 800)).toEqual({ x: 0, y: 175, w: 800, h: 450 });
    expect(contain(640, 480, 1600, 900)).toEqual({ x: 200, y: 0, w: 1200, h: 900 });
  });

  it('treats motorcycle and motorbike as one class and formats time', () => {
    expect(sameKind('motorcycle', 'motorbike')).toBe(true);
    expect(sameKind('car', 'bus')).toBe(false);
    expect(fmtTime(75.25)).toBe('1:15.3');
    expect(fmtTime(-1)).toBe('0:00.0');
  });

  it('sorts totals with the busiest class first', () => {
    const { rows, sum } = totalsRows(result([]).totals);
    expect(rows.map((r) => r.cls)).toEqual(['car', 'motorbike']);
    expect(sum).toMatchObject({ in: 1, out: 2, pass: 1, total: 4 });
  });
});

describe('lab ground truth and exports', () => {
  const objs = [obj(1, 'car', 'in', 2), obj(2, 'motorbike', 'out', 3, 'out'), obj(3, 'car', 'pass')];
  const r = result(objs);
  const marks = { 1: { classOk: true, dirOk: true }, 2: { classOk: false, trueClass: 'bicycle', dirOk: false, trueDir: 'in' as const }, 3: {} };

  it('summarises marks, ignoring empty ones', () => {
    expect(markSummary(marks)).toEqual({ marked: 2, classRight: 1, classWrong: 1, dirRight: 1, dirWrong: 1 });
    expect(marksKey('lab1', 2)).toBe('vnvr.lab.marks.lab1.2');
  });

  it('writes what VNVR said and what the user says', () => {
    const g = groundTruth(r, marks, new Date('2026-12-20T00:00:00Z'));
    expect(g).toMatchObject({ kind: 'vnvr-ai-lab-ground-truth', version: 1, created: '2026-12-20T00:00:00.000Z', source: r.source, detector: { model: 'yolox_tiny' } });
    expect(g.objects[0]).toMatchObject({ id: 1, class: 'car', truth: { class: 'car', dir: 'in' } });
    expect(g.objects[1]).toMatchObject({ id: 2, class: 'motorbike', truth: { class: 'bicycle', dir: 'in' } });
    expect(g.objects[2]).not.toHaveProperty('mark', expect.objectContaining({ classOk: expect.anything() }));
  });

  it('exports CSV with quoting and the marks', () => {
    const csv = objectsCsv(r, marks).trim().split('\n');
    expect(csv[0]).toBe('id,class,kind,start_s,end_s,score,dir,crossings,class_ok,true_class,dir_ok,true_dir');
    expect(csv[1]).toBe('1,car,vehicle,1,3,0.800,in,"Gate, north:in@2",true,,true,');
    expect(csv[2]).toContain('false,bicycle,false,in');
    const totals = totalsCsv(r).trim().split('\n');
    expect(totals).toContain('all,car,1,0,1');
    expect(totals).toContain('"Gate, north",car,1,0,');
  });

  it('drops the session video URL from the JSON and names files from the source', () => {
    const j = JSON.parse(resultJson(r, [{ t: 0, k: [] }]));
    expect(j.videoUrl).toBeUndefined();
    expect(j.frames).toHaveLength(1);
    expect(exportBase(r.source)).toBe('Phố-cổ-buổi-sáng-ai-lab');
    expect(exportBase('rtsp://cam:554/live/main')).toBe('main-ai-lab');
    expect(exportBase('')).toBe('video-ai-lab');
  });
});
