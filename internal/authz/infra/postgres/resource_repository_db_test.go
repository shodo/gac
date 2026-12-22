//go:build servicetest

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shodo/gac/internal/authz/domain"
	"github.com/shodo/gac/internal/authz/infra/postgres"
)

// TestDatabaseRefusesAPartThatIsTooLong verifies the database enforces the 64-character limit on
// each URN part even for writes that bypass the domain, so every stored row stays loadable.
func TestDatabaseRefusesAPartThatIsTooLong(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 65)
	cases := []struct {
		name                 string
		tenant, typeName, id string
	}{
		{"tenant", long, "document", "42"},
		{"type", "acme", long, "42"},
		{"id", "acme", "document", long},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			pool := newDatabase(t)
			ctx := testContext(t)

			// SUT
			_, err := pool.Exec(ctx,
				"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
				tc.tenant, tc.typeName, tc.id)

			// Assert
			if err == nil {
				t.Fatal("database accepted a part longer than 64 characters")
			}
		})
	}
}

// TestDatabaseRefusesAnEmptyPart verifies the database enforces the minimum length of one on each
// URN part even for writes that bypass the domain.
func TestDatabaseRefusesAnEmptyPart(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                 string
		tenant, typeName, id string
	}{
		{"tenant", "", "document", "42"},
		{"type", "acme", "", "42"},
		{"id", "acme", "document", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			pool := newDatabase(t)
			ctx := testContext(t)

			// SUT
			_, err := pool.Exec(ctx,
				"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
				tc.tenant, tc.typeName, tc.id)

			// Assert
			if err == nil {
				t.Fatal("database accepted an empty part")
			}
		})
	}
}

// TestDatabaseRefusesADuplicateURN verifies the unique constraint over the three URN parts refuses
// a second row with the same URN written directly to the database.
func TestDatabaseRefusesADuplicateURN(t *testing.T) {
	t.Parallel()
	// Setup
	pool := newDatabase(t)
	ctx := testContext(t)
	if _, err := pool.Exec(ctx,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
		"acme", "document", "42"); err != nil {
		t.Fatalf("inserting first resource: %v", err)
	}

	// SUT
	_, err := pool.Exec(ctx,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
		"acme", "document", "42")

	// Assert
	if err == nil {
		t.Fatal("database accepted a duplicate URN")
	}
}

// TestResourcesInsertedInSequenceGetIncreasingUUIDv7IDs verifies two inserts on one connection get
// UUID version 7 ids that increase in insertion order. Version 7 ids sort by insertion time so
// internal queries can order by id without a timestamp column; PostgreSQL guarantees the order only
// within a session, so both inserts use the same connection.
func TestResourcesInsertedInSequenceGetIncreasingUUIDv7IDs(t *testing.T) {
	t.Parallel()
	// Setup
	pool := newDatabase(t)
	ctx := testContext(t)
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquiring connection: %v", err)
	}
	defer conn.Release()

	// SUT
	var firstID, secondID string
	var firstVersion, secondVersion int
	if err := conn.QueryRow(ctx,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3) RETURNING id::text, uuid_extract_version(id)",
		"acme", "document", "1").Scan(&firstID, &firstVersion); err != nil {
		t.Fatalf("inserting first resource: %v", err)
	}
	if err := conn.QueryRow(ctx,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3) RETURNING id::text, uuid_extract_version(id)",
		"acme", "document", "2").Scan(&secondID, &secondVersion); err != nil {
		t.Fatalf("inserting second resource: %v", err)
	}

	// Assert
	if firstVersion != 7 {
		t.Errorf("first id %s has UUID version %d, want 7", firstID, firstVersion)
	}
	if secondVersion != 7 {
		t.Errorf("second id %s has UUID version %d, want 7", secondID, secondVersion)
	}
	if firstID >= secondID {
		t.Errorf("ids did not increase: first %s, second %s", firstID, secondID)
	}
}

