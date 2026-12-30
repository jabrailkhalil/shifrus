// Package extension contains only reviewed files for exporting an unpacked
// add-on. Developer tools and unrelated local files are never embedded.
package extension

import "embed"

//go:embed firefox/manifest.json src/*.js src/manifest.json src/ads-*.json src/popup.css src/popup.html src/icon.png src/*.txt src/aliases.dat
var Files embed.FS
