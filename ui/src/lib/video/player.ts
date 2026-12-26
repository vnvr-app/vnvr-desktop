// Players behind VideoSurface. Each one attaches a live stream to a <video>
// element and reports a failure so the surface can reopen with a fresh ticket.

import type { LiveTicket } from '../../core/types.ts';
import type { VideoStep } from './diag.ts';
import { WebRtcPlayer } from './webrtc.ts';
import { MsePlayer } from './mse.ts';

export interface Player {
  /** Resolves once media is flowing (or at least negotiated). */
  start(): Promise<void>;
  /** Releases every resource. Safe to call twice. */
  stop(): void;
  /** Media bytes received so far, for the bitrate readout (0 if unknown). */
  bytesReceived?(): number;
  /** The state of the picture for the log, when it failed. */
  detail?(): string;
  /** The step the picture is held up at, while there is none. */
  step?(): VideoStep;
  /** Seconds the picture runs behind the newest data received. */
  lag?(): number;
  /** Whether the negotiated stream has an audio track. */
  hasAudio?(): boolean;
}

export type FailHandler = (reason: string) => void;

export type PlayerKind = 'webrtc' | 'mse';

/**
 * v0.1 plays every codec over MSE/WebSocket. WebRTC in the gateway opens mDNS and
 * wildcard UDP sockets on every interface, which breaks the localhost-only rule.
 * Set to true to play H.264 over WebRTC again (H.265 always stays on MSE).
 */
export const PLAYER_WEBRTC_ENABLED = false;

export function pickPlayer(ticket: Pick<LiveTicket, 'codec'> & { webrtcUrl?: string }, webrtcEnabled = PLAYER_WEBRTC_ENABLED): PlayerKind {
  // A camera of another Hub comes through the local gateway over MSE only (no WebRTC URL).
  if (ticket.webrtcUrl === '') return 'mse';
  return webrtcEnabled && ticket.codec !== 'h265' ? 'webrtc' : 'mse';
}

/** live false: a recording, which may stop by ending. */
export function createPlayer(ticket: LiveTicket, video: HTMLVideoElement, onfail: FailHandler, live = true): Player {
  return pickPlayer(ticket) === 'webrtc'
    ? new WebRtcPlayer(ticket.webrtcUrl, ticket.token, video, onfail)
    : new MsePlayer(ticket.mseUrl, ticket.token, video, onfail, live);
}
