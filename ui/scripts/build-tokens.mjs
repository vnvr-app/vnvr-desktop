#!/usr/bin/env node
// Generates ui/src/styles/tokens.css from ui/design/tokens.json.
// tokens.json is the single source: edit it, then run `node ui/scripts/build-tokens.mjs`.
// No dependencies. Use `--check` in CI to fail when tokens.css is out of date.

import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const src = join(root, 'design', 'tokens.json');
const out = join(root, 'src', 'styles', 'tokens.css');
const t = JSON.parse(readFileSync(src, 'utf8'));

const themes = t.color.themes.map((th) => th.id); // first theme is the default
const ref = (v) => String(v).replace(/\{([^}]+)\}/g, 'var(--$1)');
const valueFor = (v, theme) => ref(typeof v === 'object' && v !== null ? v[theme] : v);
const themed = [...t.color.tokens, ...(t.shadow?.tokens ?? [])];
const decl = (theme) => themed.map((x) => `  --${x.name}: ${valueFor(x.value, theme)};`).join('\n');

const fixed = [];
for (const [k, v] of Object.entries(t.type.families)) fixed.push(`  --font-${k}: ${v};`);
for (const fam of ['spacing', 'radius', 'size']) for (const x of t[fam]?.tokens ?? []) fixed.push(`  --${x.name}: ${x.value};`);
const typeClasses = t.type.groups.flatMap((g) => g.styles.map((s) => {
  const fam = g.family ?? 'sans';
  const parts = [`font-family: var(--font-${fam})`, `font-size: ${s.fontSize}`, `line-height: ${s.lineHeight}`, `font-weight: ${s.fontWeight}`];
  if (s.letterSpacing) parts.push(`letter-spacing: ${s.letterSpacing}`);
  if (s.textTransform) parts.push(`text-transform: ${s.textTransform}`);
  return `.vn-text-${s.name} { ${parts.join('; ')}; }`;
}));

const [def, ...rest] = themes;
let css = `/* Generated from ui/design/tokens.json by ui/scripts/build-tokens.mjs. Do not edit by hand. */\n\n`;
css += `:root {\n${fixed.join('\n')}\n}\n\n`;
css += `/* ${def} is the default theme. */\n:root, [data-theme="${def}"] {\n  color-scheme: ${def};\n${decl(def)}\n}\n\n`;
for (const th of rest) {
  css += `/* Follow the OS until the user picks a theme (data-theme on <html>). */\n`;
  css += `@media (prefers-color-scheme: ${th}) {\n  :root:not([data-theme]) {\n    color-scheme: ${th};\n${decl(th).replace(/^/gm, '  ')}\n  }\n}\n\n`;
  css += `[data-theme="${th}"] {\n  color-scheme: ${th};\n${decl(th)}\n}\n\n`;
}
css += `/* Type styles */\n${typeClasses.join('\n')}\n`;

if (process.argv.includes('--check')) {
  const current = readFileSync(out, 'utf8');
  if (current !== css) { console.error('tokens.css is out of date: run node ui/scripts/build-tokens.mjs'); process.exit(1); }
  console.log('tokens.css is up to date');
} else {
  writeFileSync(out, css);
  console.log(`wrote ${out}`);
}
