import { defineConfig } from 'vitest/config';
import type { Plugin } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { join } from 'node:path';

// Version shown in the top bar, also in the browser preview (Tauri's
// getVersion() replaces it in the app).
const appVersion: string = JSON.parse(readFileSync(new URL('./src-tauri/tauri.conf.json', import.meta.url), 'utf8')).version;

const localesDir = fileURLToPath(new URL('./locales', import.meta.url));

// Translation catalogs live in ui/locales and are loaded at runtime from
// /locales/<code>.json: served in dev, copied into dist on build.
function locales(): Plugin {
  return {
    name: 'vnvr-locales',
    configureServer(server) {
      server.middlewares.use('/locales', (req, res, next) => {
        const name = (req.url ?? '').replace(/^\//, '').split('?')[0];
        const file = join(localesDir, name);
        if (!/^[\w-]+\.json$/.test(name) || !existsSync(file)) return next();
        res.setHeader('Content-Type', 'application/json; charset=utf-8');
        res.end(readFileSync(file));
      });
    },
    generateBundle() {
      for (const name of readdirSync(localesDir).filter((n) => n.endsWith('.json'))) {
        this.emitFile({ type: 'asset', fileName: `locales/${name}`, source: readFileSync(join(localesDir, name)) });
      }
    },
  };
}

// Dev server only: /__lab-sample/* serves a real AI video lab run from
// core/third_party/samples/lab (gitignored: result.json, frames.json,
// first.jpg, pics/, video.mp4 written by the core's end-to-end test), so the
// mock can show real detections. Never part of a build.
const labSampleDir = fileURLToPath(new URL('../core/third_party/samples/lab', import.meta.url));
function labSample(): Plugin {
  const types: Record<string, string> = { json: 'application/json', jpg: 'image/jpeg', mp4: 'video/mp4' };
  return {
    name: 'vnvr-lab-sample',
    apply: 'serve',
    configureServer(server) {
      server.middlewares.use('/__lab-sample', (req, res, next) => {
        const name = (req.url ?? '').split('?')[0].replace(/^\//, '');
        if (!/^(pics\/)?[\w.-]+\.(json|jpg|mp4)$/.test(name)) return next();
        const file = join(labSampleDir, name);
        if (!existsSync(file)) {
          res.statusCode = 404;
          return res.end();
        }
        const data = readFileSync(file);
        const ext = name.split('.').pop()!;
        res.setHeader('Content-Type', types[ext]);
        res.setHeader('Accept-Ranges', 'bytes');
        // Range requests, so the video element can seek.
        const m = /bytes=(\d*)-(\d*)/.exec(req.headers.range ?? '');
        if (m) {
          const start = m[1] ? Number(m[1]) : 0;
          const end = m[2] ? Math.min(Number(m[2]), data.length - 1) : data.length - 1;
          res.statusCode = 206;
          res.setHeader('Content-Range', `bytes ${start}-${end}/${data.length}`);
          return res.end(data.subarray(start, end + 1));
        }
        res.end(data);
      });
    },
  };
}

const host = process.env.TAURI_DEV_HOST;

export default defineConfig({
  plugins: [svelte(), locales(), labSample()],
  define: { __VNVR_VERSION__: JSON.stringify(appVersion) },
  clearScreen: false,
  server: {
    port: 1420,
    strictPort: true,
    host: host || false,
    hmr: host ? { protocol: 'ws', host, port: 1421 } : undefined,
    watch: { ignored: ['**/src-tauri/**'] },
  },
  envPrefix: ['VITE_', 'TAURI_ENV_'],
  build: {
    target: 'es2022',
    sourcemap: !!process.env.TAURI_ENV_DEBUG,
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.spec.ts', 'scripts/**/*.spec.mjs'],
  },
});
