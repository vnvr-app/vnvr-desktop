import { describe, expect, it } from 'vitest';
import { ErrorCode } from '../core/types.ts';
import { RpcError } from '../core/client.ts';
import { deviceErrorText, errorText } from './errors.ts';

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
});
