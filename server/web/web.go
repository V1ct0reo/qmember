// Package web holds the server-rendered pages (html/template) and the one
// external stylesheet. Pages carry no script and no inline style, so the CSP
// can forbid both (ADR 0006, api.md §4.2).
package web

import (
	"embed"
	"io/fs"
)

//go:embed templates/*.html
var templates embed.FS

//go:embed static
var static embed.FS

// Templates returns the page templates.
func Templates() fs.FS { return templates }

// Static returns the files served under /static/.
func Static() fs.FS {
	sub, err := fs.Sub(static, "static")
	if err != nil {
		panic(err)
	}
	return sub
}
