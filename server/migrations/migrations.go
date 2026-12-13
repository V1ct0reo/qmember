// Package migrations holds the SQLite index schema as plain, sequential SQL
// files (ADR 0012). File NNNN_<name>.sql moves the database from
// user_version NNNN-1 to NNNN. Migrations are forward-only and each runs in
// one transaction. Never edit a released file; add a new one.
package migrations

import "embed"

// FS contains the migration files.
//
//go:embed *.sql
var FS embed.FS
