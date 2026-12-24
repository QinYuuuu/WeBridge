package web

import "embed"

//go:embed index.html app.js preview.js i18n.js locales/*.js style.css vendor/novnc.js vendor/novnc-LICENSE.txt
var Assets embed.FS
