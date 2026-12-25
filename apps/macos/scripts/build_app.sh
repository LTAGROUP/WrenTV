#!/bin/bash
# Builds "Wren TV.app" for Apple Silicon and Intel with its libraries inside,
# not signed for other Macs. release.sh signs and notarizes what this makes;
# the Mac app workflow uses it as it is.
#
#   scripts/build_app.sh <output dir>
#
# Needs xcodegen. Xcode's own output goes in <output dir>/dd.
set -euo pipefail

mkdir -p "$1"
OUT="$(cd "$1" && pwd)"
cd "$(dirname "$0")/.."

[ -f build/libs/ssl/cacert.pem ] || scripts/fetch_libs.sh

# The project is generated, so a new version in project.yml needs this.
xcodegen generate --quiet

xcodebuild -project WrenTV.xcodeproj -scheme WrenTV -configuration Release \
  -destination 'generic/platform=macOS' ARCHS="arm64 x86_64" ONLY_ACTIVE_ARCH=NO \
  MPV_PREFIX="$PWD/build/libs" -derivedDataPath "$OUT/dd" -quiet build
APP="$OUT/Wren TV.app"
rm -rf "$APP"
cp -R "$OUT/dd/Build/Products/Release/Wren TV.app" "$APP"

find build/libs/lib -type f -name '*.dylib' -exec cp {} "$APP/Contents/Frameworks/" \;
cp build/libs/ssl/cacert.pem "$APP/Contents/Resources/"
# The app looked in build/libs while linking; it mustn't on anyone's Mac.
install_name_tool -delete_rpath "$PWD/build/libs/lib" "$APP/Contents/MacOS/Wren TV"
python3 scripts/check_app.py "$APP"
