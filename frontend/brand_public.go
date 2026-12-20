//go:build !branddist

// Package frontend supplies the two brand assets even on binary-only upgrades.
package frontend

import _ "embed"

//go:embed public/brand/ha-cupbearer-symbol-reverse-white.svg
var Symbol []byte

//go:embed public/favicon.ico
var Favicon []byte
