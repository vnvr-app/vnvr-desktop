#!/bin/sh
# Runs the CI checks on this machine, without GitHub (macOS or Linux).
#   scripts/ci-local.sh          # everything
#   scripts/ci-local.sh core     # Go only
#   scripts/ci-local.sh ui       # UI and Tauri only
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
what=${1:-all}
step() { printf '\n== %s\n' "$*"; }

if [ "$what" = all ] || [ "$what" = core ]; then
  step "core: go vet (this OS and windows)"
  (cd "$root/core" && go vet ./... && GOOS=windows go vet ./...)
  step "core: go test"
  (cd "$root/core" && go test ./...)
step "server packages: go test"
(cd "$root/scripts/package-server" && go test ./...)
  if [ -d "$root/relay" ] && [ -f "$root/relay/go.mod" ]; then
    step "relay: go vet + test"
    (cd "$root/relay" && go vet ./... && go test ./...)
  fi
fi

if [ "$what" = all ] || [ "$what" = ui ]; then
  cd "$root/ui"
  step "ui: tokens, i18n"
  node scripts/build-tokens.mjs --check
  node scripts/i18n-extract.mjs --strict
  node --test --experimental-strip-types src/i18n/i18n.test.ts
  step "ui: install, check, test, build"
  pnpm install --frozen-lockfile
  pnpm check
  pnpm test
  pnpm build
  step "tauri: cargo check + test"
  (cd src-tauri && cargo check --locked && cargo test --locked)
fi
printf '\nAll checks passed.\n'
