#!/usr/bin/env node
// Copies the installer logic that has no React Native in it from the mobile
// app, so phone and computer compute the same plans, papers and figures. The
// mobile repo is the source; nothing under src/lib/installer-shared is edited
// by hand.
//
//   node scripts/sync-mobile.mjs [path to vnvr-mobile] [--check]
//
// Default path: ../../mobile next to this repo, or $VNVR_MOBILE.

import { existsSync, readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = join(dirname(fileURLToPath(import.meta.url)), '..');
const args = process.argv.slice(2);
const check = args.includes('--check');
const mobile = resolve(args.find((a) => !a.startsWith('--')) ?? process.env.VNVR_MOBILE ?? join(here, '..', '..', 'mobile'));
if (!existsSync(join(mobile, 'src', 'installer'))) {
  console.error(`No mobile app at ${mobile}`);
  process.exit(1);
}

const FILES = [
  'plan/types', 'plan/geometry', 'plan/templates',
  'papers/model', 'papers/html', 'papers/profile', 'papers/checklist',
  'calc/hdd', 'calc/poe',
  'diag/check', 'diag/report', 'diag/survey',
  'net/wan', 'bulk/bulk',
  'records/types', 'records/scope', 'records/schedule',
];
const HEAD = '// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.\n';
const out = join(here, 'src', 'lib', 'installer-shared');

const vault = readFileSync(join(mobile, 'src', 'store', 'vault.ts'), 'utf8');
const type = (name) => {
  const m = vault.match(new RegExp(`export type ${name} = \\{[\\s\\S]*?\\n\\};\\n`));
  if (!m) throw new Error(`type ${name} not found in store/vault.ts`);
  return m[0];
};

const outputs = new Map([['vault-types.ts', HEAD + '\n' + type('DirectDevice') + '\n' + type('Prefs')]]);
for (const f of FILES) {
  const src = readFileSync(join(mobile, 'src', 'installer', `${f}.ts`), 'utf8');
  // Relative imports get their extension; the phone's vault becomes its types.
  const code = src
    .replace(/'\.\.\/\.\.\/store\/vault'/g, "'../vault-types.ts'")
    .replace(/(from\s+'\.\.?\/[^']+?)(\.ts)?'/g, "$1.ts'");
  outputs.set(`${f}.ts`, HEAD + code);
}

let stale = 0;
for (const [name, text] of outputs) {
  const path = join(out, name);
  if (check) {
    if (!existsSync(path) || readFileSync(path, 'utf8') !== text) {
      console.error(`stale: ${name}`);
      stale++;
    }
    continue;
  }
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, text);
}
if (stale) process.exit(1);
console.log(`${check ? 'checked' : 'wrote'} ${outputs.size} files`);
