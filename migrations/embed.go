// Package migrations embeds the SQL schema files (NNN_name.sql), applied in
// name order by store.Migrate. 001 is the base data model with the axis seed.
// The numbers only give the order: a gap in them (for example 004, 007, 017, 018)
// is a number that was never used here, not a missing file.
package migrations

import "embed"

// "*" embeds embed.go too; store.Migrate only applies names ending in .sql.
//
//go:embed *
var Files embed.FS
