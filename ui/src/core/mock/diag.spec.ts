import { describe, expect, it } from 'vitest';
import { MockCore } from './index.ts';
import { CoreClient } from '../client.ts';

describe('camera report in the mock core', () => {
  it('reports the last failed add and takes notes', async () => {
    const core = new CoreClient(new MockCore());
    await expect(core.diagReport({})).rejects.toThrow();
    await expect(core.addDevice({ host: '192.168.1.99', username: 'admin', password: 'wrong', source: 'manual' })).rejects.toThrow();
    const r = await core.diagReport({});
    expect(r.text).toContain('adding a device failed');
    const again = await core.diagReport({ reportId: r.reportId, labelModel: 'DS-1' });
    expect(again.text).toContain('Model on the label: DS-1');
  });

  it('switches debug mode', async () => {
    const core = new CoreClient(new MockCore());
    expect((await core.diagDebug()).on).toBe(false);
    expect((await core.setDiagDebug(true)).until).toBeTruthy();
    expect((await core.diagDebug()).on).toBe(true);
  });
});
