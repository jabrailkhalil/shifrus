package web

import "embed"

//go:embed index.html styles.css orbit.css session.js app.js pc.js isolation.js domain-search.js shield.js routes.js current.js basic.js favicon.png earth.jpg
var Assets embed.FS
