package web

import "embed"

//go:embed index.html styles.css orbit.css app.js pc.js review.js isolation.js shield.js routes.js current.js basic.js favicon.png earth.jpg
var Assets embed.FS
