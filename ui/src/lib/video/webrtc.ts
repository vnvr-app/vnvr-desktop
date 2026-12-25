// WebRTC playback (H.264): POST an SDP offer to the gateway with the one-time
// token as a Bearer header and apply the SDP answer (WHEP-like, no trickle).

import type { FailHandler, Player } from './player.ts';

const ICE_GATHER_MS = 1500;

export class WebRtcPlayer implements Player {
  private pc: RTCPeerConnection | null = null;
  private abort = new AbortController();
  private readonly url: string;
  private readonly token: string;
  private readonly video: HTMLVideoElement;
  private readonly onfail: FailHandler;

  constructor(url: string, token: string, video: HTMLVideoElement, onfail: FailHandler) {
    this.url = url;
    this.token = token;
    this.video = video;
    this.onfail = onfail;
  }

  async start(): Promise<void> {
    // The gateway is on 127.0.0.1: no STUN or TURN, nothing leaves the machine.
    const pc = new RTCPeerConnection({ iceServers: [] });
    this.pc = pc;
    pc.addTransceiver('video', { direction: 'recvonly' });
    pc.ontrack = (e) => {
      this.video.srcObject = e.streams[0] ?? new MediaStream([e.track]);
      void this.video.play().catch(() => undefined);
    };
    pc.onconnectionstatechange = () => {
      if (pc.connectionState === 'failed') this.onfail('WebRTC connection failed.');
    };

    await pc.setLocalDescription(await pc.createOffer());
    await waitForIce(pc, ICE_GATHER_MS);

    const res = await fetch(this.url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/sdp', Authorization: `Bearer ${this.token}` },
      body: pc.localDescription?.sdp ?? '',
      signal: this.abort.signal,
    });
    if (!res.ok) throw new Error(`gateway answered ${res.status}`);
    await pc.setRemoteDescription({ type: 'answer', sdp: await res.text() });
  }

  stop(): void {
    this.abort.abort();
    if (this.pc) {
      this.pc.ontrack = null;
      this.pc.onconnectionstatechange = null;
      this.pc.close();
      this.pc = null;
    }
    this.video.srcObject = null;
  }
}

function waitForIce(pc: RTCPeerConnection, timeoutMs: number): Promise<void> {
  if (pc.iceGatheringState === 'complete') return Promise.resolve();
  return new Promise((resolve) => {
    const done = () => {
      pc.removeEventListener('icegatheringstatechange', check);
      clearTimeout(timer);
      resolve();
    };
    const check = () => {
      if (pc.iceGatheringState === 'complete') done();
    };
    const timer = setTimeout(done, timeoutMs);
    pc.addEventListener('icegatheringstatechange', check);
  });
}
