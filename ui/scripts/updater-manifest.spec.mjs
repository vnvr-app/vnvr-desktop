import { describe, expect, it } from 'vitest';
import { buildManifest, platformsOf } from './updater-manifest.mjs';

const base = 'https://github.com/vnvr-app/vnvr-desktop/releases/download/v0.2.0';

describe('updater manifest', () => {
  it('maps package names to updater targets', () => {
    expect(platformsOf('VNVR_0.2.0_aarch64.app.tar.gz')).toEqual(['darwin-aarch64']);
    expect(platformsOf('VNVR_0.2.0_x64.app.tar.gz')).toEqual(['darwin-x86_64']);
    expect(platformsOf('VNVR_0.2.0_x64-setup.exe')).toEqual(['windows-x86_64-nsis', 'windows-x86_64']);
    expect(platformsOf('VNVR_0.2.0_aarch64.dmg')).toEqual([]);
    expect(platformsOf('VNVR_0.2.0_x64-setup.exe.sig')).toEqual([]);
  });

  it('builds latest.json for every signed package', () => {
    const m = buildManifest({
      version: '0.2.0',
      notes: 'Fixes.',
      pubDate: '2026-12-17T00:00:00Z',
      baseUrl: base + '/',
      packages: [
        { name: 'VNVR_0.2.0_aarch64.app.tar.gz', signature: 'c2lnLWE=\n' },
        { name: 'VNVR_0.2.0_x64-setup.exe', signature: 'c2lnLXc=' },
      ],
    });
    expect(m).toEqual({
      version: '0.2.0',
      notes: 'Fixes.',
      pub_date: '2026-12-17T00:00:00Z',
      platforms: {
        'darwin-aarch64': { signature: 'c2lnLWE=', url: `${base}/VNVR_0.2.0_aarch64.app.tar.gz` },
        'windows-x86_64-nsis': { signature: 'c2lnLXc=', url: `${base}/VNVR_0.2.0_x64-setup.exe` },
        'windows-x86_64': { signature: 'c2lnLXc=', url: `${base}/VNVR_0.2.0_x64-setup.exe` },
      },
    });
  });

  it('refuses packages of another version, empty signatures and no packages', () => {
    const one = (name, signature = 'x') => ({ version: '0.2.0', pubDate: '', baseUrl: base, packages: [{ name, signature }] });
    expect(() => buildManifest(one('VNVR_0.1.0_x64-setup.exe'))).toThrow(/not version/);
    expect(() => buildManifest(one('VNVR_0.2.0_x64-setup.exe', ' \n'))).toThrow(/empty/);
    expect(() => buildManifest({ ...one('VNVR_0.2.0_x64-setup.exe'), packages: [] })).toThrow(/no signed/);
    expect(() => buildManifest({ ...one('VNVR_0.2.0_x64-setup.exe'), version: 'v0.2' })).toThrow(/semver/);
  });
});
