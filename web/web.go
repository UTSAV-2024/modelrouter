// Package web embeds the demo frontend so the router binary stays a
// single static executable — no separate static file server or build step
// to deploy alongside it.
package web

import _ "embed"

//go:embed index.html
var IndexHTML []byte