// TestAddedResourceCanBeRetrieved verifies a stored resource can be retrieved by its URN, so
// adding persists exactly that resource.
func TestAddedResourceCanBeRetrieved(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "42")

	// SUT
	err := repo.Add(ctx, mustTestResource(t, urn))

	// Assert
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	got, err := repo.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.URN() != urn {
		t.Errorf("URN() = %v, want %v", got.URN(), urn)
	}
}

// TestAddingAStoredURNIsRejected verifies adding a resource whose URN is already stored fails with
// "resource already exists" and leaves the stored resource unchanged.
func TestAddingAStoredURNIsRejected(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "42")
	if err := repo.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("first Add: %v", err)
	}

	// SUT
	err := repo.Add(ctx, mustTestResource(t, urn))

	// Assert
	if !errors.Is(err, domain.ErrResourceAlreadyExists) {
		t.Fatalf("second Add error = %v, want ErrResourceAlreadyExists", err)
	}
	got, err := repo.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get after rejected Add: %v", err)
	}
	if got.URN() != urn {
		t.Errorf("URN() = %v, want %v", got.URN(), urn)
	}
}

// TestConcurrentAddsOfTheSameURN verifies two simultaneous adds of one URN yield exactly one
// success and one "resource already exists" without relying on PostgreSQL error codes.
func TestConcurrentAddsOfTheSameURN(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "42")
	resource := mustTestResource(t, urn)
	start := make(chan struct{})
	results := make(chan error, 2)

	// SUT
	for range 2 {
		go func() {
			<-start
			results <- repo.Add(ctx, resource)
		}()
	}
	close(start)

	// Assert
	succeeded := 0
	duplicates := 0
	for range 2 {
		err := <-results
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, domain.ErrResourceAlreadyExists):
			duplicates++
		default:
			t.Errorf("unexpected Add error: %v", err)
		}
	}
	if succeeded != 1 || duplicates != 1 {
		t.Errorf("Add results: %d succeeded, %d already existed; want 1 and 1", succeeded, duplicates)
	}
}

// TestURNsDifferingOnlyInCaseAreDistinctResources verifies URN parts compare case-sensitively, so
// URNs that differ only in case can both be stored and retrieved by their own URN.
func TestURNsDifferingOnlyInCaseAreDistinctResources(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	lower := mustTestURN(t, "acme", "document", "42")
	upper := mustTestURN(t, "acme", "Document", "42")
	if err := repo.Add(ctx, mustTestResource(t, lower)); err != nil {
		t.Fatalf("Add lower: %v", err)
	}

	// SUT
	err := repo.Add(ctx, mustTestResource(t, upper))

	// Assert
	if err != nil {
		t.Fatalf("Add upper: %v", err)
	}
	gotLower, err := repo.Get(ctx, lower)
	if err != nil {
		t.Fatalf("Get lower: %v", err)
	}
	if gotLower.URN() != lower {
		t.Errorf("lower URN() = %v, want %v", gotLower.URN(), lower)
	}
	gotUpper, err := repo.Get(ctx, upper)
	if err != nil {
		t.Fatalf("Get upper: %v", err)
	}
	if gotUpper.URN() != upper {
		t.Errorf("upper URN() = %v, want %v", gotUpper.URN(), upper)
	}
}

// TestPartsOfMaximumLengthAreStored verifies all three parts at the 64-character domain limit
// round-trip through the database columns.
func TestPartsOfMaximumLengthAreStored(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	long := strings.Repeat("a", 64)
	urn := mustTestURN(t, long, long, long)

	// SUT
	err := repo.Add(ctx, mustTestResource(t, urn))

	// Assert
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	got, err := repo.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.URN() != urn {
		t.Errorf("URN() = %v, want %v", got.URN(), urn)
	}
}

// TestUnknownURNIsNotFound verifies Get reports a missing URN as "resource not found" and returns
// no resource.
func TestUnknownURNIsNotFound(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "404")

	// SUT
	got, err := repo.Get(ctx, urn)

	// Assert
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Fatalf("Get error = %v, want ErrResourceNotFound", err)
	}
	if got != nil {
		t.Errorf("Get returned a resource alongside the error: %v", got)
	}
}

