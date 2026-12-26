package renderer

import "embed"

// Assets embeds the frontend HTML, CSS, JS, and used images directly into the binary.
//
//go:embed index.html styles.css bridge.js renderer.js assets/aetheris-logo.png
var Assets embed.FS
