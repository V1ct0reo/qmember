// Package web holds the server-rendered pages (html/template) and their
// external stylesheets: the viewer's under templates/ and static/, the admin
// UI's under admin/ (served only by the admin plane, under /admin/). Pages
// carry no script and no inline style, so the CSP can forbid both (ADR 0006,
// api.md §4.2).
package web

import (
	"embed"
	"io/fs"
)

//go:embed templates/*.html
var templates embed.FS

//go:embed static
var static embed.FS

//go:embed admin/templates/*.html
var adminTemplates embed.FS

//go:embed admin/static
var adminStatic embed.FS

// Templates returns the page templates.
func Templates() fs.FS { return templates }

// AdminTemplates returns the admin UI's templates (admin/templates/*.html).
func AdminTemplates() fs.FS { return adminTemplates }

// AdminStatic returns the files the admin plane serves under /admin/static/.
func AdminStatic() fs.FS {
	sub, err := fs.Sub(adminStatic, "admin/static")
	if err != nil {
		panic(err)
	}
	return sub
}

// Static returns the files served under /static/.
func Static() fs.FS {
	sub, err := fs.Sub(static, "static")
	if err != nil {
		panic(err)
	}
	return sub
}