// TestOnlyTheRequestedResourceIsReturned verifies Get returns exactly the resource whose URN was
// requested and not another stored resource.
func TestOnlyTheRequestedResourceIsReturned(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	first := mustTestURN(t, "acme", "document", "1")
	second := mustTestURN(t, "acme", "document", "2")
	if err := repo.Add(ctx, mustTestResource(t, first)); err != nil {
		t.Fatalf("Add first: %v", err)
	}
	if err := repo.Add(ctx, mustTestResource(t, second)); err != nil {
		t.Fatalf("Add second: %v", err)
	}

	// SUT
	got, err := repo.Get(ctx, second)

	// Assert
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.URN() != second {
		t.Errorf("URN() = %v, want %v", got.URN(), second)
	}
}

// TestDatabaseFailureIsNotReportedAsNotFound verifies a closed pool surfaces as an "other failure"
// that matches none of the three domain sentinels.
func TestDatabaseFailureIsNotReportedAsNotFound(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	repo := mustStoreRepository(t, pool)
	pool.Close()
	urn := mustTestURN(t, "acme", "document", "404")

	// SUT
	_, err := repo.Get(ctx, urn)

	// Assert
	if err == nil {
		t.Fatal("Get succeeded with a closed pool")
	}
	if errors.Is(err, domain.ErrResourceNotFound) ||
		errors.Is(err, domain.ErrResourceAlreadyExists) ||
		errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("Get error = %v, must be neither not found, already exists nor invalid resource URN", err)
	}
}

// TestErrorsAreNotMixed verifies each failing operation returns an error of exactly the kind the
// spec lists and of no other kind, so callers can map one outcome per failure.
func TestErrorsAreNotMixed(t *testing.T) {
	t.Parallel()
	unknown := mustTestURN(t, "acme", "document", "404")
	stored := mustTestURN(t, "acme", "document", "42")
	storedResource := mustTestResource(t, stored)
	sentinels := []struct {
		name string
		err  error
	}{
		{"resource not found", domain.ErrResourceNotFound},
		{"resource already exists", domain.ErrResourceAlreadyExists},
		{"invalid resource URN", domain.ErrInvalidResourceURN},
	}
	type operation func(context.Context, *postgres.ResourceRepository) error
	cases := []struct {
		name string
		run  operation
		want error
	}{
		{
			name: "get unknown URN",
			run: func(ctx context.Context, repo *postgres.ResourceRepository) error {
				_, err := repo.Get(ctx, unknown)
				return err
			},
			want: domain.ErrResourceNotFound,
		},
		{
			name: "delete unknown URN",
			run: func(ctx context.Context, repo *postgres.ResourceRepository) error {
				return repo.Delete(ctx, unknown)
			},
			want: domain.ErrResourceNotFound,
		},
		{
			name: "add already stored URN",
			run: func(ctx context.Context, repo *postgres.ResourceRepository) error {
				return repo.Add(ctx, storedResource)
			},
			want: domain.ErrResourceAlreadyExists,
		},
		{
			name: "get empty URN",
			run: func(ctx context.Context, repo *postgres.ResourceRepository) error {
				_, err := repo.Get(ctx, domain.ResourceURN{})
				return err
			},
			want: domain.ErrInvalidResourceURN,
		},
		{
			name: "delete empty URN",
			run: func(ctx context.Context, repo *postgres.ResourceRepository) error {
				return repo.Delete(ctx, domain.ResourceURN{})
			},
			want: domain.ErrInvalidResourceURN,
		},
		{
			name: "add empty URN",
			run: func(ctx context.Context, repo *postgres.ResourceRepository) error {
				return repo.Add(ctx, &domain.Resource{})
			},
			want: domain.ErrInvalidResourceURN,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			ctx := testContext(t)
			repo := mustStoreRepository(t, newDatabase(t))
			if err := repo.Add(ctx, storedResource); err != nil {
				t.Fatalf("storing resource: %v", err)
			}

			// SUT
			err := tc.run(ctx, repo)

			// Assert
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			for _, other := range sentinels {
				if other.err == tc.want {
					continue
				}
				if errors.Is(err, other.err) {
					t.Errorf("error = %v, must not match %s", err, other.name)
				}
			}
		})
	}
}

