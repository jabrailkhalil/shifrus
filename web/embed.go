package web

import "embed"

//go:embed index.html styles.css app.js pc.js isolation.js favicon.png
var Assets embed.FS
