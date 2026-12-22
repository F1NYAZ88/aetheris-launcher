package renderer

import "embed"

// Assets embeds the frontend HTML, CSS, JS, and images directly into the binary.
//
//go:embed index.html styles.css bridge.js renderer.js assets/*.png
var Assets embed.FS
