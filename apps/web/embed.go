package web

import "embed"

//go:embed index.html app.js preview.js style.css
var Assets embed.FS
