// Where a video that does not show is held up, and the report a user can copy
// and send. The report is for the VNVR team: plain English, and it holds no
// address, name or password.

/** The steps of opening a video, in order. */
export type VideoStep =
  | 'service' // live.open: the VNVR service opens the stream
  | 'gateway' // the WebSocket to the video gateway on this computer
  | 'format' // the camera's format (the MSE mime type)
  | 'data' // video data
  | 'keyframe' // a picture that can be decoded on its own
  | 'decode' // the first decoded picture
  | 'screen'; // decoded, but not on screen

/** Waiting this long without a picture offers the report. */
export const STUCK_MS = 15_000;
/** Failures kept for the report. */
export const HISTORY = 8;

/** The graphics adapter: what decodes and draws the picture. */
export function graphics(): string {
  const gl = document.createElement('canvas').getContext('webgl');
  if (!gl) return 'no WebGL';
  const info = gl.getExtension('WEBGL_debug_renderer_info');
  const name = String(gl.getParameter(info ? info.UNMASKED_RENDERER_WEBGL : gl.RENDERER));
  gl.getExtension('WEBGL_lose_context')?.loseContext();
  return name;
}

/** Takes addresses out of an error from the player or the video engine. */
export function scrub(text: string): string {
  return text
    .replace(/\b[a-z][a-z0-9+.-]*:\/\/[^\s"']+/gi, '<url>')
    .replace(/(?<![\w./])(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?/g, '<ip>');
}

export interface Facts {
  version: string;
  userAgent: string;
  gpu: string;
  codecs: string;
  stream: string;
  codec: string;
  /** The core converts the H.265 to H.264. */
  converted?: boolean;
  playback: boolean;
  step: VideoStep;
  status: string;
  attempts: number;
  seconds: number;
  player: string;
  video: string;
  history: string[];
}

export function videoReport(f: Facts): string {
  return scrub(
    [
      `VNVR ${f.version} video report`,
      `Webview: ${f.userAgent}`,
      `Graphics: ${f.gpu}`,
      `Playable: ${f.codecs || 'none'}`,
      `Stream: ${f.playback ? 'recording' : 'live'} ${f.stream} ${f.codec || 'codec not known'}${f.converted ? ', converted to H.264' : ''}`,
      `Stuck at: ${f.step} (${f.status}, try ${f.attempts}, ${f.seconds} s without a picture)`,
      `Player: ${f.player || 'none'}`,
      `Video: ${f.video}`,
      'Failures:',
      ...(f.history.length ? f.history.map((h) => `  ${h}`) : ['  none yet']),
    ].join('\n'),
  );
}
