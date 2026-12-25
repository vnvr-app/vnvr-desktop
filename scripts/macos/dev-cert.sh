#!/bin/sh
# Creates a self-signed code-signing certificate "VNVR Dev" in the login
# keychain, for signing local builds of vnvr-core on macOS.
#
# Fallback only: a self-signed certificate has no team ID, so the Keychain
# still ties its items to each build and asks again after a rebuild. Prefer an
# "Apple Development" certificate, which build-core.sh picks up on its own.
#
# Why: the core keeps device passwords in the Keychain. macOS remembers
# "Always Allow" per code signature; an unsigned (ad-hoc) Go build gets a new
# signature on every build, so the Keychain asks again after each rebuild.
# Builds signed with this certificate and the identifier app.vnvr.core keep
# the same identity, so you allow access once.
#
# The private key never leaves your keychain and only codesign may use it.
# Release builds are signed with a Developer ID instead (docs/release.md).
set -eu
NAME="VNVR Dev"
if security find-certificate -c "$NAME" >/dev/null 2>&1; then
  echo "\"$NAME\" already exists in your keychain."
  exit 0
fi
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
cat > "$dir/cert.cnf" <<CNF
[req]
distinguished_name = dn
x509_extensions = ext
prompt = no
[dn]
CN = $NAME
[ext]
basicConstraints = critical,CA:false
keyUsage = critical,digitalSignature
extendedKeyUsage = critical,codeSigning
CNF
/usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -keyout "$dir/key.pem" -out "$dir/cert.pem" -days 3650 -config "$dir/cert.cnf" 2>/dev/null
pass=$(/usr/bin/openssl rand -hex 16)
/usr/bin/openssl pkcs12 -export -inkey "$dir/key.pem" -in "$dir/cert.pem" -name "$NAME" -out "$dir/dev.p12" -passout "pass:$pass"
security import "$dir/dev.p12" -k "$HOME/Library/Keychains/login.keychain-db" -P "$pass" -T /usr/bin/codesign
rm -P "$dir/key.pem" "$dir/dev.p12"
echo "Created \"$NAME\". Build the core with scripts/macos/build-core.sh."
