//go:build engines

package main

import "embed"

// These are the unmodified Shifrus archives tested for both stores. Keep
// the extensions as separate packages, extracted only on explicit request.
//
//go:embed bundles/Chrome.zip bundles/Firefox.zip
var releases embed.FS

func init() {
	browserRelease = releases
}
