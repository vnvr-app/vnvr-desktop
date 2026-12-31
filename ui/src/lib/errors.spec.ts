import { describe, expect, it } from 'vitest';
import { ErrorCode } from '../core/types.ts';
import { RpcError } from '../core/client.ts';
import { VIDEO_FOREIGN, deviceErrorText, errorText, isSealed } from './errors.ts';

describe('adding or editing a device', () => {
  const noPath = new RpcError(ErrorCode.NotFound, 'Channel not found');

  it('says a wrong stream path is wrong, not that the item is gone', () => {
    expect(deviceErrorText(noPath, true)).toBe('The camera has no video stream at this path. Check the path after the port, for example after :554/');
  });

  it('leaves other errors alone', () => {
    expect(deviceErrorText(noPath, false)).toBe(errorText(noPath));
    const gone = new RpcError(ErrorCode.NotFound, 'Device not found');
    expect(deviceErrorText(gone, true)).toBe(errorText(gone));
  });

  it('says why a recording or an encrypted video was refused', () => {
    const refused = 'The recorder refused the request for recordings. Check that this account may play back recordings, then try again.';
    expect(errorText(new RpcError(ErrorCode.Unsupported, refused))).toBe(refused);
    expect(errorText(new RpcError(ErrorCode.Unsupported, VIDEO_FOREIGN))).toBe(VIDEO_FOREIGN);
    expect(isSealed(new RpcError(ErrorCode.Unsupported, VIDEO_FOREIGN))).toBe(true);
    expect(isSealed(new RpcError(ErrorCode.Unsupported, refused))).toBe(false);
    expect(isSealed(new RpcError(ErrorCode.VideoKey, 'x'))).toBe(true);
  });
});
