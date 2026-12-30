#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
mkdir -p dist
stage="$(mktemp -d "$PWD/dist/.shifrus.XXXXXX")"
trap 'rm -rf -- "$stage"' EXIT
export MACOSX_DEPLOYMENT_TARGET=12.0
export GOFLAGS="-mod=vendor -trimpath"

VERSION="${VERSION:-1.4.8}"
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
LDFLAGS="-s -w -X main.appVersion=${VERSION}"

echo "Building macOS arm64 (native WKWebView)..."
CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 CC="clang -arch arm64" go build -ldflags="${LDFLAGS}" -o dist/shifrus-macos-arm64 ./desktop

echo "Building macOS amd64 (native WKWebView)..."
CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 CC="clang -arch x86_64" go build -ldflags="$LDFLAGS" -o dist/shifrus-macos-amd64 ./desktop

echo "Packaging macOS app bundle..."
APP_DIR="$stage/Shifrus.app"
mkdir -p "${APP_DIR}/Contents/MacOS" "${APP_DIR}/Contents/Resources"
if [ -f "desktop/assets/AppIcon.icns" ]; then
  cp desktop/assets/AppIcon.icns "${APP_DIR}/Contents/Resources/AppIcon.icns"
fi
lipo -create dist/shifrus-macos-arm64 dist/shifrus-macos-amd64 -output "$APP_DIR/Contents/MacOS/shifrus"
lipo "$APP_DIR/Contents/MacOS/shifrus" -verify_arch arm64 x86_64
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
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleLocalizations</key>
  <array>
    <string>en</string>
    <string>ru</string>
  </array>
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

echo "Building Safari content blockers..."
bash tools/safari/build.sh "$APP_DIR" "$stage" "$VERSION"
echo "Signing macOS app bundle..."
plutil -lint "$APP_DIR/Contents/Info.plist"
codesign --force --sign - --identifier dev.clickn.shifrus "$APP_DIR"
codesign --verify --deep --strict --all-architectures "$APP_DIR"
ditto -c -k --sequesterRsrc --keepParent "$APP_DIR" "$stage/Shifrus-macos-universal.zip"
if [[ -e dist/Shifrus.app ]]; then mv dist/Shifrus.app "$stage/previous.app"; fi
mv "$APP_DIR" dist/Shifrus.app
mv "$stage/Shifrus-macos-universal.zip" dist/
shasum -a 256 dist/Shifrus-macos-universal.zip
if [[ "${1:-}" == "--mac-only" ]]; then exit 0; fi

echo "Building Windows amd64..."
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="${LDFLAGS} -H=windowsgui" -o dist/shifrus-windows-amd64.exe ./desktop

echo "Building Linux amd64 & arm64..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="${LDFLAGS}" -o dist/shifrus-linux-amd64 ./desktop
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="${LDFLAGS}" -o dist/shifrus-linux-arm64 ./desktop

echo "Done. Built artifacts:"
ls -lh dist