// TestDeletedResourceIsNoLongerFound verifies Delete removes the requested resource and no other:
// two resources are stored so the test can check the other one still exists.
func TestDeletedResourceIsNoLongerFound(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	first := mustTestURN(t, "acme", "document", "1")
	second := mustTestURN(t, "acme", "document", "2")
	if err := repo.Add(ctx, mustTestResource(t, first)); err != nil {
		t.Fatalf("Add first: %v", err)
	}
	if err := repo.Add(ctx, mustTestResource(t, second)); err != nil {
		t.Fatalf("Add second: %v", err)
	}

	// SUT
	err := repo.Delete(ctx, first)

	// Assert
	if err != nil {
		t.Fatalf("Delete first: %v", err)
	}
	if _, err := repo.Get(ctx, first); !errors.Is(err, domain.ErrResourceNotFound) {
		t.Errorf("Get deleted resource error = %v, want ErrResourceNotFound", err)
	}
	got, err := repo.Get(ctx, second)
	if err != nil {
		t.Fatalf("Get second: %v", err)
	}
	if got.URN() != second {
		t.Errorf("URN() = %v, want %v", got.URN(), second)
	}
}

// TestDeletingAnUnknownURNIsRejected verifies Delete fails with "resource not found" when no
// resource is stored under the given URN.
func TestDeletingAnUnknownURNIsRejected(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "404")

	// SUT
	err := repo.Delete(ctx, urn)

	// Assert
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Fatalf("Delete error = %v, want ErrResourceNotFound", err)
	}
}

// TestDeletedResourceCanBeAddedAgain verifies Delete frees the URN, so a resource can be added
// again after it was deleted.
func TestDeletedResourceCanBeAddedAgain(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "42")
	if err := repo.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("first Add: %v", err)
	}
	if err := repo.Delete(ctx, urn); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	// SUT
	err := repo.Add(ctx, mustTestResource(t, urn))

	// Assert
	if err != nil {
		t.Fatalf("Add after Delete: %v", err)
	}
}

func mustPageRequest(t *testing.T, number, size int) domain.ResourcePageRequest {
	t.Helper()
	request, err := domain.NewResourcePageRequest(number, size)
	if err != nil {
		t.Fatalf("NewResourcePageRequest(%d, %d): %v", number, size, err)
	}
	return request
}

func storeTestURNs(t *testing.T, ctx context.Context, repo *postgres.ResourceRepository, urns ...domain.ResourceURN) {
	t.Helper()
	for _, urn := range urns {
		if err := repo.Add(ctx, mustTestResource(t, urn)); err != nil {
			t.Fatalf("Add %s: %v", urn, err)
		}
	}
}

func assertPageURNs(t *testing.T, page domain.ResourcePage, want ...domain.ResourceURN) {
	t.Helper()
	got := page.Resources()
	if len(got) != len(want) {
		t.Fatalf("page holds %d resources, want %d", len(got), len(want))
	}
	for i, resource := range got {
		if resource.URN() != want[i] {
			t.Errorf("resource %d = %s, want %s", i, resource.URN(), want[i])
		}
	}
}

// TestPartsAreComparedInTurn verifies resources are listed by tenant, then type, then id, each
// compared byte by byte.
func TestPartsAreComparedInTurn(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	beta := mustTestURN(t, "beta", "a", "1")
	lower := mustTestURN(t, "acme", "document", "2")
	upper := mustTestURN(t, "acme", "Document", "3")
	storeTestURNs(t, ctx, repo, beta, lower, upper)

	// SUT
	page, err := repo.List(ctx, mustPageRequest(t, 1, 10))

	// Assert
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	assertPageURNs(t, page, upper, lower, beta)
	if page.TotalCount() != 3 {
		t.Errorf("TotalCount() = %d, want 3", page.TotalCount())
	}
}

