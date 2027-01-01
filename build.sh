#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
mkdir -p dist
VERSION="${VERSION:-1.4.7}"
APP_FLAGS=""
MAC_TAGS=""
if [[ "${1:-}" == "--mac-preview" ]]; then
  # Only the combined Chromium build has nativeMessaging and the preview ID.
  # Use a private staging tree so a preview cannot replace release bundles.
  OUT="$PWD/dist/mac-preview"
  mkdir -p "$OUT"
  STAGE="$(mktemp -d)"
  trap 'rm -rf -- "$STAGE"' EXIT
  cp -R go.mod go.sum desktop internal extension vendor "$STAGE/"
  cd "$STAGE"
  mkdir -p dist desktop/bundles
  VERSION="$(python3 -c 'import json;print(json.load(open("extension/src/manifest.json"))["version"])')"
  python3 -B extension/engine/assemble.py "$OUT" --cache "$OUT/cache" --locked --preview
  for browser in Chrome Firefox; do
    cp "$OUT/Shifrus-$VERSION-$browser.zip" "desktop/bundles/$browser.zip"
  done
  MAC_TAGS="engines"
  APP_FLAGS="-X main.chromiumID=edmgceaffmincpdaagnbffejblepknlo"
  go test -tags=engines ./desktop
fi
LDFLAGS="-s -w -X main.appVersion=${VERSION} ${APP_FLAGS}"

echo "Building macOS arm64 (native WKWebView)..."
CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -tags="$MAC_TAGS" -ldflags="${LDFLAGS}" -o dist/shifrus-macos-arm64 ./desktop

echo "Building macOS amd64 (native WKWebView)..."
if CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 CC="clang -arch x86_64" go build -tags="$MAC_TAGS" -ldflags="${LDFLAGS}" -o dist/shifrus-macos-amd64 ./desktop 2>/dev/null; then
  HAS_UNIVERSAL=1
else
  echo "Cross-arch CGO unavailable, falling back to CGO_ENABLED=0 for macOS amd64..."
  CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -tags="$MAC_TAGS" -ldflags="${LDFLAGS}" -o dist/shifrus-macos-amd64 ./desktop
  HAS_UNIVERSAL=0
fi

echo "Packaging macOS app bundle..."
APP_DIR="dist/Shifrus.app"
mkdir -p "${APP_DIR}/Contents/MacOS" "${APP_DIR}/Contents/Resources"
if [ -f "desktop/assets/AppIcon.icns" ]; then
  cp desktop/assets/AppIcon.icns "${APP_DIR}/Contents/Resources/AppIcon.icns"
fi
if [ "$HAS_UNIVERSAL" -eq 1 ] && command -v lipo >/dev/null 2>&1; then
  lipo -create dist/shifrus-macos-arm64 dist/shifrus-macos-amd64 -output "${APP_DIR}/Contents/MacOS/shifrus"
else
  cp dist/shifrus-macos-arm64 "${APP_DIR}/Contents/MacOS/shifrus"
fi
chmod +x "${APP_DIR}/Contents/MacOS/shifrus"

cat > "${APP_DIR}/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>Shifrus</string>
  <key>CFBundleDisplayName</key>
  <string>Shifrus</string>
  <key>CFBundleIdentifier</key>
  <string>dev.clickn.shifrus</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleExecutable</key>
  <string>shifrus</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>LSUIElement</key>
  <false/>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSAppTransportSecurity</key>
  <dict>
    <key>NSAllowsLocalNetworking</key>
    <true/>
  </dict>
</dict>
</plist>
EOF

echo "Signing macOS app bundle..."
codesign --force --deep --sign - --identifier dev.clickn.shifrus "${APP_DIR}"
xattr -cr "${APP_DIR}" || true

if command -v ditto >/dev/null 2>&1; then
  ditto -c -k --sequesterRsrc --keepParent "${APP_DIR}" dist/Shifrus-macos-universal.zip
fi

if [[ "${1:-}" == "--mac-preview" ]]; then
  ditto "$APP_DIR" "$OUT/Shifrus.app"
  ditto -c -k --sequesterRsrc --keepParent "$OUT/Shifrus.app" "$OUT/Shifrus-macos-preview.zip"
  echo "Local preview at $OUT"
  exit 0
fi

echo "Building Windows amd64..."
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="${LDFLAGS} -H=windowsgui" -o dist/shifrus-windows-amd64.exe ./desktop

echo "Building Linux amd64 & arm64..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="${LDFLAGS}" -o dist/shifrus-linux-amd64 ./desktop
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="${LDFLAGS}" -o dist/shifrus-linux-arm64 ./desktop

echo "Done. Built artifacts:"
ls -lh dist
