// Package ui embeds the static control panel assets (HTML, CSS, JS).
package ui

import _ "embed"

// IndexHTML is the control panel shell. The API server injects the per-run
// session token into its meta tag before serving.
//
//go:embed static/index.html
var IndexHTML []byte

// AppJS is the dependency-free control panel logic.
//
//go:embed static/app.js
var AppJS []byte

// StylesCSS is the matte dark utility stylesheet.
//
//go:embed static/styles.css
var StylesCSS []byte
