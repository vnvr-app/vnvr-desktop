#!/usr/bin/env node
// Writes the updater manifest (latest.json) for one release from the signed
// update packages in a folder (docs/release.md, "Cập nhật tự động").
//
//   node ui/scripts/updater-manifest.mjs --dir <folder> --version 0.2.0 \
//     --base-url https://github.com/<owner>/<repo>/releases/download/v0.2.0 \
//     [--notes-file notes.md] [--out latest.json]
//
// The folder holds each package next to its minisign signature (<file>.sig):
//   VNVR_<version>_aarch64.app.tar.gz   macOS Apple Silicon
//   VNVR_<version>_x64.app.tar.gz       macOS Intel
//   VNVR_<version>_x64-setup.exe        Windows x64 (NSIS)
// The app downloads `<base-url>/<file>` and checks it against the signature
// with the public key built into it.

import { readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

/** Updater targets (`<os>-<arch>`), by package file name. */
export function platformsOf(name) {
  if (name.endsWith('_aarch64.app.tar.gz')) return ['darwin-aarch64'];
  if (name.endsWith('_x64.app.tar.gz')) return ['darwin-x86_64'];
  // The -nsis key wins over the plain one for apps installed with NSIS.
  if (name.endsWith('_x64-setup.exe')) return ['windows-x86_64-nsis', 'windows-x86_64'];
  return [];
}

/**
 * @param {{version: string, notes?: string, pubDate: string, baseUrl: string,
 *          packages: {name: string, signature: string}[]}} o
 */
export function buildManifest({ version, notes = '', pubDate, baseUrl, packages }) {
  if (!/^\d+\.\d+\.\d+([-+][\w.-]+)?$/.test(version)) throw new Error(`not a semver version: ${version}`);
  const platforms = {};
  for (const p of packages) {
    if (!p.name.includes(`_${version}_`)) throw new Error(`${p.name} is not version ${version}`);
    const signature = p.signature.trim();
    if (!signature) throw new Error(`${p.name}.sig is empty`);
    for (const key of platformsOf(p.name)) {
      if (platforms[key]) throw new Error(`two packages for ${key}`);
      platforms[key] = { signature, url: `${baseUrl.replace(/\/+$/, '')}/${encodeURIComponent(p.name)}` };
    }
  }
  if (!Object.keys(platforms).length) throw new Error('no signed update package found');
  return { version, notes, pub_date: pubDate, platforms };
}

function args(argv) {
  const o = {};
  for (let i = 0; i < argv.length; i += 2) {
    if (!argv[i].startsWith('--') || argv[i + 1] === undefined) throw new Error(`bad argument: ${argv[i]}`);
    o[argv[i].slice(2)] = argv[i + 1];
  }
  for (const k of ['dir', 'version', 'base-url']) if (!o[k]) throw new Error(`--${k} is required`);
  return o;
}

function main() {
  const o = args(process.argv.slice(2));
  const files = readdirSync(o.dir);
  const packages = files
    .filter((f) => platformsOf(f).length && files.includes(`${f}.sig`))
    .map((name) => ({ name, signature: readFileSync(join(o.dir, `${name}.sig`), 'utf8') }));
  const manifest = buildManifest({
    version: o.version,
    notes: o['notes-file'] ? readFileSync(o['notes-file'], 'utf8').trim() : '',
    pubDate: new Date().toISOString().replace(/\.\d+Z$/, 'Z'),
    baseUrl: o['base-url'],
    packages,
  });
  for (const want of ['darwin-aarch64', 'darwin-x86_64', 'windows-x86_64']) {
    if (!manifest.platforms[want]) console.warn(`warning: no update package for ${want}`);
  }
  writeFileSync(o.out ?? 'latest.json', JSON.stringify(manifest, null, 2) + '\n');
  console.log(`latest.json: ${manifest.version} for ${Object.keys(manifest.platforms).join(', ')}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    main();
  } catch (e) {
    console.error(`updater-manifest: ${e.message}`);
    process.exit(1);
  }
}
