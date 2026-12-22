//go:build ruleguard

// Package gorules holds gac's own lint rules. golangci-lint runs them through gocritic's
// ruleguard check (.golangci.yml).
//
// This is a separate Go module, so that the ruleguard DSL it imports never becomes a dependency
// of gac: `make lint` joins the two modules with the workspace file .golangci/lint.work.
package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// sqlQueryIsConstant keeps SQL injection out of the PostgreSQL adapters: the SQL text passed to
// pgx must be a constant, and every value goes in as a parameter ($1, $2, ...), which PostgreSQL
// receives apart from the text. A query built with + or fmt.Sprintf is reported.
func sqlQueryIsConstant(m dsl.Matcher) {
	m.Import(`github.com/jackc/pgx/v5`)
	m.Import(`github.com/jackc/pgx/v5/pgxpool`)
	m.Match(`$db.Exec($ctx, $q, $*_)`, `$db.Query($ctx, $q, $*_)`, `$db.QueryRow($ctx, $q, $*_)`).
		Where((m["db"].Type.Is(`*pgxpool.Pool`) ||
			m["db"].Type.Is(`*pgxpool.Conn`) ||
			m["db"].Type.Is(`*pgx.Conn`) ||
			m["db"].Type.Implements(`pgx.Tx`)) &&
			!m["q"].Const).
		Report(`SQL text must be a constant: pass values as parameters ($1, $2, ...) (AGENTS.md, Go style)`)
}
