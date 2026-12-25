import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MockMseSocket, parseClip } from './mse-socket.ts';

const file = readFileSync(resolve(import.meta.dirname, 'assets/test-pattern.mp4'));
const buf = file.buffer.slice(file.byteOffset, file.byteOffset + file.byteLength) as ArrayBuffer;

function tfdtOf(data: ArrayBuffer): number {
  const d = new Uint8Array(data);
  for (let i = 0; i + 4 < d.length; i++) {
    if (d[i] === 0x74 && d[i + 1] === 0x66 && d[i + 2] === 0x64 && d[i + 3] === 0x74) {
      const v = new DataView(data);
      return d[i + 4] === 1 ? Number(v.getBigUint64(i + 8)) : v.getUint32(i + 8);
    }
  }
  return -1;
}

describe('mock MSE socket', () => {
  afterEach(() => vi.useRealTimers());

  it('reads the fragmented H.264 test video', () => {
    const clip = parseClip(buf);
    expect(clip.mime).toMatch(/^video\/mp4; codecs="avc1\.64/);
    expect(clip.fragments.length).toBe(8);
    expect(clip.stepMs).toBe(1000);
    expect(clip.span).toBe(clip.fragments[1].tfdt * 8);
  });

  it('speaks the gateway protocol and keeps decode times increasing across loops', async () => {
    vi.stubGlobal('fetch', async () => ({ arrayBuffer: async () => buf }));
    vi.useFakeTimers();
    const ws = new MockMseSocket('mock:/clip-a.mp4?token=mock-t1');
    const text: { type: string; value: string }[] = [];
    const binary: ArrayBuffer[] = [];
    ws.onopen = () => ws.send(JSON.stringify({ type: 'mse', value: 'avc1.640029' }));
    ws.onmessage = (ev) => (typeof ev.data === 'string' ? text.push(JSON.parse(ev.data)) : binary.push(ev.data));
    await vi.advanceTimersByTimeAsync(0);
    await vi.advanceTimersByTimeAsync(10_000);
    ws.close();
    vi.unstubAllGlobals();

    expect(text[0].type).toBe('mse');
    expect(binary.length).toBeGreaterThanOrEqual(11); // init + one fragment a second, past one loop of 8
    expect(tfdtOf(binary[0])).toBe(-1); // init segment first
    const times = binary.slice(1).map(tfdtOf);
    expect(times[0]).toBe(0);
    for (let i = 1; i < times.length; i++) expect(times[i]).toBeGreaterThan(times[i - 1]);
  });
});
