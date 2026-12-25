//go:build servicetest

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shodo/gac/internal/authz/domain"
)

const insertTestAttributeSQL = `INSERT INTO resource_attributes (resource_id, name, kind, value)
	VALUES ($1, $2, $3, $4)`

func insertTestResourceReturningID(t *testing.T, ctx context.Context, pool *pgxpool.Pool, urn domain.ResourceURN) pgtype.UUID {
	t.Helper()
	var id pgtype.UUID
	err := pool.QueryRow(ctx,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3) RETURNING id",
		urn.Tenant(), urn.Type(), urn.ID()).Scan(&id)
	if err != nil {
		t.Fatalf("inserting resource %s: %v", urn, err)
	}
	return id
}

func assertDatabaseRefused(t *testing.T, err error, code, constraint string) {
	t.Helper()
	if err == nil {
		t.Fatal("database accepted the write")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %v, want *pgconn.PgError", err)
	}
	if pgErr.Code != code || pgErr.ConstraintName != constraint {
		t.Errorf("error code = %s, constraint = %s; want %s, %s",
			pgErr.Code, pgErr.ConstraintName, code, constraint)
	}
}

// TestDatabaseRefusesAnInvalidName verifies the database enforces the attribute name rules even
// for writes that bypass the domain, so every stored row has a loadable name.
func TestDatabaseRefusesAnInvalidName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		attr string
	}{
		{"hyphen", "cost-center"},
		{"empty", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			ctx := testContext(t)
			pool := newDatabase(t)
			resourceID := insertTestResourceReturningID(t, ctx, pool, mustTestURN(t, "acme", "document", "42"))

			// SUT
			_, err := pool.Exec(ctx, insertTestAttributeSQL, resourceID, tc.attr, "string", `"x"`)

			// Assert
			assertDatabaseRefused(t, err, "23514", "resource_attributes_name_valid")
		})
	}
}

// TestDatabaseRefusesAKindThatDoesNotMatchTheValue verifies the database rejects a row whose kind
// disagrees with its JSON value, so the adapter never misreads a directly written value.
func TestDatabaseRefusesAKindThatDoesNotMatchTheValue(t *testing.T) {
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resourceID := insertTestResourceReturningID(t, ctx, pool, mustTestURN(t, "acme", "document", "42"))

	// SUT
	_, err := pool.Exec(ctx, insertTestAttributeSQL, resourceID, "team", "long", `"42"`)

	// Assert
	assertDatabaseRefused(t, err, "23514", "resource_attributes_kind_matches_value")
}

// TestDatabaseRefusesADuplicateName verifies a resource cannot have two rows with the same
// attribute name written directly to the database.
func TestDatabaseRefusesADuplicateName(t *testing.T) {
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resourceID := insertTestResourceReturningID(t, ctx, pool, mustTestURN(t, "acme", "document", "42"))
	if _, err := pool.Exec(ctx, insertTestAttributeSQL, resourceID, "team", "string", `"A"`); err != nil {
		t.Fatalf("inserting first attribute: %v", err)
	}

	// SUT
	_, err := pool.Exec(ctx, insertTestAttributeSQL, resourceID, "team", "string", `"B"`)

	// Assert
	assertDatabaseRefused(t, err, "23505", "resource_attributes_name_key")
}

// TestDatabaseRefusesAnAttributeWithoutAResource verifies the foreign key refuses an attribute row
// that belongs to no stored resource.
func TestDatabaseRefusesAnAttributeWithoutAResource(t *testing.T) {
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	missingResourceID := pgtype.UUID{}
	if err := missingResourceID.Scan("00000000-0000-0000-0000-000000000000"); err != nil {
		t.Fatalf("building missing UUID: %v", err)
	}

	// SUT
	_, err := pool.Exec(ctx, insertTestAttributeSQL, missingResourceID, "team", "string", `"A"`)

	// Assert
	assertDatabaseRefused(t, err, "23503", "resource_attributes_resource_fkey")
}