// TestAShorterPartComesBeforeALongerOneItStarts verifies a part sorts before a longer part that
// starts with it.
func TestAShorterPartComesBeforeALongerOneItStarts(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	longer := mustTestURN(t, "acme", "doc-x", "1")
	shorter := mustTestURN(t, "acme", "doc", "9")
	storeTestURNs(t, ctx, repo, longer, shorter)

	// SUT
	page, err := repo.List(ctx, mustPageRequest(t, 1, 10))

	// Assert
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	assertPageURNs(t, page, shorter, longer)
}

// TestFirstPage verifies the first page holds the first resources in URN order and reports the
// total number stored.
func TestFirstPage(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	first := mustTestURN(t, "acme", "document", "1")
	second := mustTestURN(t, "acme", "document", "2")
	third := mustTestURN(t, "acme", "document", "3")
	storeTestURNs(t, ctx, repo, first, second, third)

	// SUT
	page, err := repo.List(ctx, mustPageRequest(t, 1, 2))

	// Assert
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	assertPageURNs(t, page, first, second)
	if page.TotalCount() != 3 {
		t.Errorf("TotalCount() = %d, want 3", page.TotalCount())
	}
}

// TestLaterPage verifies a later page holds the resources after those on the earlier pages and
// reports the total number stored.
func TestLaterPage(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	first := mustTestURN(t, "acme", "document", "1")
	second := mustTestURN(t, "acme", "document", "2")
	third := mustTestURN(t, "acme", "document", "3")
	storeTestURNs(t, ctx, repo, first, second, third)

	// SUT
	page, err := repo.List(ctx, mustPageRequest(t, 2, 2))

	// Assert
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	assertPageURNs(t, page, third)
	if page.TotalCount() != 3 {
		t.Errorf("TotalCount() = %d, want 3", page.TotalCount())
	}
}

// TestPageAfterTheLastOne verifies a page past the end is empty and still reports the total
// number stored.
func TestPageAfterTheLastOne(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))
	first := mustTestURN(t, "acme", "document", "1")
	second := mustTestURN(t, "acme", "document", "2")
	third := mustTestURN(t, "acme", "document", "3")
	storeTestURNs(t, ctx, repo, first, second, third)

	// SUT
	page, err := repo.List(ctx, mustPageRequest(t, 3, 2))

	// Assert
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	assertPageURNs(t, page)
	if page.TotalCount() != 3 {
		t.Errorf("TotalCount() = %d, want 3", page.TotalCount())
	}
}

// TestListingAnEmptyStore verifies listing a store with no resources returns an empty page and a
// zero total.
func TestListingAnEmptyStore(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	repo := mustStoreRepository(t, newDatabase(t))

	// SUT
	page, err := repo.List(ctx, mustPageRequest(t, 1, 10))

	// Assert
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	assertPageURNs(t, page)
	if page.TotalCount() != 0 {
		t.Errorf("TotalCount() = %d, want 0", page.TotalCount())
	}
}

// TestDatabaseFailureWhileListing verifies a closed pool surfaces as an "other failure" that
// matches none of the three resource sentinels.
func TestDatabaseFailureWhileListing(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	repo := mustStoreRepository(t, pool)
	pool.Close()

	// SUT
	_, err := repo.List(ctx, mustPageRequest(t, 1, 10))

	// Assert
	if err == nil {
		t.Fatal("List succeeded with a closed pool")
	}
	if errors.Is(err, domain.ErrResourceNotFound) ||
		errors.Is(err, domain.ErrResourceAlreadyExists) ||
		errors.Is(err, domain.ErrInvalidResourceURN) {
		t.Errorf("List error = %v, must be neither not found, already exists nor invalid resource URN", err)
	}
}
