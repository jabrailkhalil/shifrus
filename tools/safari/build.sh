#!/bin/bash
set -euo pipefail
app=$1
stage=$2
version=$3
clang -arch arm64 -arch x86_64 -mmacosx-version-min=12.0 -Os -fobjc-arc -fblocks \
  -fapplication-extension -framework Foundation -framework AppKit -Wl,-e,_NSExtensionMain \
  tools/safari/ContentBlocker.m -o "$stage/ShifrusBlocker"
for key in easy ru privacy away; do
  plugin="$app/Contents/PlugIns/Shifrus-$key.appex"
  mkdir -p "$plugin/Contents/MacOS"
  python3 -B tools/safari/package.py "$key" "$plugin/Contents" "$version"
  cp "$stage/ShifrusBlocker" "$plugin/Contents/MacOS/ShifrusBlocker"
  plutil -lint "$plugin/Contents/Info.plist"
  codesign --force --sign - --entitlements tools/safari/sandbox.plist "$plugin"
  codesign --verify --strict --all-architectures "$plugin"
  lipo "$plugin/Contents/MacOS/ShifrusBlocker" -verify_arch arm64 x86_64
done
