// Talk to a device's speaker: capture the microphone, turn it into 8 kHz
// 16-bit mono PCM and send it with talk.data, one call at a time.

import { ErrorCode, RpcError } from '../core/index.ts';
import { t } from './i18n.svelte.ts';
import { errorText } from './errors.ts';

/** The core's reasons for not talking, shown in the app's language. */
export function talkErrorText(e: unknown): string {
  const err = RpcError.from(e);
  if (err.code !== ErrorCode.Unsupported) return errorText(e);
  if (err.message.startsWith('Someone')) return t('Someone is already talking to this device.');
  if (err.message.startsWith('Could not')) return t('Could not open talk. Check the connection to the camera and try again.');
  return t('This camera does not accept talk. It may have no speaker.');
}

/** The part of the core client a talk uses. */
export interface TalkCore {
  talkOpen(deviceId: string, channel: number): Promise<{ talkId: string; sampleRate: number }>;
  talkData(talkId: string, data: string): Promise<void>;
  talkClose(talkId: string): Promise<void>;
}

/** Chunks waiting to be sent; older sound is dropped past this (about 0.25 s). */
const MAX_QUEUE = 12;

/**
 * Resamples mono float audio to 16-bit PCM at `to` Hz by averaging the input
 * samples behind each output sample. `pos` carries the fraction between calls.
 */
export function downsampler(from: number, to: number): (input: Float32Array) => Int16Array {
  const step = from / to;
  let pos = 0;
  let sum = 0;
  let count = 0;
  return (input) => {
    const out: number[] = [];
    for (const v of input) {
      sum += v;
      count++;
      pos++;
      if (pos >= step) {
        pos -= step;
        out.push(Math.round(Math.max(-1, Math.min(1, sum / count)) * 0x7fff));
        sum = 0;
        count = 0;
      }
    }
    return Int16Array.from(out);
  };
}

/** Base64 of the samples, little-endian. */
export function encodePcm(samples: Int16Array): string {
  let s = '';
  for (const v of samples) s += String.fromCharCode(v & 0xff, (v >> 8) & 0xff);
  return btoa(s);
}

export class MicDenied extends Error {}

export interface Talk {
  stop(): void;
}

/**
 * Starts talking. onend runs once if the talk ends by itself (the device hung
 * up or the connection failed), not after stop().
 */
export async function startTalk(core: TalkCore, deviceId: string, channel: number, onend: (e: unknown) => void): Promise<Talk> {
  let mic: MediaStream;
  try {
    mic = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 } });
  } catch {
    throw new MicDenied();
  }
  const release = () => mic.getTracks().forEach((tr) => tr.stop());
  let opened: { talkId: string; sampleRate: number };
  try {
    opened = await core.talkOpen(deviceId, channel);
  } catch (e) {
    release();
    throw e;
  }
  const ctx = new AudioContext();
  const source = ctx.createMediaStreamSource(mic);
  // ScriptProcessor rather than a worklet: no module to load under the CSP,
  // and both WebKit and WebView2 have it.
  const node = ctx.createScriptProcessor(1024, 1, 1);
  const resample = downsampler(ctx.sampleRate, opened.sampleRate);
  const queue: Int16Array[] = [];
  let sending = false;
  let stopped = false;

  const stop = () => {
    if (stopped) return;
    stopped = true;
    node.onaudioprocess = null;
    source.disconnect();
    node.disconnect();
    release();
    void ctx.close().catch(() => undefined);
    void core.talkClose(opened.talkId).catch(() => undefined);
  };

  async function send(): Promise<void> {
    if (sending) return;
    sending = true;
    try {
      while (!stopped && queue.length) await core.talkData(opened.talkId, encodePcm(queue.shift()!));
    } catch (e) {
      if (!stopped) {
        stop();
        onend(e);
      }
    } finally {
      sending = false;
    }
  }

  node.onaudioprocess = (ev) => {
    queue.push(resample(ev.inputBuffer.getChannelData(0)));
    if (queue.length > MAX_QUEUE) queue.shift();
    void send();
  };
  source.connect(node);
  // The node only runs while connected to the output; it writes silence there.
  node.connect(ctx.destination);
  await ctx.resume().catch(() => undefined);
  return { stop };
}
