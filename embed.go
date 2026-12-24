package forker

import "embed"

// Assets bundles skills/ and templates/ (including dotfiles under templates/.fork/)
// into the compiled forker binary.
//
//go:embed all:skills all:templates
var Assets embed.FS
