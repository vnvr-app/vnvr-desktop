#!/usr/bin/env node
// Collects every t("…") key in ui/src and compares it with each catalog in ui/locales.
//
//   node ui/scripts/i18n-extract.mjs            report missing and unused keys per language
//   node ui/scripts/i18n-extract.mjs --write    also add missing keys (value "") and sort each catalog
//
// Only string-literal keys are found, which is the rule anyway: never pass a
// variable or a concatenation to t(). No dependencies.

import { readFileSync, writeFileSync, readdirSync, statSync } from 'node:fs';
import { dirname, join, extname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const srcDir = join(root, 'src');
const localesDir = join(root, 'locales');
const exts = new Set(['.ts', '.tsx', '.js', '.jsx', '.svelte', '.vue', '.html']);

function walk(dir) {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) return name === 'node_modules' ? [] : walk(p);
    return exts.has(extname(p)) && !p.endsWith('.test.ts') && !p.endsWith(join('i18n', 'index.ts')) ? [p] : [];
  });
}

// t("key") or t('key') or t(`key`), optionally followed by { context: "x" }
const call = /\bt\(\s*(["'`])((?:\\.|(?!\1)[^\\])*)\1\s*(?:,\s*\{[^}]*?\bcontext\s*:\s*(["'])([^"']+)\3)?/g;
const unescape = (s) => s.replace(/\\(["'`\\])/g, '$1').replace(/\\n/g, '\n');

const keys = new Set();
for (const file of walk(srcDir)) {
  for (const m of readFileSync(file, 'utf8').matchAll(call)) {
    const key = unescape(m[2]);
    keys.add(m[4] ? `${key}|${m[4]}` : key);
  }
}

const write = process.argv.includes('--write');
let problems = 0;
console.log(`${keys.size} keys in ui/src`);
for (const name of readdirSync(localesDir).filter((n) => n.endsWith('.json'))) {
  const path = join(localesDir, name);
  const catalog = JSON.parse(readFileSync(path, 'utf8'));
  const missing = [...keys].filter((k) => !(k in catalog) || catalog[k] === '');
  const unused = Object.keys(catalog).filter((k) => !keys.has(k));
  console.log(`${name}: ${missing.length} untranslated, ${unused.length} not used in code`);
  problems += missing.length;
  if (write) {
    for (const k of keys) if (!(k in catalog)) catalog[k] = '';
    const sorted = Object.fromEntries(Object.keys(catalog).sort((a, b) => a.localeCompare(b, 'en')).map((k) => [k, catalog[k]]));
    writeFileSync(path, JSON.stringify(sorted, null, 2) + '\n');
  }
}
if (process.argv.includes('--strict') && problems) process.exit(1);
