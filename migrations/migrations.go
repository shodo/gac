// Package migrations holds the versioned SQL migrations of the gac database schema,
// embedded in the binary so that gac can apply them at startup.
//
// Files are named NNNNN_description.sql and numbered sequentially. A migration that has
// been merged is never edited: change the schema with a new migration.
package migrations

import "embed"

// FS contains every migration file shipped with gac.
//
//go:embed *.sql
var FS embed.FS
