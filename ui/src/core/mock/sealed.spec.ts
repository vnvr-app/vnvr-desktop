import { afterEach, describe, expect, it } from 'vitest';
import { CoreClient, ErrorCode, RpcError } from '../index.ts';
import { MOCK_VIDEO_KEY, MockCore } from './index.ts';

let mock: MockCore;
afterEach(() => mock?.dispose());
const client = () => new CoreClient((mock = new MockCore({ videoUrl: '/test.mp4' })));

const code = (p: Promise<unknown>) => p.then(() => 0, (e) => RpcError.from(e).code);

describe('a device that encrypts its video', () => {
  const p = { host: '192.168.1.77', username: 'admin', password: 'encrypted' };

  it('asks for the password, refuses a wrong one, takes the right one', async () => {
    const c = client();
    expect(await code(c.addDevice({ ...p, askVideoKey: true }))).toBe(ErrorCode.VideoKey);
    expect(await code(c.addDevice({ ...p, askVideoKey: true, videoKey: 'x' }))).toBe(ErrorCode.VideoKey);
    expect((await c.addDevice({ ...p, askVideoKey: true, videoKey: MOCK_VIDEO_KEY })).info.videoLock).toBe('open');
  });

  it('is added without it, shows nothing, and opens once it is entered', async () => {
    const c = client();
    const d = await c.addDevice(p);
    expect(d.info.videoLock).toBe('needed');
    const open = () => c.openLive({ deviceId: d.id, channel: 1, stream: 'main' });
    expect(await code(open())).toBe(ErrorCode.VideoKey);
    expect(await code(c.updateDevice({ deviceId: d.id, videoKey: 'x' }))).toBe(ErrorCode.VideoKey);
    await c.updateDevice({ deviceId: d.id, videoKey: MOCK_VIDEO_KEY });
    expect(await code(open())).toBe(0);
  });
});
