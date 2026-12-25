#!/bin/bash
# Gives the Mac app workflow what it needs to sign releases, as secrets of the
# repository's mac-release environment. Run it on the Mac that has the
# certificate and the update key. It shows nothing secret.
#
#   scripts/set_release_secrets.sh --check
#   scripts/set_release_secrets.sh <AuthKey_XXXX.p8> <key ID> <issuer ID>
#
# --check only tests the certificate and the update key. The three values are
# an App Store Connect API key with Developer access, for notarizing: App Store
# Connect > Users and Access > Integrations > App Store Connect API.
#
# SIGNING is the folder with developer-id.p12 and developer-id.p12.password,
# by default signing/ beside the repository.
set -euo pipefail
umask 077

cd "$(dirname "$0")/.."
SIGNING="${SIGNING:-$(cd ../../.. && pwd)/signing}"
REPO=LTAGROUP/WrenTV
WORK="$(mktemp -d)"
trap 'security delete-keychain "$WORK/check.keychain-db" 2>/dev/null || true; rm -rf "$WORK"' EXIT

PASSWORD=$(tr -d '\r\n' < "$SIGNING/developer-id.p12.password")
security create-keychain -p check "$WORK/check.keychain-db"
security import "$SIGNING/developer-id.p12" -k "$WORK/check.keychain-db" -f pkcs12 -P "$PASSWORD" -T /usr/bin/codesign >/dev/null
security find-identity -p codesigning "$WORK/check.keychain-db" | grep -q "Developer ID Application" ||
  { echo "developer-id.p12 has no Developer ID Application certificate with its key."; exit 1; }
echo "The certificate and its password work."

[ -d WrenTV.xcodeproj ] || xcodegen generate --quiet
xcodebuild -resolvePackageDependencies -project WrenTV.xcodeproj -scheme WrenTV -derivedDataPath build/sparkle >/dev/null
KEYS=build/sparkle/SourcePackages/artifacts/sparkle/Sparkle/bin/generate_keys
PUBLIC=$(sed -n 's/^ *SUPublicEDKey: *//p' project.yml)
[ "$("$KEYS" --account wrentv -p)" = "$PUBLIC" ] ||
  { echo "The update key in the keychain isn't the one installed apps trust."; exit 1; }
echo "The update key is the one installed apps trust."
[ "${1:-}" != --check ] || exit 0

[ $# = 3 ] && [ -f "$1" ] || { echo "Usage: scripts/set_release_secrets.sh <AuthKey_XXXX.p8> <key ID> <issuer ID>"; exit 1; }
xcrun notarytool history --key "$1" --key-id "$2" --issuer "$3" >/dev/null ||
  { echo "Apple didn't accept the App Store Connect key. Nothing was uploaded."; exit 1; }
echo "Apple accepts the App Store Connect key."

"$KEYS" --account wrentv -x "$WORK/sparkle" >/dev/null
put() { gh secret set "$1" --env mac-release --repo "$REPO"; }
base64 -i "$SIGNING/developer-id.p12" | tr -d '\n' | put MAC_CERTIFICATE_BASE64
printf '%s' "$PASSWORD" | put MAC_CERTIFICATE_PASSWORD
put MAC_NOTARY_KEY < "$1"
printf '%s' "$2" | put MAC_NOTARY_KEY_ID
printf '%s' "$3" | put MAC_NOTARY_ISSUER_ID
put MAC_SPARKLE_KEY < "$WORK/sparkle"
echo "Done: all six secrets are set."
