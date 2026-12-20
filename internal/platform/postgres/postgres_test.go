package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/platform/postgres"
)

func TestOpenRejectsMalformedConnectionStringWithoutLeakingThePassword(t *testing.T) {
	for _, connString := range []string{
		"postgres://%zz",
		"postgres://gac:s3cret@localhost:%zz/gac",
		"postgres://gac:s3cret@localhost:5432/gac?sslmode=bogus",
		"host=localhost password=s3cret sslmode=bogus",
	} {
		t.Run(connString, func(t *testing.T) {
			pool, err := postgres.Open(context.Background(), connString)
			if err == nil {
				pool.Close()
				t.Fatal("Open accepted a malformed connection string")
			}
			if !errors.Is(err, postgres.ErrInvalidConnectionString) {
				t.Errorf("error = %v, want ErrInvalidConnectionString", err)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error leaks the password: %v", err)
			}
		})
	}
}
