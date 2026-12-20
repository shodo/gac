// Package postgres connects gac to PostgreSQL and keeps its schema up to date.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ConnectTimeout bounds how long Open waits for PostgreSQL to answer.
const ConnectTimeout = 10 * time.Second

// ErrInvalidConnectionString reports a connection string that cannot be parsed.
var ErrInvalidConnectionString = errors.New("invalid connection string")

// Open creates a connection pool for connString and checks, within ConnectTimeout, that
// PostgreSQL answers. Returned errors never contain connString, which may hold a password.
func Open(ctx context.Context, connString string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(connString)
	if err != nil {
		// The parse error may quote the connection string, password included: drop it.
		return nil, ErrInvalidConnectionString
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("creating connection pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, ConnectTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connecting to PostgreSQL: %w", err)
	}
	return pool, nil
}
