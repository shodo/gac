package migrations_test

import (
	"io/fs"
	"testing"

	"github.com/shodo/gac/migrations"
)

func TestFSContainsBaselineMigration(t *testing.T) {
	if _, err := fs.Stat(migrations.FS, "00001_baseline.sql"); err != nil {
		t.Fatalf("baseline migration not embedded: %v", err)
	}
}
