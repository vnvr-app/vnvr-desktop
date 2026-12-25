#!/bin/sh
# Builds vnvr-core for this Mac and signs it so the Keychain allows access
# once instead of after every rebuild.
#
# The Keychain ties each item to the program's team ID when it has one, and
# otherwise to the exact build (cdhash), which changes on every build. So:
#   1. an "Apple Development" (or VNVR_SIGN_IDENTITY) certificate is used when
#      present: it carries a team ID, and the Keychain stops asking;
#   2. else "VNVR Dev" (dev-cert.sh): stable name only, the Keychain still asks
#      after each rebuild because a self-signed certificate has no team ID;
#   3. else unsigned.
#
#   scripts/macos/build-core.sh [output]   (default: core/bin/vnvr-core)
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
out=${1:-"$root/core/bin/vnvr-core"}
mkdir -p "$(dirname "$out")"
(cd "$root/core" && go build -o "$out" ./cmd/vnvr-core)

id=${VNVR_SIGN_IDENTITY:-}
if [ -z "$id" ]; then
  id=$(security find-identity -v -p codesigning | sed -n 's/.*\([0-9A-F]\{40\}\) "Apple Development: .*/\1/p' | head -1)
fi
if [ -z "$id" ] && security find-certificate -c "VNVR Dev" >/dev/null 2>&1; then
  id="VNVR Dev"
fi
if [ -n "$id" ]; then
  codesign --force --sign "$id" --identifier app.vnvr.core "$out"
  team=$(codesign -dv "$out" 2>&1 | sed -n 's/^TeamIdentifier=//p')
  echo "Built and signed $out (team: $team)"
else
  echo "Built $out (unsigned: the Keychain will ask after every rebuild)"
fi
